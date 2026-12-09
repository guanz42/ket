package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"ket/internal/testgit"
	"ket/schemas/v2"
)

func contractHasDiagnostic(r v2.Response, code, severity string) bool {
	return slices.ContainsFunc(r.Diagnostics, func(d v2.Diagnostic) bool {
		return d.Code == code && (severity == "" || d.Severity == severity)
	})
}

func setupContractProject(t *testing.T, hash string) string {
	t.Helper()
	root := testgit.Init(t, hash)
	run(t, root, 0, "setup", "--yes", "--project-id", "contracts-demo")
	editJSON(t, filepath.Join(root, defaultKnowledgeDir), configFile, func(c map[string]any) {
		c["capabilities"] = []map[string]any{
			{"id": "points", "owners": []string{"@alice"}},
			{"id": "billing", "owners": []string{"@bob"}},
		}
		c["repositories"] = []map[string]any{
			{"id": "main", "role": "service", "location": "self"},
			{"id": "reporting", "role": "analytics", "location": "external"},
		}
		c["impact_rules"] = []map[string]any{
			{
				"id":           "points-rule",
				"repository":   "main",
				"glob":         "internal/points/**",
				"capabilities": []string{"points"},
				"contracts":    []string{"points_ledger"},
				"reason":       "Points ledger mutations",
			},
		}
	})
	return root
}

func writeContract(t *testing.T, root, dir, id string, meta map[string]any, body string) {
	t.Helper()
	raw, err := json.MarshalIndent(meta, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	ket := filepath.Join(root, defaultKnowledgeDir)
	testgit.Write(t, ket, filepath.ToSlash(filepath.Join(dir, id+".meta.json")), string(raw)+"\n")
	testgit.Write(t, ket, filepath.ToSlash(filepath.Join(dir, id+".md")), body)
}

func validContractMeta(id, table, sha string) map[string]any {
	return map[string]any{
		"schema_version":   2,
		"contract_id":      id,
		"document":         id + ".md",
		"kind":             "data_table",
		"status":           "recorded",
		"provenance":       "written",
		"tables":           []map[string]any{{"name": table, "description": "Primary table"}},
		"owner_repository": "main",
		"owners":           []string{"@alice"},
		"declared_writers": []map[string]any{
			{"repository_id": "main", "paths": []string{"internal/points/**"}},
		},
		"declared_readers": []map[string]any{
			{"repository_id": "reporting"},
			{"repository_id": "main", "paths": []string{}},
		},
		"capabilities": []string{"points"},
		"change_rules": "Additive columns only; notify reporting before destructive changes.",
		"verified_against": []map[string]any{
			{"repository_id": "main", "revision": sha, "verified_on": "2026-11-30"},
		},
	}
}

func TestValidateDataContractsHappyPathAndScopes(t *testing.T) {
	t.Parallel()
	root := setupContractProject(t, "sha1")
	const dir = "contracts/data"
	sha40 := strings.Repeat("a", 40)
	sha64 := strings.Repeat("b", 64)

	// 1. Recorded written contract covering impact_rules["points-rule"].contracts.
	writeContract(t, root, dir, "points_ledger", validContractMeta("points_ledger", "points_ledger", sha40),
		"# Points Ledger\n\nSee [billing draft](billing_draft.md) and [root entrypoint](../../README.md).\n")

	// 2. Draft ai_draft contract with empty owners, empty writers/readers, external sha256 verified_against, oral/draft coverage.
	draftMeta := map[string]any{
		"schema_version":   2,
		"contract_id":      "billing_draft",
		"document":         "billing_draft.md",
		"kind":             "data_table",
		"status":           "draft",
		"provenance":       "ai_draft",
		"tables":           []map[string]any{{"name": "billing_invoices"}},
		"owner_repository": "main",
		"owners":           []string{},
		"declared_writers": []map[string]any{},
		"declared_readers": []map[string]any{},
		"capabilities":     []string{"billing"},
		"change_rules":     "Draft contract pending owner confirmation.",
		"verified_against": []map[string]any{
			{"repository_id": "reporting", "revision": sha64, "verified_on": "2026-02-28"},
		},
	}
	writeContract(t, root, dir, "billing_draft", draftMeta, "# Billing Invoices\n\nDraft table contract.\n")

	// 3. Recorded oral_recorded contract with omitted verified_against.
	oralMeta := validContractMeta("oral_contract", "member_tiers", sha40)
	oralMeta["provenance"] = "oral_recorded"
	delete(oralMeta, "verified_against")
	writeContract(t, root, dir, "oral_contract", oralMeta, "# Member Tiers\n\nRecorded from design review.\n")

	// Reference contract from task knowledge_refs and closure.knowledge_refs.
	run(t, root, 0, "task", "init", "001-add-ledger", "--json")
	editJSON(t, root, ".ket/iterations/001-add-ledger/iteration.json", func(rec map[string]any) {
		rec["knowledge_refs"] = []string{dir + "/points_ledger.md"}
	})
	goodSHA := commit(t, root, "valid contracts")

	editJSON(t, root, ".ket/iterations/001-add-ledger/iteration.json", func(rec map[string]any) {
		rec["status"] = "closed"
		rec["closure"] = map[string]any{
			"disposition": "updated",
			"summary":     "Documented points_ledger contract",
			"knowledge_refs": []map[string]string{
				{"knowledge_revision": goodSHA, "path": dir + "/points_ledger.md"},
			},
		}
	})

	// Worktree validate passes cleanly.
	r, _ := run(t, root, 0, "validate", "--json")
	if got := findCheck(t, r, "contracts"); got != "PASS" {
		t.Fatalf("worktree contracts check = %s, want PASS (diagnostics: %+v)", got, r.Diagnostics)
	}
	if len(r.Diagnostics) != 0 {
		t.Fatalf("expected 0 diagnostics, got %+v", r.Diagnostics)
	}

	// Baseline validate at goodSHA passes cleanly.
	r, _ = run(t, root, 0, "validate", "--scope", "baseline", "--knowledge-rev", goodSHA, "--json")
	if got := findCheck(t, r, "contracts"); got != "PASS" {
		t.Fatalf("baseline contracts check = %s, want PASS (diagnostics: %+v)", got, r.Diagnostics)
	}

	// Break contract in worktree only: worktree must fail (exit 1), baseline at goodSHA must still pass (exit 0).
	badMeta := validContractMeta("points_ledger", "points_ledger", sha40)
	badMeta["owner_repository"] = "ghost-repo"
	writeContract(t, root, dir, "points_ledger", badMeta, "# Points Ledger\n")

	r, _ = run(t, root, 1, "validate", "--json")
	if got := findCheck(t, r, "contracts"); got != "FAIL" {
		t.Fatalf("broken worktree contracts check = %s, want FAIL", got)
	}
	expectDiagnostic(t, r, "KET_REPOSITORY_UNKNOWN")

	r, _ = run(t, root, 0, "validate", "--scope", "baseline", "--knowledge-rev", goodSHA, "--json")
	if got := findCheck(t, r, "contracts"); got != "PASS" {
		t.Fatalf("baseline should stay isolated from worktree edits, got %s (%+v)", got, r.Diagnostics)
	}

	// Commit the broken contract and fix worktree: baseline fails (exit 1), worktree passes (exit 0).
	badSHA := commit(t, root, "broken contract")
	writeContract(t, root, dir, "points_ledger", validContractMeta("points_ledger", "points_ledger", sha40), "# Points Ledger\n")

	r, _ = run(t, root, 0, "validate", "--json")
	if got := findCheck(t, r, "contracts"); got != "PASS" {
		t.Fatalf("fixed worktree contracts check = %s, want PASS", got)
	}
	r, _ = run(t, root, 1, "validate", "--scope", "baseline", "--knowledge-rev", badSHA, "--json")
	if got := findCheck(t, r, "contracts"); got != "FAIL" {
		t.Fatalf("broken baseline contracts check = %s, want FAIL", got)
	}
	expectDiagnostic(t, r, "KET_REPOSITORY_UNKNOWN")
}

func TestValidateDataContractsStrictErrors(t *testing.T) {
	t.Parallel()
	root := setupContractProject(t, "sha1")
	const dir = "contracts/data"
	const stem = ".ket/" + dir + "/"
	sha := strings.Repeat("a", 40)
	testgit.Write(t, root, stem+"unpaired_doc.md", "# Missing metadata\n")

	cases := []struct {
		id    string
		code  string
		field string
		value any
	}{
		{id: "bad_document", code: "KET_LINK_BROKEN", field: "document", value: "wrong.md"},
		{id: "bad_id", code: "KET_CONTRACT_INVALID", field: "contract_id", value: "wrong_id"},
		{id: "bad_owner_repo", code: "KET_REPOSITORY_UNKNOWN", field: "owner_repository", value: "unknown-owner"},
		{id: "bad_writer_repo", code: "KET_REPOSITORY_UNKNOWN", field: "declared_writers",
			value: []map[string]string{{"repository_id": "unknown-writer"}}},
		{id: "bad_reader_repo", code: "KET_REPOSITORY_UNKNOWN", field: "declared_readers",
			value: []map[string]string{{"repository_id": "unknown-reader"}}},
		{id: "bad_verify_repo", code: "KET_REPOSITORY_UNKNOWN", field: "verified_against",
			value: []verifiedAgainst{{RepositoryID: "unknown-verify", Revision: sha, VerifiedOn: "2026-11-30"}}},
		{id: "bad_date", code: "KET_CONTRACT_INVALID", field: "verified_against",
			value: []verifiedAgainst{{RepositoryID: "main", Revision: sha, VerifiedOn: "2026-02-30"}}},
		{id: "bad_oid", code: "KET_CONTRACT_INVALID", field: "verified_against",
			value: []verifiedAgainst{{RepositoryID: "main", Revision: strings.Repeat("a", 64), VerifiedOn: "2026-11-30"}}},
		{id: "blank_owner", code: "KET_CONTRACT_INVALID", field: "owners", value: []string{"  "}},
		{id: "blank_table", code: "KET_CONTRACT_INVALID", field: "tables", value: []map[string]string{{"name": "  "}}},
		{id: "blank_rules", code: "KET_CONTRACT_INVALID", field: "change_rules", value: "  "},
		{id: "duplicate_table", code: "KET_CONTRACT_INVALID", field: "tables",
			value: []map[string]string{{"name": "duplicate"}, {"name": "duplicate", "description": "Other description"}}},
	}
	for _, tc := range cases {
		m := validContractMeta(tc.id, tc.id, sha)
		m[tc.field] = tc.value
		writeContract(t, root, dir, tc.id, m, "# Test contract\n")
	}

	writeContract(t, root, dir, "unpaired_meta", validContractMeta("unpaired_meta", "unpaired_meta", sha), "# Missing body\n")
	if err := os.Remove(filepath.Join(root, stem+"unpaired_meta.md")); err != nil {
		t.Fatal(err)
	}
	testgit.Write(t, root, stem+"bad_json.md", "# Invalid JSON\n")
	testgit.Write(t, root, stem+"bad_json.meta.json", `{"schema_version":2,"schema_version":2}`)
	writeContract(t, root, dir+"/a", "dup_id", validContractMeta("dup_id", "table_a", sha), "# A\n")
	writeContract(t, root, dir+"/b", "dup_id", validContractMeta("dup_id", "table_b", sha), "# B\n")
	writeContract(t, root, dir, "broken_link", validContractMeta("broken_link", "broken_link", sha), "[missing](does-not-exist.md)\n")
	run(t, root, 0, "task", "init", "002-temp-task", "--json")
	writeContract(t, root, dir, "draft_link", validContractMeta("draft_link", "draft_link", sha),
		"[draft](../../iterations/002-temp-task/00-index.md)\n")

	r, _ := run(t, root, 1, "validate", "--json")
	if status := findCheck(t, r, "contracts"); status != "FAIL" {
		t.Fatalf("contracts check = %s, want FAIL: %+v", status, r.Diagnostics)
	}
	for _, tc := range cases {
		expectFileDiagnostic(t, r, dir+"/"+tc.id+".meta.json", tc.code)
	}
	for file, code := range map[string]string{
		"unpaired_doc.md":    "KET_CONTRACT_METADATA_MISSING",
		"unpaired_meta.md":   "KET_LINK_BROKEN",
		"bad_json.meta.json": "KET_SCHEMA_INVALID",
		"b/dup_id.meta.json": "KET_CONTRACT_INVALID",
		"broken_link.md":     "KET_LINK_BROKEN",
		"draft_link.md":      "KET_CONTEXT_SCOPE",
	} {
		expectFileDiagnostic(t, r, dir+"/"+file, code)
	}

	t.Run("self SHA-256 rejects SHA-1 checkpoint", func(t *testing.T) {
		root := setupContractProject(t, "sha256")
		writeContract(t, root, dir, "points_ledger", validContractMeta("points_ledger", "points_ledger", sha), "# Ledger\n")
		r, _ := run(t, root, 1, "validate", "--json")
		expectFileDiagnostic(t, r, dir+"/points_ledger.meta.json", "KET_CONTRACT_INVALID")
	})
}

func TestValidateDataContractsReviewRequiredChecks(t *testing.T) {
	t.Parallel()
	root := setupContractProject(t, "sha1")
	const dir = "contracts/data"
	sha40 := strings.Repeat("a", 40)

	// 1. Before any contract files exist, impact_rules references "points_ledger" -> REVIEW_REQUIRED, exit 0.
	r, _ := run(t, root, 0, "validate", "--json")
	if got := findCheck(t, r, "contracts"); got != "NEEDS_REVIEW" {
		t.Fatalf("contracts check = %s, want NEEDS_REVIEW (diagnostics: %+v)", got, r.Diagnostics)
	}
	if !contractHasDiagnostic(r, "KET_CONTRACT_UNDOCUMENTED", "REVIEW_REQUIRED") {
		t.Fatalf("expected REVIEW_REQUIRED KET_CONTRACT_UNDOCUMENTED, got %+v", r.Diagnostics)
	}

	// Verify baseline scope also reports REVIEW_REQUIRED when committed without contract files.
	undocSHA := commit(t, root, "impact rule with undocumented contract")
	r, _ = run(t, root, 0, "validate", "--scope", "baseline", "--knowledge-rev", undocSHA, "--json")
	if !contractHasDiagnostic(r, "KET_CONTRACT_UNDOCUMENTED", "REVIEW_REQUIRED") {
		t.Fatalf("baseline expected REVIEW_REQUIRED KET_CONTRACT_UNDOCUMENTED, got %+v", r.Diagnostics)
	}

	// 2. Document points_ledger, but reference an undeclared capability "loyalty" -> REVIEW_REQUIRED, exit 0.
	m := validContractMeta("points_ledger", "points_ledger", sha40)
	m["capabilities"] = []string{"points", "loyalty"}
	writeContract(t, root, dir, "points_ledger", m, "# Points Ledger\n")

	r, _ = run(t, root, 0, "validate", "--json")
	if got := findCheck(t, r, "contracts"); got != "NEEDS_REVIEW" {
		t.Fatalf("contracts check = %s, want NEEDS_REVIEW (diagnostics: %+v)", got, r.Diagnostics)
	}
	if contractHasDiagnostic(r, "KET_CONTRACT_UNDOCUMENTED", "") {
		t.Fatalf("unexpected KET_CONTRACT_UNDOCUMENTED after documenting points_ledger: %+v", r.Diagnostics)
	}
	if !contractHasDiagnostic(r, "KET_CAPABILITY_UNDECLARED", "REVIEW_REQUIRED") {
		t.Fatalf("expected REVIEW_REQUIRED KET_CAPABILITY_UNDECLARED, got %+v", r.Diagnostics)
	}

	// 3. Markdown cycle between two contracts is detected by markdown_cycles check (REVIEW_REQUIRED, exit 0).
	m["capabilities"] = []string{"points"}
	writeContract(t, root, dir, "points_ledger", m, "# Points Ledger\n\nSee [other](other_tbl.md).\n")
	writeContract(t, root, dir, "other_tbl", validContractMeta("other_tbl", "other_tbl", sha40),
		"# Other\n\nBack to [ledger](points_ledger.md).\n")
	r, _ = run(t, root, 0, "validate", "--json")
	if got := findCheck(t, r, "contracts"); got != "PASS" {
		t.Fatalf("contracts check = %s, want PASS (diagnostics: %+v)", got, r.Diagnostics)
	}
	if !contractHasDiagnostic(r, "KET_LINK_CYCLE", "REVIEW_REQUIRED") {
		t.Fatalf("expected REVIEW_REQUIRED KET_LINK_CYCLE for contract markdown cycle, got %+v", r.Diagnostics)
	}
}

func TestValidateCustomContractsDirectory(t *testing.T) {
	t.Parallel()
	root := setupContractProject(t, "sha1")
	const customDir = "docs/data-contracts"
	editJSON(t, filepath.Join(root, defaultKnowledgeDir), configFile, func(c map[string]any) {
		c["knowledge"].(map[string]any)["contracts_directory"] = customDir
	})
	sha40 := strings.Repeat("a", 40)
	writeContract(t, root, customDir, "points_ledger", validContractMeta("points_ledger", "points_ledger", sha40), "# Points Ledger\n")
	// Remove default contracts directory so only the custom directory exists.
	if err := os.RemoveAll(filepath.Join(root, ".ket/contracts")); err != nil {
		t.Fatal(err)
	}
	sha := commit(t, root, "custom contracts directory")
	r, _ := run(t, root, 0, "validate", "--json")
	if got := findCheck(t, r, "contracts"); got != "PASS" {
		t.Fatalf("custom dir worktree contracts check = %s, want PASS (%+v)", got, r.Diagnostics)
	}
	r, _ = run(t, root, 0, "validate", "--scope", "baseline", "--knowledge-rev", sha, "--json")
	if got := findCheck(t, r, "contracts"); got != "PASS" {
		t.Fatalf("custom dir baseline contracts check = %s, want PASS (%+v)", got, r.Diagnostics)
	}
}

func TestContractsIgnoreLegacyPathsForMetadata(t *testing.T) {
	t.Parallel()
	root := setupContractProject(t, "sha1")
	const dir = "contracts/data"
	sha40 := strings.Repeat("a", 40)

	editJSON(t, filepath.Join(root, defaultKnowledgeDir), configFile, func(c map[string]any) {
		c["policy"].(map[string]any)["legacy_paths"] = []string{dir + "/legacy/**"}
	})
	writeContract(t, root, dir, "points_ledger", validContractMeta("points_ledger", "points_ledger", sha40), "# Points Ledger\n")
	// Legacy contract metadata with invalid JSON and legacy markdown: must be ignored by Pass 1 and loadContracts.
	ket := filepath.Join(root, defaultKnowledgeDir)
	testgit.Write(t, ket, dir+"/legacy/old_contract.meta.json", "{not valid json")
	testgit.Write(t, ket, dir+"/legacy/old_contract.md", "# Legacy Contract\n")
	commit(t, root, "contracts with legacy path")

	r, _ := run(t, root, 0, "validate", "--json")
	if got := findCheck(t, r, "contracts"); got != "WARN" {
		t.Fatalf("contracts check = %s, want WARN for legacy markdown only (diagnostics: %+v)", got, r.Diagnostics)
	}
	if !contractHasDiagnostic(r, "KET_LEGACY_UNVERIFIED", "WARNING") {
		t.Fatalf("expected WARNING KET_LEGACY_UNVERIFIED, got %+v", r.Diagnostics)
	}
	if contractHasDiagnostic(r, "KET_SCHEMA_INVALID", "") {
		t.Fatalf("legacy .meta.json should have been ignored, got %+v", r.Diagnostics)
	}

	// ket scan uses loadContracts and must also ignore legacy .meta.json files.
	rScan, _ := run(t, root, 0, "scan", "--repo", "main", "--json")
	if contractHasDiagnostic(rScan, "KET_SCHEMA_INVALID", "") {
		t.Fatalf("loadContracts should ignore legacy .meta.json, got %+v", rScan.Diagnostics)
	}
}

func TestValidateContractsCaseInsensitiveDuplicateTable(t *testing.T) {
	t.Parallel()
	root := setupContractProject(t, "sha1")
	const dir = "contracts/data"
	sha40 := strings.Repeat("a", 40)

	writeContract(t, root, dir, "points_ledger", validContractMeta("points_ledger", "points_ledger", sha40), "# Points Ledger\n")
	writeContract(t, root, dir, "points_upper", validContractMeta("points_upper", "POINTS_LEDGER", sha40), "# Points Upper\n")

	r, _ := run(t, root, 1, "validate", "--json")
	expectDiagnostic(t, r, "KET_CONTRACT_INVALID")
}
