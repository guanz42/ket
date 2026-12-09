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
)

func stringSliceField(t *testing.T, m map[string]any, key string) []string {
	t.Helper()
	raw, ok := m[key].([]any)
	if !ok {
		t.Fatalf("%s missing or not an array: %#v", key, m[key])
	}
	out := make([]string, 0, len(raw))
	for _, item := range raw {
		out = append(out, item.(string))
	}
	return out
}

func TestImpactManagedKnowledgeAndGovernance(t *testing.T) {
	t.Parallel()
	root := testgit.Init(t, "sha1")
	ket := filepath.Join(root, defaultKnowledgeDir)
	run(t, root, 0, "setup", "--yes")
	const customEntry = "skills/knowledge/SKILL.md"
	testgit.Write(t, ket, customEntry, "# Project workflow\n")
	editJSON(t, ket, configFile, func(cfg map[string]any) {
		cfg["knowledge"].(map[string]any)["entrypoints"] = []string{"README.md", customEntry}
		cfg["capabilities"] = []any{
			map[string]any{"id": "points", "owners": []string{"team-a"}},
		}
		cfg["impact_rules"] = []any{
			map[string]any{
				"id": "api", "repository": "main", "glob": "api/**",
				"capabilities": []string{"points"}, "contracts": []string{}, "reason": "api rules",
			},
		}
		cfg["policy"].(map[string]any)["ci"] = map[string]any{
			"declaration_required_paths": []any{
				map[string]any{"repository": "main", "glob": "api/**"},
				map[string]any{"repository": "main", "glob": ".ket/decisions/**"},
			},
		}
	})
	testgit.Write(t, ket, "references/points/index.md", "[rules](rules.md)\n")
	testgit.Write(t, ket, "references/points/rules.md", "# Points rules\n")
	testgit.Write(t, ket, "references/points/rules.meta.json", `{
		"schema_version": 2,
		"document": "rules.md",
		"capability": "points",
		"owners": ["team-a"],
		"status": "recorded",
		"provenance": "written",
		"sources": [{"type": "doc", "ref": "SPEC-1"}],
		"coverage_check": true,
		"dimensions": {
			"action": ["grant", "revoke"],
			"state": ["active", "closed"]
		},
		"scenarios": [
			{"id": "s1", "when": {"action": "grant", "state": "active"}, "status": "defined", "sources": [{"type": "doc", "ref": "SPEC-1"}]},
			{"id": "s2", "when": {"action": "grant", "state": "closed"}, "status": "defined", "sources": [{"type": "doc", "ref": "SPEC-1"}]},
			{"id": "s3", "when": {"action": "revoke", "state": "active"}, "status": "defined", "sources": [{"type": "doc", "ref": "SPEC-1"}]},
			{"id": "s4", "when": {"action": "revoke", "state": "closed"}, "status": "defined", "sources": [{"type": "doc", "ref": "SPEC-1"}]}
		]
	}`)
	for _, id := range []string{"ADR-001", "ADR-002"} {
		testgit.Write(t, ket, "decisions/"+id+".md", "# "+id+"\n")
		testgit.Write(t, ket, "decisions/"+id+".meta.json", `{
			"schema_version": 2,
			"decision_id": "`+id+`",
			"document": "`+id+`.md",
			"status": "accepted",
			"decision_kind": "technical",
			"provenance": "written",
			"capabilities": ["points"],
			"contracts": [],
			"review_evidence": [{"system": "git-pr", "reference": "PR-1"}],
			"supersedes": []
		}`)
	}
	testgit.Write(t, root, "api/v1.go", "package api\n")
	run(t, root, 0, "task", "init", "002-snr-task")
	editJSON(t, ket, "iterations/002-snr-task/iteration.json", func(rec map[string]any) {
		rec["related_capabilities"] = []string{"points"}
	})
	base := commit(t, root, "clean baseline with two accepted ADRs")

	t.Run("offline governance and protected PR", func(t *testing.T) {
		// 1. Offline validate (worktree and baseline) must be cleanly completed with governance_status UNVERIFIED.
		for _, args := range [][]string{
			{"validate", "--task", "002-snr-task", "--json"},
			{"validate", "--scope", "baseline", "--json"},
		} {
			r, _ := run(t, root, 0, args...)
			if r.Status != "completed" {
				t.Fatalf("%v status = %q, want completed (diagnostics: %+v)", args, r.Status, r.Diagnostics)
			}
			resultField(t, r, "governance_status", "UNVERIFIED")
			if got := findCheck(t, r, "decisions"); got != "PASS" {
				t.Fatalf("%v decisions check = %q, want PASS", args, got)
			}
			if len(r.Diagnostics) != 0 {
				t.Fatalf("%v expected 0 diagnostics, got %+v", args, r.Diagnostics)
			}
		}

		// 2. Offline context (JSON and markdown) must also stay cleanly completed with governance_status UNVERIFIED.
		ctxResp, _ := run(t, root, 0, "context", "--task", "002-snr-task", "--json")
		if ctxResp.Status != "completed" {
			t.Fatalf("context status = %q, want completed (diagnostics: %+v)", ctxResp.Status, ctxResp.Diagnostics)
		}
		resultField(t, ctxResp, "governance_status", "UNVERIFIED")
		if len(ctxResp.Diagnostics) != 0 {
			t.Fatalf("context expected 0 diagnostics, got %+v", ctxResp.Diagnostics)
		}
		for _, raw := range ctxResp.Result["items"].([]any) {
			if raw.(map[string]any)["governance_status"] != "UNVERIFIED" {
				t.Fatalf("context item missing governance_status UNVERIFIED: %v", raw)
			}
		}
		var mdOut, mdErr bytes.Buffer
		if exit := Run(t.Context(), []string{"--root", root, "context", "--task", "002-snr-task", "--format", "markdown"}, strings.NewReader(""), &mdOut, &mdErr); exit != 0 {
			t.Fatalf("context markdown exit=%d stderr=%s", exit, mdErr.String())
		}
		if mdErr.Len() != 0 {
			t.Fatalf("expected empty stderr for clean context markdown, got: %q", mdErr.String())
		}
		if !strings.Contains(mdOut.String(), "Governance approval stays UNVERIFIED.") {
			t.Fatalf("markdown missing UNVERIFIED banner:\n%s", mdOut.String())
		}

		// 3. Protected PR gate must still emit REVIEW_REQUIRED KET_GOVERNANCE_UNVERIFIED ONLY for prerequisite ADR-001.
		testgit.Write(t, root, "api/v1.go", "package api\n// breaking\n")
		testgit.Write(t, ket, "decisions/ADR-002.md", "# Updated ADR-002\n")
		head := commit(t, root, "breaking api and knowledge changes")
		prArgs := []string{"validate", "--repo", "main", "--base", base, "--head", head,
			"--governance-baseline", base, "--json"}
		missing, _ := run(t, root, 1, prArgs...)
		expectDiagnostic(t, missing, "KET_CHANGE_DECLARATION_REQUIRED")
		if paths := stringSliceField(t, missing.Result, "declaration_required_paths"); !slices.Contains(paths, ".ket/decisions/ADR-002.md") {
			t.Fatalf("protected knowledge path missing from declaration requirements: %v", paths)
		}
		decl := map[string]any{
			"schema_version": 2, "repository_id": "main",
			"base_revision": base, "head_revision": head, "governance_revision": base,
			"change_kind": "breaking_contract", "impact_assessment": "confirmed",
			"knowledge_action": "updated", "adr_id": "ADR-001",
			"affected_capabilities": []string{"points"},
			"knowledge_refs":        []map[string]string{{"knowledge_revision": base, "path": "decisions/ADR-001.md"}},
		}
		declPath := filepath.Join(t.TempDir(), "decl.json")
		rawDecl, err := json.Marshal(decl)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(declPath, rawDecl, 0o600); err != nil {
			t.Fatal(err)
		}
		prResp, _ := run(t, root, 0, "validate", "--repo", "main", "--base", base, "--head", head,
			"--governance-baseline", base, "--change-declaration", declPath, "--json")
		resultField(t, prResp, "governance_status", "UNVERIFIED")
		if got := findCheck(t, prResp, "external_approval"); got != "NEEDS_REVIEW" {
			t.Fatalf("external_approval = %q, want NEEDS_REVIEW", got)
		}
		var govFiles []string
		for _, d := range prResp.Diagnostics {
			if d.Code == "KET_GOVERNANCE_UNVERIFIED" && d.Severity == "REVIEW_REQUIRED" {
				govFiles = append(govFiles, d.File)
			}
		}
		if !slices.Equal(govFiles, []string{"decisions/ADR-001.meta.json"}) {
			t.Fatalf("PR KET_GOVERNANCE_UNVERIFIED files = %v, want only ADR-001.meta.json", govFiles)
		}
		reviewItems := prResp.Result["review_items"].([]any)
		if len(reviewItems) != 1 || reviewItems[0].(map[string]any)["file"] != "decisions/ADR-001.meta.json" {
			t.Fatalf("unexpected review_items: %v", reviewItems)
		}
	})

	testgit.Run(t, root, "reset", "--hard", base)
	testgit.Run(t, root, "clean", "-fd")

	t.Run("knowledge-only and mixed changes", func(t *testing.T) {
		for _, path := range []string{
			"README.md", customEntry, "questions/Q-001.md", "decisions/ADR-001.md",
			"references/points/index.md", "contracts/data/orders.md", "archive/legacy.md",
			"templates/rules/rules.md", "iterations/002-snr-task/01-design.md",
		} {
			testgit.Write(t, ket, path, "# Updated content\n")
		}
		args := []string{"impact", "--base", base, "--worktree", "--json"}
		r, _ := run(t, root, 0, args...)
		resultField(t, r, "mapping_coverage", "NO_CHANGES")
		if files := stringSliceField(t, r.Result, "unmapped_files"); len(files) != 0 {
			t.Fatalf("knowledge-only impact has unmapped files: %v", files)
		}
		if files := stringSliceField(t, r.Result, "knowledge_files"); len(files) != 9 {
			t.Fatalf("expected nine managed knowledge paths: %v", files)
		}
		for _, raw := range r.Result["changed_files"].([]any) {
			if f := raw.(map[string]any); f["knowledge"] != true {
				t.Fatalf("expected knowledge marker: %+v", f)
			}
		}

		testgit.Write(t, root, "api/v1.go", "package api\n// mapped change\n")
		testgit.Write(t, root, "scripts/helper.sh", "#!/bin/sh\n")
		editJSON(t, ket, configFile, func(cfg map[string]any) {
			cfg["stages"] = map[string]any{"design": "01-design.md"}
		})
		r, _ = run(t, root, 0, args...)
		resultField(t, r, "mapping_coverage", "PARTIAL")
		if files := stringSliceField(t, r.Result, "unmapped_files"); !slices.Equal(files, []string{".ket/ket.json", "scripts/helper.sh"}) {
			t.Fatalf("unexpected unmapped paths: %v", files)
		}
		if candidates := r.Result["candidate_impacts"].([]any); len(candidates) != 1 {
			t.Fatalf("expected one mapped capability from api/v1.go: %+v", candidates)
		}
	})

	testgit.Run(t, root, "reset", "--hard", base)
	testgit.Run(t, root, "clean", "-fd")

	t.Run("explicit impact rule and external paths", func(t *testing.T) {
		declareExternal(t, root)
		addImpactRule(t, root, "main", ".ket/README.md")
		explicit := commit(t, root, "explicit knowledge path mapping")
		testgit.Write(t, ket, "README.md", "# explicitly mapped\n")
		testgit.Write(t, ket, "questions/Q-001.md", "# Q-001\n")
		head := commit(t, root, "change knowledge paths")
		r, _ := run(t, root, 0, "impact", "--repo", "main", "--base", explicit, "--head", head, "--json")
		resultField(t, r, "mapping_coverage", "FULL")
		if files := stringSliceField(t, r.Result, "knowledge_files"); !slices.Equal(files, []string{".ket/questions/Q-001.md"}) {
			t.Fatalf("expected only the unmapped question to count as knowledge: %v", files)
		}

		// Resolve the same paths through an external repository declaration.
		r, _ = run(t, root, 0, "impact", "--repo", "backend", "--repo-path", "backend="+root,
			"--base", explicit, "--head", head, "--json")
		resultField(t, r, "mapping_coverage", "NONE")
		if files := stringSliceField(t, r.Result, "knowledge_files"); len(files) != 0 {
			t.Fatalf("external paths classified as managed knowledge: %v", files)
		}
	})

	testgit.Run(t, root, "reset", "--hard", base)
	testgit.Run(t, root, "clean", "-fd")

	t.Run("renames within and across knowledge boundaries", func(t *testing.T) {
		testgit.Write(t, ket, "questions/Q-001.md", "question one body for rename detection\n")
		testgit.Write(t, ket, "questions/Q-002.md", "question two body for rename detection\n")
		base := commit(t, root, "base")

		if err := os.MkdirAll(filepath.Join(ket, "archive"), 0o755); err != nil {
			t.Fatal(err)
		}
		testgit.Run(t, root, "mv", ".ket/questions/Q-001.md", ".ket/archive/Q-001.md")
		headKnowledgeOnly := commit(t, root, "archive question")

		r, _ := run(t, root, 0, "impact", "--base", base, "--head", headKnowledgeOnly, "--json")
		if r.Status != "completed" {
			t.Fatalf("status = %q, want completed (diagnostics: %+v)", r.Status, r.Diagnostics)
		}
		resultField(t, r, "mapping_coverage", "NO_CHANGES")
		if got := stringSliceField(t, r.Result, "knowledge_files"); !slices.Equal(got, []string{".ket/archive/Q-001.md", ".ket/questions/Q-001.md"}) {
			t.Fatalf("knowledge_files = %v", got)
		}
		if entry := r.Result["changed_files"].([]any)[0].(map[string]any); entry["knowledge"] != true {
			t.Fatalf("expected knowledge=true on knowledge-only rename: %v", entry)
		}

		if err := os.MkdirAll(filepath.Join(root, "src"), 0o755); err != nil {
			t.Fatal(err)
		}
		testgit.Run(t, root, "mv", ".ket/questions/Q-002.md", "src/moved.go")
		headCross := commit(t, root, "move knowledge to code")

		r, _ = run(t, root, 0, "impact", "--base", headKnowledgeOnly, "--head", headCross, "--json")
		resultField(t, r, "mapping_coverage", "NONE")
		if got := stringSliceField(t, r.Result, "knowledge_files"); !slices.Equal(got, []string{".ket/questions/Q-002.md"}) {
			t.Fatalf("knowledge_files = %v", got)
		}
		if got := stringSliceField(t, r.Result, "unmapped_files"); !slices.Equal(got, []string{"src/moved.go"}) {
			t.Fatalf("unmapped_files = %v", got)
		}
		if entry := r.Result["changed_files"].([]any)[0].(map[string]any); entry["knowledge"] != nil {
			t.Fatalf("expected knowledge omitted on cross-boundary rename: %v", entry)
		}
	})
}
