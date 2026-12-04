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

func contractCheckStatus(t *testing.T, r v2.Response, id string) string {
	t.Helper()
	checks, ok := r.Result["checks"].([]any)
	if !ok {
		t.Fatalf("missing checks in response: %+v", r.Result)
	}
	for _, raw := range checks {
		c := raw.(map[string]any)
		if c["id"] == id {
			return c["status"].(string)
		}
	}
	t.Fatalf("check %q not found in %v", id, checks)
	return ""
}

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
	if got := contractCheckStatus(t, r, "contracts"); got != "PASS" {
		t.Fatalf("worktree contracts check = %s, want PASS (diagnostics: %+v)", got, r.Diagnostics)
	}
	if len(r.Diagnostics) != 0 {
		t.Fatalf("expected 0 diagnostics, got %+v", r.Diagnostics)
	}

	// Baseline validate at goodSHA passes cleanly.
	r, _ = run(t, root, 0, "validate", "--scope", "baseline", "--knowledge-rev", goodSHA, "--json")
	if got := contractCheckStatus(t, r, "contracts"); got != "PASS" {
		t.Fatalf("baseline contracts check = %s, want PASS (diagnostics: %+v)", got, r.Diagnostics)
	}

	// Break contract in worktree only: worktree must fail (exit 1), baseline at goodSHA must still pass (exit 0).
	badMeta := validContractMeta("points_ledger", "points_ledger", sha40)
	badMeta["owner_repository"] = "ghost-repo"
	writeContract(t, root, dir, "points_ledger", badMeta, "# Points Ledger\n")

	r, _ = run(t, root, 1, "validate", "--json")
	if got := contractCheckStatus(t, r, "contracts"); got != "FAIL" {
		t.Fatalf("broken worktree contracts check = %s, want FAIL", got)
	}
	expectDiagnostic(t, r, "KET_REPOSITORY_UNKNOWN")

	r, _ = run(t, root, 0, "validate", "--scope", "baseline", "--knowledge-rev", goodSHA, "--json")
	if got := contractCheckStatus(t, r, "contracts"); got != "PASS" {
		t.Fatalf("baseline should stay isolated from worktree edits, got %s (%+v)", got, r.Diagnostics)
	}

	// Commit the broken contract and fix worktree: baseline fails (exit 1), worktree passes (exit 0).
	badSHA := commit(t, root, "broken contract")
	writeContract(t, root, dir, "points_ledger", validContractMeta("points_ledger", "points_ledger", sha40), "# Points Ledger\n")

	r, _ = run(t, root, 0, "validate", "--json")
	if got := contractCheckStatus(t, r, "contracts"); got != "PASS" {
		t.Fatalf("fixed worktree contracts check = %s, want PASS", got)
	}
	r, _ = run(t, root, 1, "validate", "--scope", "baseline", "--knowledge-rev", badSHA, "--json")
	if got := contractCheckStatus(t, r, "contracts"); got != "FAIL" {
		t.Fatalf("broken baseline contracts check = %s, want FAIL", got)
	}
	expectDiagnostic(t, r, "KET_REPOSITORY_UNKNOWN")
}

func TestValidateDataContractsStrictErrors(t *testing.T) {
	const dir = "contracts/data"
	sha40 := strings.Repeat("a", 40)

	cases := []struct {
		name     string
		hash     string
		setup    func(t *testing.T, root string)
		wantCode string
	}{
		{
			name: "missing paired markdown file",
			hash: "sha1",
			setup: func(t *testing.T, root string) {
				raw, _ := json.Marshal(validContractMeta("points_ledger", "points_ledger", sha40))
				testgit.Write(t, filepath.Join(root, defaultKnowledgeDir), dir+"/points_ledger.meta.json", string(raw))
			},
			wantCode: "KET_LINK_BROKEN",
		},
		{
			name: "missing paired metadata json file",
			hash: "sha1",
			setup: func(t *testing.T, root string) {
				testgit.Write(t, filepath.Join(root, defaultKnowledgeDir), dir+"/orphan.md", "# Orphan Contract\n")
			},
			wantCode: "KET_CONTRACT_METADATA_MISSING",
		},
		{
			name: "mismatched document filename",
			hash: "sha1",
			setup: func(t *testing.T, root string) {
				m := validContractMeta("points_ledger", "points_ledger", sha40)
				m["document"] = "other.md"
				writeContract(t, root, dir, "points_ledger", m, "# Points Ledger\n")
				testgit.Write(t, root, dir+"/other.md", "# Other\n")
			},
			wantCode: "KET_LINK_BROKEN",
		},
		{
			name: "mismatched contract_id vs basename",
			hash: "sha1",
			setup: func(t *testing.T, root string) {
				m := validContractMeta("points_ledger", "points_ledger", sha40)
				m["contract_id"] = "different_id"
				writeContract(t, root, dir, "points_ledger", m, "# Points Ledger\n")
			},
			wantCode: "KET_CONTRACT_INVALID",
		},
		{
			name: "duplicate contract_id across subdirectories",
			hash: "sha1",
			setup: func(t *testing.T, root string) {
				writeContract(t, root, dir+"/a", "points_ledger", validContractMeta("points_ledger", "tbl_a", sha40), "# A\n")
				writeContract(t, root, dir+"/b", "points_ledger", validContractMeta("points_ledger", "tbl_b", sha40), "# B\n")
			},
			wantCode: "KET_CONTRACT_INVALID",
		},
		{
			name: "duplicate table name within single contract",
			hash: "sha1",
			setup: func(t *testing.T, root string) {
				m := validContractMeta("points_ledger", "points_ledger", sha40)
				m["tables"] = []map[string]any{
					{"name": "points_ledger", "description": "first"},
					{"name": "points_ledger", "description": "second"},
				}
				writeContract(t, root, dir, "points_ledger", m, "# Points Ledger\n")
			},
			wantCode: "KET_CONTRACT_INVALID",
		},
		{
			name: "duplicate table name across contracts",
			hash: "sha1",
			setup: func(t *testing.T, root string) {
				writeContract(t, root, dir, "points_ledger", validContractMeta("points_ledger", "shared_tbl", sha40), "# A\n")
				writeContract(t, root, dir, "other_contract", validContractMeta("other_contract", "shared_tbl", sha40), "# B\n")
			},
			wantCode: "KET_CONTRACT_INVALID",
		},
		{
			name: "unregistered owner_repository",
			hash: "sha1",
			setup: func(t *testing.T, root string) {
				m := validContractMeta("points_ledger", "points_ledger", sha40)
				m["owner_repository"] = "unknown-owner"
				writeContract(t, root, dir, "points_ledger", m, "# Points Ledger\n")
			},
			wantCode: "KET_REPOSITORY_UNKNOWN",
		},
		{
			name: "unregistered declared_writers repository",
			hash: "sha1",
			setup: func(t *testing.T, root string) {
				m := validContractMeta("points_ledger", "points_ledger", sha40)
				m["declared_writers"] = []map[string]any{{"repository_id": "unknown-writer"}}
				writeContract(t, root, dir, "points_ledger", m, "# Points Ledger\n")
			},
			wantCode: "KET_REPOSITORY_UNKNOWN",
		},
		{
			name: "unregistered declared_readers repository",
			hash: "sha1",
			setup: func(t *testing.T, root string) {
				m := validContractMeta("points_ledger", "points_ledger", sha40)
				m["declared_readers"] = []map[string]any{{"repository_id": "unknown-reader"}}
				writeContract(t, root, dir, "points_ledger", m, "# Points Ledger\n")
			},
			wantCode: "KET_REPOSITORY_UNKNOWN",
		},
		{
			name: "unregistered verified_against repository",
			hash: "sha1",
			setup: func(t *testing.T, root string) {
				m := validContractMeta("points_ledger", "points_ledger", sha40)
				m["verified_against"] = []map[string]any{
					{"repository_id": "unknown-ver", "revision": sha40, "verified_on": "2026-11-30"},
				}
				writeContract(t, root, dir, "points_ledger", m, "# Points Ledger\n")
			},
			wantCode: "KET_REPOSITORY_UNKNOWN",
		},
		{
			name: "invalid calendar date in verified_against",
			hash: "sha1",
			setup: func(t *testing.T, root string) {
				m := validContractMeta("points_ledger", "points_ledger", sha40)
				m["verified_against"] = []map[string]any{
					{"repository_id": "main", "revision": sha40, "verified_on": "2026-02-30"},
				}
				writeContract(t, root, dir, "points_ledger", m, "# Points Ledger\n")
			},
			wantCode: "KET_CONTRACT_INVALID",
		},
		{
			name: "mismatched OID length for self sha1 repo",
			hash: "sha1",
			setup: func(t *testing.T, root string) {
				m := validContractMeta("points_ledger", "points_ledger", strings.Repeat("a", 64))
				writeContract(t, root, dir, "points_ledger", m, "# Points Ledger\n")
			},
			wantCode: "KET_CONTRACT_INVALID",
		},
		{
			name: "mismatched OID length for self sha256 repo",
			hash: "sha256",
			setup: func(t *testing.T, root string) {
				m := validContractMeta("points_ledger", "points_ledger", sha40)
				writeContract(t, root, dir, "points_ledger", m, "# Points Ledger\n")
			},
			wantCode: "KET_CONTRACT_INVALID",
		},
		{
			name: "malformed verified_against revision",
			hash: "sha1",
			setup: func(t *testing.T, root string) {
				m := validContractMeta("points_ledger", "points_ledger", "not-a-sha")
				writeContract(t, root, dir, "points_ledger", m, "# Points Ledger\n")
			},
			wantCode: "KET_SCHEMA_INVALID",
		},
		{
			name: "recorded contract with code_derived provenance",
			hash: "sha1",
			setup: func(t *testing.T, root string) {
				m := validContractMeta("points_ledger", "points_ledger", sha40)
				m["provenance"] = "code_derived"
				writeContract(t, root, dir, "points_ledger", m, "# Points Ledger\n")
			},
			wantCode: "KET_SCHEMA_INVALID",
		},
		{
			name: "recorded contract with ai_draft provenance",
			hash: "sha1",
			setup: func(t *testing.T, root string) {
				m := validContractMeta("points_ledger", "points_ledger", sha40)
				m["provenance"] = "ai_draft"
				writeContract(t, root, dir, "points_ledger", m, "# Points Ledger\n")
			},
			wantCode: "KET_SCHEMA_INVALID",
		},
		{
			name: "recorded contract with empty owners",
			hash: "sha1",
			setup: func(t *testing.T, root string) {
				m := validContractMeta("points_ledger", "points_ledger", sha40)
				m["owners"] = []string{}
				writeContract(t, root, dir, "points_ledger", m, "# Points Ledger\n")
			},
			wantCode: "KET_SCHEMA_INVALID",
		},
		{
			name: "blank owner string",
			hash: "sha1",
			setup: func(t *testing.T, root string) {
				m := validContractMeta("points_ledger", "points_ledger", sha40)
				m["owners"] = []string{"   "}
				writeContract(t, root, dir, "points_ledger", m, "# Points Ledger\n")
			},
			wantCode: "KET_CONTRACT_INVALID",
		},
		{
			name: "blank table name",
			hash: "sha1",
			setup: func(t *testing.T, root string) {
				m := validContractMeta("points_ledger", "   ", sha40)
				writeContract(t, root, dir, "points_ledger", m, "# Points Ledger\n")
			},
			wantCode: "KET_CONTRACT_INVALID",
		},
		{
			name: "blank change_rules",
			hash: "sha1",
			setup: func(t *testing.T, root string) {
				m := validContractMeta("points_ledger", "points_ledger", sha40)
				m["change_rules"] = "   "
				writeContract(t, root, dir, "points_ledger", m, "# Points Ledger\n")
			},
			wantCode: "KET_CONTRACT_INVALID",
		},
		{
			name: "broken markdown link inside contract document",
			hash: "sha1",
			setup: func(t *testing.T, root string) {
				writeContract(t, root, dir, "points_ledger", validContractMeta("points_ledger", "points_ledger", sha40),
					"# Points Ledger\n\nSee [missing](does-not-exist.md).\n")
			},
			wantCode: "KET_LINK_BROKEN",
		},
		{
			name: "cross-task markdown link inside contract document",
			hash: "sha1",
			setup: func(t *testing.T, root string) {
				run(t, root, 0, "task", "init", "002-temp-task", "--json")
				writeContract(t, root, dir, "points_ledger", validContractMeta("points_ledger", "points_ledger", sha40),
					"# Points Ledger\n\nSee [draft](../../iterations/002-temp-task/00-index.md).\n")
			},
			wantCode: "KET_CONTEXT_SCOPE",
		},
		{
			name: "strict json duplicate key in contract metadata",
			hash: "sha1",
			setup: func(t *testing.T, root string) {
				ket := filepath.Join(root, defaultKnowledgeDir)
				testgit.Write(t, ket, dir+"/points_ledger.meta.json", `{"schema_version":2,"schema_version":2}`)
				testgit.Write(t, ket, dir+"/points_ledger.md", "# Points Ledger\n")
			},
			wantCode: "KET_SCHEMA_INVALID",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root := setupContractProject(t, tc.hash)
			tc.setup(t, root)
			r, _ := run(t, root, 1, "validate", "--json")
			if got := contractCheckStatus(t, r, "contracts"); got != "FAIL" {
				t.Fatalf("contracts check = %s, want FAIL (diagnostics: %+v)", got, r.Diagnostics)
			}
			expectDiagnostic(t, r, tc.wantCode)
		})
	}
}

func TestValidateDataContractsReviewRequiredChecks(t *testing.T) {
	root := setupContractProject(t, "sha1")
	const dir = "contracts/data"
	sha40 := strings.Repeat("a", 40)

	// 1. Before any contract files exist, impact_rules references "points_ledger" -> REVIEW_REQUIRED, exit 0.
	r, _ := run(t, root, 0, "validate", "--json")
	if got := contractCheckStatus(t, r, "contracts"); got != "NEEDS_REVIEW" {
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
	if got := contractCheckStatus(t, r, "contracts"); got != "NEEDS_REVIEW" {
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
	if got := contractCheckStatus(t, r, "contracts"); got != "PASS" {
		t.Fatalf("contracts check = %s, want PASS (diagnostics: %+v)", got, r.Diagnostics)
	}
	if !contractHasDiagnostic(r, "KET_LINK_CYCLE", "REVIEW_REQUIRED") {
		t.Fatalf("expected REVIEW_REQUIRED KET_LINK_CYCLE for contract markdown cycle, got %+v", r.Diagnostics)
	}
}

func TestValidateCustomContractsDirectory(t *testing.T) {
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
	if got := contractCheckStatus(t, r, "contracts"); got != "PASS" {
		t.Fatalf("custom dir worktree contracts check = %s, want PASS (%+v)", got, r.Diagnostics)
	}
	r, _ = run(t, root, 0, "validate", "--scope", "baseline", "--knowledge-rev", sha, "--json")
	if got := contractCheckStatus(t, r, "contracts"); got != "PASS" {
		t.Fatalf("custom dir baseline contracts check = %s, want PASS (%+v)", got, r.Diagnostics)
	}
}

func TestContractsIgnoreLegacyPathsForMetadata(t *testing.T) {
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
	if got := contractCheckStatus(t, r, "contracts"); got != "WARN" {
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
	root := setupContractProject(t, "sha1")
	const dir = "contracts/data"
	sha40 := strings.Repeat("a", 40)

	writeContract(t, root, dir, "points_ledger", validContractMeta("points_ledger", "points_ledger", sha40), "# Points Ledger\n")
	writeContract(t, root, dir, "points_upper", validContractMeta("points_upper", "POINTS_LEDGER", sha40), "# Points Upper\n")

	r, _ := run(t, root, 1, "validate", "--json")
	expectDiagnostic(t, r, "KET_CONTRACT_INVALID")
}
