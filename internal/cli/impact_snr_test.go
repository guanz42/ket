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

func TestImpactClassifiesManagedKnowledgePaths(t *testing.T) {
	t.Run("pure managed knowledge changes return NO_CHANGES without unmapped diagnostics", func(t *testing.T) {
		root := testgit.Init(t, "sha1")
		ket := filepath.Join(root, defaultKnowledgeDir)
		temporaryConfig(t, t.TempDir())
		run(t, root, 0, "setup", "--yes")
		const customEntry = "skills/knowledge/SKILL.md"
		editJSON(t, ket, configFile, func(cfg map[string]any) {
			cfg["knowledge"].(map[string]any)["entrypoints"] = []string{"README.md", customEntry}
		})
		testgit.Write(t, ket, customEntry, "# Project workflow\n")
		addImpactRule(t, root, "main", "src/**")
		base := commit(t, root, "base")

		run(t, root, 0, "task", "init", "001-snr-check")
		testgit.Write(t, ket, "README.md", "# updated entrypoint\n")
		testgit.Write(t, ket, customEntry, "# Updated project workflow\n")
		testgit.Write(t, ket, "questions/Q-001.md", "# Q-001\n")
		testgit.Write(t, ket, "decisions/ADR-001.md", "# ADR-001\n")
		testgit.Write(t, ket, "references/points/index.md", "# points\n")
		testgit.Write(t, ket, "contracts/data/orders.md", "# orders\n")
		testgit.Write(t, ket, "archive/legacy.md", "# legacy\n")
		testgit.Write(t, ket, "templates/rules/rules.md", "# template\n")

		r, _ := run(t, root, 0, "impact", "--base", base, "--worktree", "--json")
		if r.Status != "completed" {
			t.Fatalf("status = %q, want completed (diagnostics: %+v)", r.Status, r.Diagnostics)
		}
		resultField(t, r, "mapping_coverage", "NO_CHANGES")
		if unmapped := stringSliceField(t, r.Result, "unmapped_files"); len(unmapped) != 0 {
			t.Fatalf("unmapped_files = %v, want empty", unmapped)
		}
		knowledgeFiles := stringSliceField(t, r.Result, "knowledge_files")
		for _, want := range []string{
			".ket/README.md",
			".ket/" + customEntry,
			".ket/archive/legacy.md",
			".ket/contracts/data/orders.md",
			".ket/decisions/ADR-001.md",
			".ket/iterations/001-snr-check/iteration.json",
			".ket/questions/Q-001.md",
			".ket/references/points/index.md",
			".ket/templates/rules/rules.md",
		} {
			if !slices.Contains(knowledgeFiles, want) {
				t.Fatalf("knowledge_files missing %q: %v", want, knowledgeFiles)
			}
		}
		for _, raw := range r.Result["changed_files"].([]any) {
			entry := raw.(map[string]any)
			if entry["knowledge"] != true {
				t.Fatalf("expected changed_files entry %v to have knowledge=true", entry)
			}
		}
		_, text := run(t, root, 0, "impact", "--base", base, "--worktree")
		if !strings.Contains(text, "main impact | 0 paths (") || !strings.Contains(text, " knowledge) | mapping NO_CHANGES\n") {
			t.Fatalf("unexpected text summary: %q", text)
		}
	})

	t.Run("mixed changes exclude ket.json and keep code mapping coverage accurate", func(t *testing.T) {
		root := testgit.Init(t, "sha1")
		ket := filepath.Join(root, defaultKnowledgeDir)
		temporaryConfig(t, t.TempDir())
		run(t, root, 0, "setup", "--yes")
		addImpactRule(t, root, "main", "src/**")
		base := commit(t, root, "base")

		testgit.Write(t, ket, "questions/Q-001.md", "# Q-001\n")
		testgit.Write(t, root, "src/service.go", "package src\n")
		testgit.Write(t, root, "scripts/helper.sh", "#!/bin/sh\n")
		editJSON(t, ket, configFile, func(cfg map[string]any) {
			cfg["stages"] = map[string]any{"design": "01-design.md"}
		})

		r, _ := run(t, root, 0, "impact", "--base", base, "--worktree", "--json")
		resultField(t, r, "mapping_coverage", "PARTIAL")
		if got := stringSliceField(t, r.Result, "knowledge_files"); !slices.Equal(got, []string{".ket/questions/Q-001.md"}) {
			t.Fatalf("knowledge_files = %v, want [.ket/questions/Q-001.md]", got)
		}
		if got := stringSliceField(t, r.Result, "unmapped_files"); !slices.Equal(got, []string{".ket/ket.json", "scripts/helper.sh"}) {
			t.Fatalf("unmapped_files = %v, want [.ket/ket.json scripts/helper.sh]", got)
		}
		var unmappedDiags []string
		for _, d := range r.Diagnostics {
			if d.Code == "KET_IMPACT_UNMAPPED" {
				unmappedDiags = append(unmappedDiags, d.File)
			}
		}
		if !slices.Equal(unmappedDiags, []string{".ket/ket.json", "scripts/helper.sh"}) {
			t.Fatalf("KET_IMPACT_UNMAPPED files = %v, want [.ket/ket.json scripts/helper.sh]", unmappedDiags)
		}
		if candidates := r.Result["candidate_impacts"].([]any); len(candidates) != 2 {
			t.Fatalf("expected capability+contract candidates for src/service.go, got %v", candidates)
		}
	})

	t.Run("explicit impact_rules take precedence over managed knowledge classification", func(t *testing.T) {
		root := testgit.Init(t, "sha1")
		ket := filepath.Join(root, defaultKnowledgeDir)
		temporaryConfig(t, t.TempDir())
		run(t, root, 0, "setup", "--yes")
		addImpactRule(t, root, "main", ".ket/README.md")
		base := commit(t, root, "base")

		testgit.Write(t, ket, "README.md", "# explicitly mapped skill\n")
		testgit.Write(t, ket, "questions/Q-001.md", "# Q-001\n")

		r, _ := run(t, root, 0, "impact", "--base", base, "--worktree", "--json")
		if r.Status != "completed" {
			t.Fatalf("status = %q, want completed (diagnostics: %+v)", r.Status, r.Diagnostics)
		}
		resultField(t, r, "mapping_coverage", "FULL")
		if got := stringSliceField(t, r.Result, "knowledge_files"); !slices.Equal(got, []string{".ket/questions/Q-001.md"}) {
			t.Fatalf("knowledge_files = %v, want only Q-001.md", got)
		}
		if got := stringSliceField(t, r.Result, "unmapped_files"); len(got) != 0 {
			t.Fatalf("unmapped_files = %v, want empty", got)
		}
		if candidates := r.Result["candidate_impacts"].([]any); len(candidates) != 2 {
			t.Fatalf("expected explicit rule candidates for .ket/README.md, got %v", candidates)
		}
	})

	t.Run("renames within knowledge vs across knowledge and code boundary", func(t *testing.T) {
		root := testgit.Init(t, "sha1")
		ket := filepath.Join(root, defaultKnowledgeDir)
		temporaryConfig(t, t.TempDir())
		run(t, root, 0, "setup", "--yes")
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

	t.Run("external repository paths are never classified as managed knowledge", func(t *testing.T) {
		root, _ := bindingFixture(t)
		commit(t, root, "commit config")
		code := testgit.Init(t, "sha1")
		testgit.Write(t, code, "README.md", "base\n")
		base := commit(t, code, "base")
		testgit.Write(t, code, ".ket/README.md", "external skill file\n")
		testgit.Write(t, code, ".ket/questions/Q-001.md", "external knowledge doc\n")
		head := commit(t, code, "add colliding names")

		r, _ := run(t, root, 0, "impact", "--repo", "backend", "--repo-path", "backend="+code,
			"--base", base, "--head", head, "--json")
		resultField(t, r, "mapping_coverage", "NONE")
		if got := stringSliceField(t, r.Result, "knowledge_files"); len(got) != 0 {
			t.Fatalf("external repo knowledge_files = %v, want empty", got)
		}
		if got := stringSliceField(t, r.Result, "unmapped_files"); !slices.Equal(got, []string{".ket/README.md", ".ket/questions/Q-001.md"}) {
			t.Fatalf("external repo unmapped_files = %v", got)
		}
	})

	t.Run("subdirectory knowledge root respects prefix boundary", func(t *testing.T) {
		repo := testgit.Init(t, "sha1")
		temporaryConfig(t, t.TempDir())
		sub := filepath.Join(repo, "docs-ket")
		if err := os.MkdirAll(sub, 0o755); err != nil {
			t.Fatal(err)
		}
		run(t, sub, 0, "setup", "--yes", "--project-id", "subproj")
		base := commit(t, repo, "base")

		testgit.Write(t, repo, "docs-ket/README.md", "# sub skill\n")
		testgit.Write(t, repo, "docs-ket/questions/Q-001.md", "# sub Q-001\n")
		testgit.Write(t, repo, "docs-ket/templates/rules/rules.md", "# sub tpl\n")
		editJSON(t, sub, configFile, func(cfg map[string]any) {
			cfg["stages"] = map[string]any{"design": "01-design.md"}
		})
		testgit.Write(t, repo, "SKILL.md", "# root unrelated skill\n")
		testgit.Write(t, repo, "questions/Q-001.md", "# root unrelated\n")

		r, _ := run(t, sub, 0, "impact", "--base", base, "--worktree", "--json")
		resultField(t, r, "mapping_coverage", "NONE")
		if got := stringSliceField(t, r.Result, "knowledge_files"); !slices.Equal(got, []string{
			"docs-ket/README.md",
			"docs-ket/questions/Q-001.md",
			"docs-ket/templates/rules/rules.md",
		}) {
			t.Fatalf("subdirectory knowledge_files = %v", got)
		}
		if got := stringSliceField(t, r.Result, "unmapped_files"); !slices.Equal(got, []string{
			"SKILL.md",
			"docs-ket/ket.json",
			"questions/Q-001.md",
		}) {
			t.Fatalf("subdirectory unmapped_files = %v", got)
		}
	})

	t.Run("protected PR declaration_required_paths still covers managed knowledge paths", func(t *testing.T) {
		root := testgit.Init(t, "sha1")
		ket := filepath.Join(root, defaultKnowledgeDir)
		temporaryConfig(t, t.TempDir())
		run(t, root, 0, "setup", "--yes")
		editJSON(t, ket, configFile, func(cfg map[string]any) {
			cfg["policy"].(map[string]any)["ci"] = map[string]any{
				"declaration_required_paths": []any{
					map[string]any{"repository": "main", "glob": ".ket/decisions/**"},
				},
			}
		})
		base := commit(t, root, "governance baseline")
		testgit.Write(t, ket, "decisions/ADR-009.md", "# ADR-009\n")
		head := commit(t, root, "add adr doc")

		r, _ := run(t, root, 1, "validate", "--repo", "main", "--base", base, "--head", head,
			"--governance-baseline", base, "--json")
		expectDiagnostic(t, r, "KET_CHANGE_DECLARATION_REQUIRED")
		for _, d := range r.Diagnostics {
			if d.Code == "KET_IMPACT_UNMAPPED" {
				t.Fatalf("unexpected KET_IMPACT_UNMAPPED for managed knowledge file: %+v", d)
			}
		}
		if req := stringSliceField(t, r.Result, "declaration_required_paths"); !slices.Equal(req, []string{".ket/decisions/ADR-009.md"}) {
			t.Fatalf("declaration_required_paths = %v, want [.ket/decisions/ADR-009.md]", req)
		}
		impact := r.Result["impact"].(map[string]any)
		if kf := stringSliceField(t, impact, "knowledge_files"); !slices.Equal(kf, []string{".ket/decisions/ADR-009.md"}) {
			t.Fatalf("impact.knowledge_files = %v", kf)
		}
		if impact["mapping_coverage"] != "NO_CHANGES" {
			t.Fatalf("impact.mapping_coverage = %v, want NO_CHANGES", impact["mapping_coverage"])
		}
	})
}

func TestOfflineValidateAndContextGovernanceSNRAndPRGatePreserved(t *testing.T) {
	root := testgit.Init(t, "sha1")
	ket := filepath.Join(root, defaultKnowledgeDir)
	temporaryConfig(t, t.TempDir())
	run(t, root, 0, "setup", "--yes")
	editJSON(t, ket, configFile, func(cfg map[string]any) {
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
	head := commit(t, root, "breaking api change")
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
}
