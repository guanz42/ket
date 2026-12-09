package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"ket/internal/testgit"
	"ket/schemas/v2"
)

func TestProtectedPRUsesPinnedPolicyAndADR(t *testing.T) {
	t.Parallel()
	root := externalRepoProject(t)
	ket := filepath.Join(root, defaultKnowledgeDir)
	addImpactRule(t, root, "backend", "api/**")
	editJSON(t, ket, configFile, func(cfg map[string]any) {
		cfg["policy"].(map[string]any)["ci"] = map[string]any{
			"declaration_required_paths": []any{map[string]any{"repository": "backend", "glob": "api/**"}},
		}
	})
	governance := commit(t, root, "protected rules")

	code := testgit.Init(t, "sha1")
	testgit.Write(t, code, "api/public.go", "base")
	base := commit(t, code, "start")
	if err := os.Mkdir(filepath.Join(code, "internal"), 0o755); err != nil {
		t.Fatal(err)
	}
	testgit.Run(t, code, "mv", "api/public.go", "internal/public.go")
	head := commit(t, code, "move out of critical path")

	editJSON(t, ket, configFile, func(cfg map[string]any) {
		delete(cfg["policy"].(map[string]any), "ci")
		cfg["impact_rules"] = []any{}
	})
	adrPath := "decisions/ADR-001.md"
	testgit.Write(t, ket, adrPath, "# Public interface\n")
	testgit.Write(t, ket, "decisions/ADR-001.meta.json", `{
		"schema_version": 2, "decision_id": "ADR-001", "status": "accepted", "document": "ADR-001.md",
		"decision_kind": "technical", "provenance": "written",
		"capabilities": ["points"], "contracts": ["points-api"], "review_evidence": [], "supersedes": []
	}`)

	args := []string{"validate", "--repo", "backend", "--repo-path", "backend=" + code, "--base", base,
		"--head", head, "--governance-baseline", governance, "--json"}
	r, _ := run(t, root, 1, args...)
	expectDiagnostic(t, r, "KET_CHANGE_DECLARATION_REQUIRED")
	expectDiagnostic(t, r, "KET_IMPACT_UNMAPPED")
	if paths := r.Result["declaration_required_paths"].([]any); !slices.Equal(paths, []any{"api/public.go"}) {
		t.Fatalf("wrong policy paths: %v", paths)
	}
	if impact := r.Result["impact"].(map[string]any); impact["rules_revision"] != governance || impact["mapping_coverage"] != "PARTIAL" {
		t.Fatalf("wrong governance impact: %v", impact)
	}

	declaration := map[string]any{
		"schema_version": 2, "repository_id": "backend", "base_revision": base,
		"head_revision": head, "governance_revision": governance, "change_kind": "breaking_contract",
		"impact_assessment": "confirmed", "adr_id": "ADR-001",
	}
	declPath := filepath.Join(t.TempDir(), "declaration.json")
	validate := func(exit int, diagnostic string) v2.Response {
		t.Helper()
		data, err := json.Marshal(declaration)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(declPath, data, 0o600); err != nil {
			t.Fatal(err)
		}
		r, _ := run(t, root, exit, append(args, "--change-declaration", declPath)...)
		expectDiagnostic(t, r, diagnostic)
		return r
	}
	validate(1, "KET_CHANGE_DISPOSITION_MISSING")
	declaration["knowledge_action"] = "deferred"
	validate(1, "KET_DEFERRED_INVALID")
	declaration["deferred"] = map[string]any{
		"issue_ref": "ISSUE-1", "owner": "team-a", "target": map[string]string{"type": "milestone", "value": "next"},
	}
	validate(1, "KET_ADR_REQUIRED")
	declaration["head_revision"] = base
	validate(1, "KET_CHANGE_DECLARATION_STALE")
	declaration["head_revision"] = head

	declaration["emergency_exception"] = map[string]any{"reason": "release recovery"}
	validate(1, "KET_EMERGENCY_EXCEPTION_INVALID")
	declaration["emergency_exception"] = map[string]any{
		"reason": "release recovery", "approval_ref": "PR-1", "followup_issue": "ISSUE-2", "owner": "team-a",
		"target": map[string]string{"type": "date", "value": "2026-11-31"},
	}
	validate(1, "KET_EMERGENCY_EXCEPTION_INVALID")
	declaration["emergency_exception"].(map[string]any)["target"].(map[string]string)["value"] = "2026-12-01"
	r = validate(0, "KET_EMERGENCY_REVIEW_REQUIRED")
	resultField(t, r, "governance_status", "UNVERIFIED")
	first, _ := json.Marshal(r.Result["review_items"])
	r = validate(0, "KET_EMERGENCY_REVIEW_REQUIRED")
	repeat, _ := json.Marshal(r.Result["review_items"])
	if !bytes.Equal(first, repeat) {
		t.Fatal("review identifiers are not stable")
	}

	delete(declaration, "emergency_exception")
	rulesWithADR := commit(t, root, "commit ADR after the first protected baseline")
	args = []string{"validate", "--repo", "backend", "--repo-path", "backend=" + code,
		"--base", base, "--head", head, "--governance-baseline", rulesWithADR, "--json"}
	declaration["governance_revision"] = rulesWithADR
	declaration["knowledge_action"] = "updated"
	delete(declaration, "deferred")
	declaration["knowledge_refs"] = []map[string]string{{"knowledge_revision": governance, "path": adrPath}}
	validate(1, "KET_CHANGE_DECLARATION_INVALID")
	declaration["knowledge_refs"] = []map[string]string{{"knowledge_revision": rulesWithADR, "path": adrPath}}
	validate(0, "KET_GOVERNANCE_UNVERIFIED")

	args = []string{"--root", root, "validate", "--repo", "backend", "--repo-path", "backend=" + code,
		"--base", base, "--head", head, "--governance-baseline", rulesWithADR, "--change-declaration", "-", "--json"}
	var out, errOut bytes.Buffer
	input := strings.NewReader(read(t, filepath.Dir(declPath), filepath.Base(declPath)))
	if exit := Run(t.Context(), args, input, &out, &errOut); exit != 0 || errOut.Len() != 0 {
		t.Fatalf("stdin declaration exit=%d, stdout=%s stderr=%s", exit, &out, &errOut)
	}
}

func TestProtectedPRMissingInputsAndNormalValidate(t *testing.T) {
	t.Parallel()
	root := testgit.Init(t, "sha1")
	run(t, root, 0, "setup", "--yes")
	sha := commit(t, root, "initial")
	r, _ := run(t, root, 2, "validate", "--repo", "main", "--base", sha, "--head", sha, "--json")
	expectDiagnostic(t, r, "KET_GOVERNANCE_BASELINE_REQUIRED")
	r, _ = run(t, root, 0, "validate", "--repo", "main", "--repo-path", "main="+root,
		"--base", sha, "--head", sha, "--governance-baseline", sha, "--json")
	checked := r.Result["checks"].([]any)
	if !slices.ContainsFunc(checked, func(raw any) bool {
		item := raw.(map[string]any)
		return item["id"] == "change_governance" && item["status"] == "NOT_RUN"
	}) {
		t.Fatalf("optional declaration check was credited or omitted: %v", checked)
	}
	run(t, root, 0, "validate", "--json")
	bad := filepath.Join(t.TempDir(), "invalid.json")
	if err := os.WriteFile(bad, []byte(`{"schema_version":2,"schema_version":"keep-this-out-of-logs"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	r, raw := run(t, root, 2, "validate", "--repo", "main", "--repo-path", "main="+root,
		"--base", sha, "--head", strings.Repeat("a", 40), "--governance-baseline", sha, "--change-declaration", bad, "--json")
	expectDiagnostic(t, r, "KET_CHANGE_DECLARATION_INVALID")
	expectDiagnostic(t, r, "KET_GIT_REV_UNAVAILABLE")
	if strings.Contains(raw, "keep-this-out-of-logs") {
		t.Fatal("declaration input leaked into diagnostics")
	}
}
