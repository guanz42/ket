package cli

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"ket/internal/testgit"
)

func TestQuickContextFilesUsePinnedKnowledgeAndIsolateTasks(t *testing.T) {
	t.Parallel()
	root := setupQuickContextRepo(t)
	testgit.Write(t, root, ".ket/contracts/data/renewals.md", "# Renewals contract\n")
	testgit.Write(t, root, ".ket/contracts/data/renewals.meta.json", `{
  "schema_version": 2, "contract_id": "renewals", "document": "renewals.md",
  "kind": "data_table", "status": "recorded", "provenance": "written", "tables": [{"name": "renewals"}],
  "owner_repository": "main", "owners": ["alice"], "declared_writers": [], "declared_readers": [],
  "capabilities": [], "change_rules": "Coordinate changes with the owner"
}`)
	testgit.Write(t, root, ".ket/questions/Q-001.md", "# Renewal question\n")
	testgit.Write(t, root, ".ket/questions/Q-001.meta.json", `{
  "schema_version": 2, "question_id": "Q-001", "document": "Q-001.md", "capability": "subscription",
  "status": "open", "owner": "alice", "raised_by": "alice", "raised_on": "2026-12-09"
}`)
	testgit.Write(t, root, ".ket/decisions/ADR-001.md", "# Accepted renewal decision\n")
	testgit.Write(t, root, ".ket/decisions/ADR-001.meta.json", `{
  "schema_version": 2, "decision_id": "ADR-001", "document": "ADR-001.md", "decision_kind": "technical",
  "status": "accepted", "provenance": "written", "capabilities": ["subscription"], "contracts": [],
  "review_evidence": [{"system": "git-commit", "reference": "reviewed"}], "supersedes": []
}`)
	testgit.Write(t, root, ".ket/references/subscription/rules-ai.md", "# Candidate body marker\n")
	testgit.Write(t, root, ".ket/references/subscription/rules-ai.meta.json", `{
  "schema_version": 2, "document": "rules-ai.md", "capability": "subscription",
  "owners": ["alice"], "status": "draft", "provenance": "ai_draft"
}`)
	testgit.Write(t, root, ".ket/references/subscription/rules.md", "# Pinned subscription rules\n")
	testgit.Write(t, root, ".ket/iterations/001-other/00-index.md", "# Committed task body marker\n")
	testgit.Write(t, root, ".ket/iterations/001-other/iteration.json", "{invalid committed metadata")
	base := commit(t, root, "quick context baseline")
	testgit.Write(t, root, ".ket/references/subscription/rules.md", `# New HEAD rules

[Another iteration](../../iterations/001-other/00-index.md)
`)
	commit(t, root, "later knowledge")
	testgit.Write(t, root, ".ket/references/subscription/rules.md", "# Uncommitted rules\n")
	testgit.Write(t, root, ".ket/iterations/001-other/00-index.md", "# Uncommitted task body marker\n")

	single, _ := run(t, root, 0, "context", "--files", "src/renew.go", "--knowledge-rev", base, "--json")
	if tables := single.Result["summary"].(map[string]any)["related_tables"].([]any); len(tables) != 0 {
		t.Fatalf("capability-only path assembled an unrelated contract: %v", tables)
	}
	args := []string{"context", "--files", `./src/renew.go,db\renew.sql`, "--files", "db/renew.sql", "--knowledge-rev", base}
	r, _ := run(t, root, 0, append(slices.Clone(args), "--json")...)
	resultField(t, r, "mode", "files")
	resultField(t, r, "task_slug", nil)
	resultField(t, r, "repository_id", "main")
	resultField(t, r, "resolved_revision", base)
	resultField(t, r, "snapshot_consistency", "fixed_git_commits")
	if got := r.Result["target_files"].([]any); !slices.Equal(got, []any{"db/renew.sql", "src/renew.go"}) {
		t.Fatalf("normalized target files = %v", got)
	}
	wantItems := map[string]string{
		"references/subscription/rules.md":    "AUTHORITATIVE",
		"references/subscription/rules-ai.md": "CANDIDATE",
		"decisions/ADR-001.md":                "AUTHORITATIVE",
		"contracts/data/renewals.md":          "AUTHORITATIVE",
		"questions/Q-001.md":                  "CANDIDATE",
	}
	for _, raw := range r.Result["items"].([]any) {
		item := raw.(map[string]any)
		name := item["path"].(string)
		if strings.HasPrefix(name, "iterations/") || item["source_kind"] != "git_tree" {
			t.Fatalf("unscoped item: %v", item)
		}
		if want, ok := wantItems[name]; ok {
			if item["eligibility"] != want {
				t.Fatalf("%s eligibility = %v, want %s", name, item["eligibility"], want)
			}
			delete(wantItems, name)
		}
	}
	if len(wantItems) != 0 {
		t.Fatalf("missing quick context items: %v", wantItems)
	}
	if questions := r.Result["summary"].(map[string]any)["open_questions"].([]any); len(questions) != 1 {
		t.Fatalf("expected one related open question: %v", questions)
	}
	_, md := run(t, root, 0, append(slices.Clone(args), "--format", "markdown")...)
	if !strings.HasPrefix(md, "# Context (files) — main, 2 target files\n") ||
		!strings.Contains(md, "Pinned subscription rules") {
		t.Fatalf("quick markdown missing header or pinned rules:\n%s", md)
	}
	_, expanded := run(t, root, 0, append(slices.Clone(args), "--format", "markdown", "--include-candidates")...)
	if strings.Contains(md, "Candidate body marker") || !strings.Contains(expanded, "Candidate body marker") {
		t.Fatal("candidate body visibility changed")
	}
	for _, forbidden := range []string{"task body marker", "Uncommitted rules", "New HEAD rules", "## Selected task"} {
		if strings.Contains(expanded, forbidden) {
			t.Fatalf("quick markdown included %q:\n%s", forbidden, expanded)
		}
	}
	r, raw := run(t, root, 1, "context", "--files", "src/renew.go", "--json")
	expectDiagnostic(t, r, "KET_CONTEXT_SCOPE")
	if strings.Contains(raw, `"category":"task"`) || strings.Contains(raw, "invalid committed metadata") {
		t.Fatalf("quick context read the linked task: %s", raw)
	}
}

func TestQuickContextWorktreeAndLimitedDiscovery(t *testing.T) {
	t.Parallel()
	root := setupQuickContextRepo(t)

	testgit.Write(t, root, "src/renew.go", "original")
	testgit.Write(t, root, ".gitignore", "ignored.go\n")
	commit(t, root, "clean quick context baseline")

	for _, tc := range []struct {
		args     []string
		unmapped []any
		hint     string
	}{
		{args: []string{"--files", "unknown.go"}, unmapped: []any{"unknown.go"}, hint: "No impact_rules matched"},
		{args: []string{"--worktree"}, unmapped: []any{}, hint: "No target files in the worktree"},
	} {
		args := append([]string{"context", "--json"}, tc.args...)
		r, raw := run(t, root, 0, args...)
		resultField(t, r, "discovery_status", "LIMITED")
		if got := r.Result["unmapped_files"].([]any); !slices.Equal(got, tc.unmapped) {
			t.Fatalf("unmapped files = %v, want %v", got, tc.unmapped)
		}
		for _, want := range []string{tc.hint, "Declared capabilities:", "subscription (@alice"} {
			if !strings.Contains(raw, want) {
				t.Fatalf("missing navigation hint %q: %s", want, raw)
			}
		}
		if strings.Contains(raw, "iteration.json") || strings.Contains(raw, "KET_TASK_NOT_FOUND") {
			t.Fatalf("limited quick context reported a missing task: %s", raw)
		}
	}

	testgit.Write(t, root, "src/renew.go", "staged change")
	testgit.Run(t, root, "add", "src/renew.go")
	testgit.Write(t, root, "src/new.go", "untracked")
	testgit.Write(t, root, "ignored.go", "ignored")
	testgit.Write(t, root, ".ket/iterations/001-other/00-index.md", "# Parallel task draft\n")
	r, raw := run(t, root, 0, "context", "--worktree", "--json")
	resultField(t, r, "mode", "worktree")
	resultField(t, r, "snapshot_consistency", "best_effort")
	resultField(t, r, "discovery_status", "COMPLETE")
	if got := r.Result["target_files"].([]any); !slices.Equal(got, []any{"src/new.go", "src/renew.go"}) {
		t.Fatalf("worktree target files = %v", got)
	}
	if !strings.Contains(raw, `"path":"references/subscription/rules.md"`) {
		t.Fatalf("mapped worktree paths did not assemble the rule: %s", raw)
	}

	r, _ = run(t, root, 0, "context", "--files", "src/renew.go,unknown.go", "--json")
	resultField(t, r, "discovery_status", "LIMITED")
	if got := r.Result["unmapped_files"].([]any); !slices.Equal(got, []any{"unknown.go"}) {
		t.Fatalf("unmapped files = %v", got)
	}
}

func TestQuickContextMultiRepoSelectionAndOverrides(t *testing.T) {
	t.Parallel()
	root := setupV2ContextRepo(t)

	testgit.Write(t, root, ".ket/references/subscription/index.md", "# Subscription navigation\n")
	commit(t, root, "multi-repo baseline")
	code := testgit.Init(t, "sha1")
	testgit.Write(t, code, "README.md", "code repository")
	commit(t, code, "external baseline")
	testgit.Write(t, code, "src/subscription/renew.go", "new path")

	r, _ := run(t, root, 2, "context", "--files", "src/subscription/renew.go", "--json")
	expectDiagnostic(t, r, "KET_INPUT_REQUIRED")
	r, _ = run(t, root, 1, "context", "--worktree", "--repo", "unknown", "--json")
	expectDiagnostic(t, r, "KET_REPOSITORY_UNKNOWN")
	r, _ = run(t, root, 2, "context", "--worktree", "--repo", "billing-svc", "--json")
	expectDiagnostic(t, r, "KET_REPOSITORY_MAPPING_REQUIRED")
	r, _ = run(t, root, 0, "context", "--files", "src/subscription/renew.go", "--repo", "billing-svc", "--json")
	resultField(t, r, "repository_id", "billing-svc")

	r, raw := run(t, root, 0, "context", "--worktree", "--repo", "billing-svc", "--repo-path", "billing-svc="+code, "--json")
	resultField(t, r, "repository_id", "billing-svc")
	if got := r.Result["target_files"].([]any); !slices.Equal(got, []any{"src/subscription/renew.go"}) {
		t.Fatalf("external worktree target files = %v", got)
	}
	if !strings.Contains(raw, `"path":"references/subscription/index.md"`) {
		t.Fatalf("external paths did not match the impact rule: %s", raw)
	}
}

func TestQuickContextInputValidation(t *testing.T) {
	t.Parallel()
	root := testgit.Init(t, "sha1")
	for _, flags := range [][]string{
		{},
		{"--task", "001-sample", "--worktree"},
		{"--task", "001-sample", "--files", "x.go"},
		{"--task", "001-sample", "--repo", "main"},
		{"--task", "001-sample", "--repo-path", "main=" + root},
		{"--worktree", "--files", "x.go"},
		{"--worktree", "--include-worktree"},
		{"--files", "x.go", "--include-worktree"},
		{"--files", "x.go", "--format", "markdown"},
		{"--files", "x.go", "--include-candidates"},
		{"--files", "x.go,"},
	} {
		args := append([]string{"context", "--json"}, flags...)
		r, _ := run(t, root, 2, args...)
		expectDiagnostic(t, r, "KET_INPUT_REQUIRED")
	}
	run(t, root, 0, "setup", "--yes")
	commit(t, root, "quick context config")
	for _, name := range []string{".", "../escape.go", "src/../x.go", "/tmp/x.go", "src/.git/config", "src//x.go"} {
		r, _ := run(t, root, 2, "context", "--files", name, "--json")
		expectDiagnostic(t, r, "KET_INPUT_REQUIRED")
	}
}

func TestContextRangeAndBudgetInputValidation(t *testing.T) {
	t.Parallel()
	const modes = "context requires exactly one of --task SLUG, --worktree, --files PATH[,PATH...] or --base REV"
	const budget = "--max-bytes must be between 1024 and 262144"
	root := t.TempDir()
	for _, tc := range []struct {
		flags []string
		want  string
	}{
		{flags: []string{"--base", "HEAD", "--task", "001-sample"}, want: modes},
		{flags: []string{"--base", "HEAD", "--worktree"}, want: modes},
		{flags: []string{"--base", "HEAD", "--files", "x.go"}, want: modes},
		{flags: []string{"--head", "HEAD"}, want: "--head requires --base REV"},
		{flags: []string{"--worktree", "--head", "HEAD"}, want: "--head requires --base REV"},
		{flags: []string{"--base", "HEAD", "--max-bytes", "1024"}, want: "--max-bytes requires --format markdown"},
		{flags: []string{"--base", "HEAD", "--max-bytes", "0", "--format", "markdown"}, want: budget},
		{flags: []string{"--base", "HEAD", "--max-bytes", "1023", "--format", "markdown"}, want: budget},
		{flags: []string{"--base", "HEAD", "--max-bytes", "262145", "--format", "markdown"}, want: budget},
	} {
		args := append([]string{"context", "--json"}, tc.flags...)
		r, _ := run(t, root, 2, args...)
		expectDiagnostic(t, r, "KET_INPUT_REQUIRED")
		if got := r.Diagnostics[0].Message; got != tc.want {
			t.Errorf("context %v: diagnostic = %q, want %q", tc.flags, got, tc.want)
		}
	}
}

func TestQuickContextCommitRange(t *testing.T) {
	t.Parallel()
	root := setupQuickContextRepo(t)
	testgit.Write(t, root, "src/old.go", "package renewals\n")
	base := commit(t, root, "code and knowledge baseline")
	testgit.Run(t, root, "mv", "src/old.go", "src/new.go")
	testgit.Write(t, root, "src/renew.go", "package subscriptions\n")
	testgit.Write(t, root, ".ket/references/subscription/rules.md", "# Rule in range head\n")
	head := commit(t, root, "rename and add code, update knowledge")

	r, raw := run(t, root, 0,
		"context", "--base", base, "--head", head, "--knowledge-rev", base, "--json",
	)
	resultField(t, r, "mode", "range")
	resultField(t, r, "snapshot_consistency", "fixed_git_commits")
	resultField(t, r, "base_revision", base)
	resultField(t, r, "head_revision", head)
	resultField(t, r, "resolved_revision", base)
	resultField(t, r, "discovery_status", "COMPLETE")
	wantPaths := []any{"src/new.go", "src/old.go", "src/renew.go"}
	if got := r.Result["target_files"].([]any); !slices.Equal(got, wantPaths) {
		t.Fatalf("range target files = %v, want %v", got, wantPaths)
	}
	if !strings.Contains(raw, `"path":"references/subscription/rules.md"`) {
		t.Fatalf("range did not assemble the mapped rule: %s", raw)
	}

	testgit.Write(t, root, "src/worktree-only.go", "package worktree\n")
	r, _ = run(t, root, 0, "context", "--base", "HEAD~1", "--json")
	resultField(t, r, "base_revision", base)
	resultField(t, r, "head_revision", head)
	resultField(t, r, "resolved_revision", head)
	if got := r.Result["target_files"].([]any); !slices.Equal(got, wantPaths) {
		t.Fatalf("range with default HEAD included worktree files: %v", got)
	}

	r, raw = run(t, root, 0, "context", "--base", head, "--json")
	resultField(t, r, "discovery_status", "LIMITED")
	if len(r.Result["target_files"].([]any)) != 0 || !strings.Contains(raw, "No target files in the selected commit range") {
		t.Fatalf("empty range did not explain the missing target files: %s", raw)
	}
	r, _ = run(t, root, 2, "context", "--base", "missing-ref", "--json")
	expectDiagnostic(t, r, "KET_GIT_REV_UNAVAILABLE")
}

func TestQuickContextMarkdownBudget(t *testing.T) {
	t.Parallel()
	root := setupQuickContextRepo(t)
	const rule = "references/subscription/rules.md"
	const oversized = "references/subscription/rules-a.md"
	const candidate = "references/subscription/rules-ai.md"
	testgit.Write(t, root, ".ket/"+rule, "# Confirmed rule\n"+strings.Repeat("续费", 25)+"\n")
	testgit.Write(t, root, ".ket/"+oversized, "# Oversized rule\n"+strings.Repeat("x", 3000)+"\n")
	testgit.Write(t, root, ".ket/references/subscription/rules-a.meta.json", `{
  "schema_version": 2, "document": "rules-a.md", "capability": "subscription", "owners": ["alice"],
  "status": "recorded", "provenance": "written", "sources": [{"type": "doc", "ref": "SPEC-2"}]
}`)
	testgit.Write(t, root, ".ket/"+candidate, "# Candidate rule\n"+strings.Repeat("y", 500)+"\n")
	testgit.Write(t, root, ".ket/references/subscription/rules-ai.meta.json", `{
  "schema_version": 2, "document": "rules-ai.md", "capability": "subscription", "owners": ["alice"],
  "status": "draft", "provenance": "ai_draft"
}`)
	// The entrypoint is discovered first and would compete with the rule for space.
	testgit.Write(t, root, ".ket/README.md", "# Entrypoint\n"+strings.Repeat("z", 500)+"\n")
	commit(t, root, "quick markdown budget fixtures")

	const limit = 2048
	args := []string{"context", "--files", "src/renew.go", "--format", "markdown", "--include-candidates",
		"--max-bytes", fmt.Sprint(limit)}
	_, md := run(t, root, 0, args...)
	if len(md) > limit {
		t.Fatalf("markdown budget exceeded: %d > %d", len(md), limit)
	}
	for _, want := range []string{
		"# Confirmed rule", "Omission reasons: markdown_render_budget=3",
		"Budget-omitted paths: README.md, " + oversized + ", " + candidate,
	} {
		if !strings.Contains(md, want) {
			t.Errorf("missing %q in markdown:\n%s", want, md)
		}
	}
	for _, omit := range []string{"# Oversized rule", "# Candidate rule", "# Entrypoint"} {
		if strings.Contains(md, omit) {
			t.Errorf("rendered omitted document %q", omit)
		}
	}
	if _, repeated := run(t, root, 0, args...); repeated != md {
		t.Fatal("repeated Markdown output differed")
	}
	r, _ := run(t, root, 0, append(slices.Clone(args), "--json")...)
	if got := r.Result["limits"].(map[string]any)["max_markdown_bytes"]; got != float64(limit) {
		t.Errorf("JSON Markdown limit = %v, want %d", got, limit)
	}
	wantOmitted := map[string]bool{"README.md": true, oversized: true, candidate: true}
	for _, raw := range r.Result["omitted_references"].([]any) {
		item := raw.(map[string]any)
		if item["reason"] == markdownBudgetReason {
			delete(wantOmitted, item["path"].(string))
		}
	}
	if len(wantOmitted) != 0 {
		t.Errorf("missing JSON budget omissions: %v", wantOmitted)
	}

	minBudget := slices.Clone(args)
	minBudget[len(minBudget)-1] = "1024"
	_, header := run(t, root, 0, minBudget...)
	if len(header) <= 1024 || strings.Contains(header, "## Eligible project knowledge") ||
		!strings.Contains(header, "- Readiness notices:") || !strings.Contains(header, "- Navigation:") {
		t.Errorf("expected the full header when it alone exceeds the minimum budget:\n%s", header)
	}
}

func setupQuickContextRepo(t *testing.T) string {
	t.Helper()
	root := setupV2ContextRepo(t)
	editJSON(t, filepath.Join(root, defaultKnowledgeDir), configFile, func(cfg map[string]any) {
		cfg["repositories"] = []map[string]any{{"id": "main", "role": "service", "location": "self"}}
		cfg["impact_rules"] = []map[string]any{
			{
				"id": "source", "repository": "main", "glob": "src/**", "capabilities": []string{"subscription"},
				"contracts": []string{}, "reason": "Source code implements subscriptions",
			},
			{
				"id": "schema", "repository": "main", "glob": "db/**", "capabilities": []string{},
				"contracts": []string{"renewals"}, "reason": "Migrations change the renewals table",
			},
		}
	})
	testgit.Write(t, root, ".ket/references/subscription/rules.md", "# Subscription rule\n")
	testgit.Write(t, root, ".ket/references/subscription/rules.meta.json", `{
  "schema_version": 2, "document": "rules.md", "capability": "subscription", "owners": ["alice"],
  "status": "recorded", "provenance": "written", "sources": [{"type": "doc", "ref": "SPEC-1"}]
}`)
	return root
}
