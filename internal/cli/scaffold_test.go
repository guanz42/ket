package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"ket/internal/testgit"
	"ket/schemas/v2"
)

func setupScaffoldProject(t *testing.T, multiRepo bool) string {
	t.Helper()
	root := testgit.Init(t, "sha1")

	run(t, root, 0, "setup", "--yes")

	repos := []map[string]any{
		{"id": "main", "role": "service", "location": "self"},
	}
	if multiRepo {
		repos = append(repos, map[string]any{"id": "billing", "role": "service", "location": "external"})
	}
	cfg := map[string]any{
		"schema_version": 2,
		"project":        map[string]any{"id": "demo"},
		"knowledge": map[string]any{
			"task_directory":       "iterations",
			"references_directory": "references",
			"decisions_directory":  "decisions",
			"questions_directory":  "questions",
			"contracts_directory":  "contracts/data",
			"archive_directory":    "archive",
			"entrypoints":          []string{"README.md"},
		},
		"capabilities": []map[string]any{
			{"id": "billing", "owners": []string{"@alice"}, "description": "Billing rules"},
			{"id": "auth", "owners": []string{"@bob"}, "description": "Auth rules"},
		},
		"repositories": repos,
		"impact_rules": []any{},
		"stages": map[string]any{
			"design": "01-design.md",
			"review": "02-review.md",
		},
		"policy": map[string]any{},
	}
	raw, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	testgit.Write(t, filepath.Join(root, defaultKnowledgeDir), "ket.json", string(raw)+"\n")
	testgit.Write(t, root, ".ket/references/billing/index.md", "# billing\n\n[rules](rules.md)\n")
	testgit.Write(t, root, ".ket/references/billing/rules.md", "# Billing Rules\n")
	testgit.Write(t, root, ".ket/references/billing/rules.meta.json", `{
  "schema_version": 2,
  "document": "rules.md",
  "capability": "billing",
  "owners": ["@alice"],
  "status": "recorded",
  "provenance": "written",
  "sources": [{"type": "doc", "ref": "docs/billing.md"}],
  "coverage_check": true,
  "dimensions": {
    "plan": ["standard"],
    "cycle": ["monthly"]
  },
  "scenarios": [
    {
      "id": "standard-monthly",
      "status": "defined",
      "when": {"plan": "standard", "cycle": "monthly"},
      "sources": [{"type": "doc", "ref": "docs/billing.md"}]
    }
  ]
}
`)
	testgit.Write(t, root, ".ket/references/auth/index.md", "# auth\n")
	testgit.Write(t, root, ".ket/contracts/data/orders.md", "# orders\n")
	testgit.Write(t, root, ".ket/contracts/data/orders.meta.json", `{
  "schema_version": 2,
  "contract_id": "orders",
  "document": "orders.md",
  "kind": "data_table",
  "status": "recorded",
  "provenance": "written",
  "tables": [{"name": "orders"}],
  "owner_repository": "main",
  "owners": ["@alice"],
  "declared_writers": [{"repository_id": "main"}],
  "declared_readers": [{"repository_id": "main"}],
  "capabilities": ["billing"],
  "change_rules": "Notify billing owners"
}
`)
	testgit.Write(t, root, ".ket/questions/Q-001.md", "# Q-001: Existing\n")
	testgit.Write(t, root, ".ket/questions/Q-001.meta.json", `{
  "schema_version": 2,
  "question_id": "Q-001",
  "document": "Q-001.md",
  "capability": "billing",
  "status": "open",
  "raised_by": "@alice",
  "raised_on": "2026-12-01",
  "owner": "@alice"
}
`)
	testgit.Write(t, root, ".ket/decisions/ADR-001.md", "# ADR-001: Existing\n")
	testgit.Write(t, root, ".ket/decisions/ADR-001.meta.json", `{
  "schema_version": 2,
  "decision_id": "ADR-001",
  "document": "ADR-001.md",
  "status": "accepted",
  "decision_kind": "technical",
  "provenance": "written",
  "capabilities": ["billing"],
  "contracts": [],
  "review_evidence": [{"system": "git-pr", "reference": "PR-1"}],
  "supersedes": []
}
`)
	commit(t, root, "initial scaffold fixture")
	return root
}

// startStageFileChurn simulates concurrent atomicfs staging files appearing and
// vanishing in dir so sequential ID scanning exercises the Readdirnames/Fstatat window.
func startStageFileChurn(t *testing.T, dir string) func() {
	t.Helper()
	stop := make(chan struct{})
	var wg sync.WaitGroup
	for worker := range 2 {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for seq := 0; ; seq++ {
				select {
				case <-stop:
					return
				default:
				}
				stage := filepath.Join(dir, fmt.Sprintf(".ket-stage-churn-%02d-%06d", id, seq))
				if err := os.WriteFile(stage, []byte("stage"), 0o600); err == nil {
					_ = os.Remove(stage)
				}
			}
		}(worker)
	}
	var once sync.Once
	finish := func() {
		once.Do(func() {
			close(stop)
			wg.Wait()
		})
	}
	t.Cleanup(finish)
	return finish
}

func TestTaskInitTemplateReuseAndShortcutFlags(t *testing.T) {
	t.Parallel()
	t.Run("single repo auto-fills repositories, validates shortcut flags, and prefers worktree templates", func(t *testing.T) {
		root := setupScaffoldProject(t, false)
		testgit.Write(t, root, ".ket/templates/task/00-index.md",
			"# Custom <task-slug>\n\n[知识变更记录](00-knowledge-changes.md)\n\nSlug: `example-task`\nCaps: `example-capability`\n")
		testgit.Write(t, root, ".ket/templates/task/00-knowledge-changes.md",
			"# Custom Changes\n\nCustom worktree template body.\n")

		r, _ := run(t, root, 0,
			"task", "init", "001-billing-renewal",
			"--title", "Billing renewal",
			"--source-type", "product",
			"--source", "https://example.invalid/issues/9",
			"--owner", "@alice",
			"--stages", "design,review",
			"--capability", "billing,auth",
			"--capability", "billing",
			"--contract", "orders",
			"--question", "Q-001",
			"--json",
		)
		iter := r.Result["iteration"].(map[string]any)
		repos := iter["repositories"].([]any)
		if len(repos) != 1 || repos[0].(map[string]any)["id"] != "main" {
			t.Fatalf("repositories = %#v, want [{id: main}]", repos)
		}
		if got := stringSliceField(t, iter, "related_capabilities"); !slices.Equal(got, []string{"billing", "auth"}) {
			t.Fatalf("related_capabilities = %v, want [billing auth]", got)
		}
		if got := stringSliceField(t, iter, "related_contracts"); !slices.Equal(got, []string{"orders"}) {
			t.Fatalf("related_contracts = %v, want [orders]", got)
		}
		if got := stringSliceField(t, iter, "related_questions"); !slices.Equal(got, []string{"Q-001"}) {
			t.Fatalf("related_questions = %v, want [Q-001]", got)
		}

		indexRaw, err := os.ReadFile(filepath.Join(root, ".ket/iterations/001-billing-renewal/00-index.md"))
		if err != nil {
			t.Fatal(err)
		}
		indexText := string(indexRaw)
		for _, want := range []string{"# Custom 001-billing-renewal", "Slug: `001-billing-renewal`", "Caps: `billing`、`auth`"} {
			if !strings.Contains(indexText, want) {
				t.Fatalf("00-index.md missing %q:\n%s", want, indexText)
			}
		}
		changesRaw, err := os.ReadFile(filepath.Join(root, ".ket/iterations/001-billing-renewal/00-knowledge-changes.md"))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(changesRaw), "Custom worktree template body.") {
			t.Fatalf("expected custom worktree 00-knowledge-changes.md, got:\n%s", changesRaw)
		}

		val, _ := run(t, root, 0, "validate", "--task", "001-billing-renewal", "--json")
		if val.Status != "completed" {
			t.Fatalf("validate status = %q, diagnostics = %+v", val.Status, val.Diagnostics)
		}
	})

	t.Run("falls back to embedded templates when worktree templates are absent", func(t *testing.T) {
		root := setupScaffoldProject(t, false)
		if err := os.RemoveAll(filepath.Join(root, ".ket/templates/task")); err != nil {
			t.Fatal(err)
		}
		run(t, root, 0, "task", "init", "002-fallback-task", "--capability", "billing", "--question", "Q-001", "--source", "ISSUE-42", "--json")
		indexRaw, err := os.ReadFile(filepath.Join(root, ".ket/iterations/002-fallback-task/00-index.md"))
		if err != nil {
			t.Fatal(err)
		}
		indexText := string(indexRaw)
		if strings.Contains(indexText, "<task-slug>") || strings.Contains(indexText, "example-task") || strings.Contains(indexText, "example-capability") {
			t.Fatalf("embedded template placeholders left unreplaced:\n%s", indexText)
		}
		for _, want := range []string{"# 002-fallback-task", "ket task status 002-fallback-task", "## 背景与范围补充", "## 实现取舍与上下文笔记"} {
			if !strings.Contains(indexText, want) {
				t.Fatalf("00-index.md missing %q:\n%s", want, indexText)
			}
		}
		val, _ := run(t, root, 0, "validate", "--task", "002-fallback-task", "--json")
		if val.Status != "completed" {
			t.Fatalf("validate failed on embedded fallback: %+v", val.Diagnostics)
		}
	})

	t.Run("multi-repo keeps repositories empty unless --repo passed and validates inputs", func(t *testing.T) {
		root := setupScaffoldProject(t, true)
		r, _ := run(t, root, 0, "task", "init", "003-multi-empty", "--json")
		repos := r.Result["iteration"].(map[string]any)["repositories"].([]any)
		if len(repos) != 0 {
			t.Fatalf("expected empty repositories in multi-repo project without --repo, got %#v", repos)
		}

		r2, _ := run(t, root, 0, "task", "init", "004-multi-explicit", "--repo", "billing,main", "--json")
		repos2 := r2.Result["iteration"].(map[string]any)["repositories"].([]any)
		if len(repos2) != 2 || repos2[0].(map[string]any)["id"] != "billing" || repos2[1].(map[string]any)["id"] != "main" {
			t.Fatalf("repositories = %#v, want [billing main]", repos2)
		}

		// Invalid flag syntax -> exit 2
		run(t, root, 2, "task", "init", "005-bad-q", "--question", "NOT-A-Q", "--json")
		run(t, root, 2, "task", "init", "006-bad-cap", "--capability", "bad cap", "--json")
		// Unknown declared / missing objects -> exit 1
		rRepo, _ := run(t, root, 1, "task", "init", "007-unknown-repo", "--repo", "ghost", "--json")
		if !hasDiagnostic(rRepo, "KET_REPOSITORY_UNKNOWN") {
			t.Fatalf("expected KET_REPOSITORY_UNKNOWN, got %+v", rRepo.Diagnostics)
		}
		rCap, _ := run(t, root, 1, "task", "init", "008-unknown-cap", "--capability", "ghost", "--json")
		if !hasDiagnostic(rCap, "KET_TASK_METADATA_INVALID") {
			t.Fatalf("expected KET_TASK_METADATA_INVALID, got %+v", rCap.Diagnostics)
		}
		rContract, _ := run(t, root, 1, "task", "init", "009-missing-contract", "--contract", "ghost", "--json")
		if !hasDiagnostic(rContract, "KET_TASK_METADATA_INVALID") {
			t.Fatalf("expected KET_TASK_METADATA_INVALID, got %+v", rContract.Diagnostics)
		}
		rQ, _ := run(t, root, 1, "task", "init", "010-missing-q", "--question", "Q-999", "--json")
		if !hasDiagnostic(rQ, "KET_QUESTION_NOT_FOUND") {
			t.Fatalf("expected KET_QUESTION_NOT_FOUND, got %+v", rQ.Diagnostics)
		}
	})
}

func TestQuestionInitScaffoldingAndConcurrency(t *testing.T) {
	t.Parallel()
	t.Run("allocates next ID across HEAD and worktree, skips orphan md, and keeps iteration.json unmodified", func(t *testing.T) {
		root := setupScaffoldProject(t, false)
		run(t, root, 0, "task", "init", "011-q-task", "--capability", "billing", "--json")
		iterPath := filepath.Join(root, ".ket/iterations/011-q-task/iteration.json")
		iterBefore, err := os.ReadFile(iterPath)
		if err != nil {
			t.Fatal(err)
		}

		// Orphan Q-002.md in worktree (no meta): allocation scans both .md and .meta.json so next is Q-003.
		testgit.Write(t, root, ".ket/questions/Q-002.md", "# orphan\n")

		r, _ := run(t, root, 0,
			"question", "init",
			"--capability", "billing",
			"--title", "Short month accrual rule",
			"--asked-to", "@pm",
			"--due", "2026-12-20",
			"--task", "011-q-task",
			"--interim-assumption", "Use calendar end of month",
			"--json",
		)
		resultField(t, r, "question_id", "Q-003")
		qObj := r.Result["question"].(map[string]any)
		if qObj["owner"] != "@alice" || qObj["raised_by"] != "@alice" || qObj["source_task"] != "011-q-task" {
			t.Fatalf("unexpected question metadata: %#v", qObj)
		}
		if repos := stringSliceField(t, qObj, "impact_repositories"); !slices.Equal(repos, []string{"main"}) {
			t.Fatalf("impact_repositories = %v, want [main]", repos)
		}
		mdRaw, err := os.ReadFile(filepath.Join(root, ".ket/questions/Q-003.md"))
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{"# Q-003: Short month accrual rule", "`billing`", "`011-q-task`"} {
			if !strings.Contains(string(mdRaw), want) {
				t.Fatalf("Q-003.md missing %q:\n%s", want, mdRaw)
			}
		}
		// Ensure create-only boundary: iteration.json and orphan Q-002.md are untouched.
		iterAfter, err := os.ReadFile(iterPath)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(iterBefore, iterAfter) {
			t.Fatal("question init mutated existing iteration.json")
		}
		orphanRaw, err := os.ReadFile(filepath.Join(root, ".ket/questions/Q-002.md"))
		if err != nil || string(orphanRaw) != "# orphan\n" {
			t.Fatalf("orphan Q-002.md changed: %q %v", orphanRaw, err)
		}
		// Remove orphan so validate checks our generated Q-003 cleanly.
		if err := os.Remove(filepath.Join(root, ".ket/questions/Q-002.md")); err != nil {
			t.Fatal(err)
		}
		val, _ := run(t, root, 0, "validate", "--as-of", "2026-12-03", "--json")
		if val.Status != "completed" {
			t.Fatalf("validate failed after question init: %+v", val.Diagnostics)
		}
	})

	t.Run("validates options and rejects bad dates or unknown capability/task", func(t *testing.T) {
		root := setupScaffoldProject(t, false)
		run(t, root, 2, "question", "init", "--json") // multi-capability requires --capability
		run(t, root, 2, "question", "init", "--capability", "billing", "--due", "2026-02-30", "--json")
		run(t, root, 1, "question", "init", "--capability", "ghost", "--json")
		run(t, root, 1, "question", "init", "--capability", "billing", "--task", "014-missing-task", "--json")
	})

	t.Run("concurrent invocations allocate distinct question IDs", func(t *testing.T) {
		root := setupScaffoldProject(t, false)
		stopChurn := startStageFileChurn(t, filepath.Join(root, ".ket/questions"))

		const n = 6
		start := make(chan struct{})
		var wg sync.WaitGroup
		ids := make([]string, n)
		errs := make([]int, n)
		stdouts := make([]string, n)
		stderrs := make([]string, n)
		for i := range n {
			wg.Add(1)
			go func(idx int) {
				defer wg.Done()
				<-start
				var out, errBuf bytes.Buffer
				code := Run(context.Background(), []string{
					"--root", root, "question", "init",
					"--capability", "billing", "--title", "Concurrent", "--json",
				}, strings.NewReader(""), &out, &errBuf)
				errs[idx] = code
				stdouts[idx] = out.String()
				stderrs[idx] = errBuf.String()
				if code == 0 {
					var resp v2.Response
					if err := json.Unmarshal(out.Bytes(), &resp); err == nil {
						ids[idx], _ = resp.Result["question_id"].(string)
					}
				}
			}(i)
		}
		close(start)
		wg.Wait()
		stopChurn()

		for i, code := range errs {
			if code != 0 {
				t.Fatalf("worker %d exited with %d\nstdout=%s\nstderr=%s", i, code, stdouts[i], stderrs[i])
			}
		}
		slices.Sort(ids)
		want := []string{"Q-002", "Q-003", "Q-004", "Q-005", "Q-006", "Q-007"}
		if !slices.Equal(ids, want) {
			t.Fatalf("concurrent IDs = %v, want %v", ids, want)
		}
		val, _ := run(t, root, 0, "validate", "--json")
		if val.Status != "completed" {
			t.Fatalf("validate failed after concurrent question init: %+v", val.Diagnostics)
		}
	})

	t.Run("rejects unsafe questions directory boundaries", func(t *testing.T) {
		root := setupScaffoldProject(t, false)
		qDir := filepath.Join(root, ".ket/questions")
		if err := os.RemoveAll(qDir); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(t.TempDir(), qDir); err != nil {
			t.Fatal(err)
		}
		rLink, _ := run(t, root, 1, "question", "init", "--capability", "billing", "--title", "Unsafe symlink", "--json")
		if !hasDiagnostic(rLink, "KET_PATH_UNSAFE") {
			t.Fatalf("symlink dir: expected KET_PATH_UNSAFE, got %+v", rLink.Diagnostics)
		}

		if err := os.Remove(qDir); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(qDir, []byte("not a directory\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		rFile, _ := run(t, root, 1, "question", "init", "--capability", "billing", "--title", "Unsafe file", "--json")
		if !hasDiagnostic(rFile, "KET_PATH_UNSAFE") {
			t.Fatalf("file dir: expected KET_PATH_UNSAFE, got %+v", rFile.Diagnostics)
		}
	})
}

func TestADRInitScaffoldingAndConcurrency(t *testing.T) {
	t.Parallel()
	t.Run("allocates next ADR ID, validates references, and supports custom worktree template", func(t *testing.T) {
		root := setupScaffoldProject(t, false)
		testgit.Write(t, root, ".ket/templates/decision/ADR-001.md", "# Custom ADR-001 — <决策结论>\n")

		r, _ := run(t, root, 0,
			"adr", "init",
			"--title", "Extend CLI write boundary",
			"--kind", "technical",
			"--provenance", "written",
			"--status", "proposed",
			"--capability", "billing",
			"--contract", "orders",
			"--question", "Q-001",
			"--supersedes", "ADR-001",
			"--json",
		)
		resultField(t, r, "decision_id", "ADR-002")
		mdRaw, err := os.ReadFile(filepath.Join(root, ".ket/decisions/ADR-002.md"))
		if err != nil {
			t.Fatal(err)
		}
		if string(mdRaw) != "# Custom ADR-002 — Extend CLI write boundary\n" {
			t.Fatalf("ADR-002.md = %q", mdRaw)
		}
		val, _ := run(t, root, 0, "validate", "--json")
		if val.Status != "completed" {
			t.Fatalf("validate failed after adr init: %+v", val.Diagnostics)
		}

		// Validation errors
		run(t, root, 2, "adr", "init", "--kind", "invalid", "--json")
		run(t, root, 1, "adr", "init", "--kind", "product", "--provenance", "oral_recorded", "--json")
		run(t, root, 1, "adr", "init", "--supersedes", "ADR-999", "--json")
	})

	t.Run("concurrent invocations allocate distinct ADR IDs", func(t *testing.T) {
		root := setupScaffoldProject(t, false)
		stopChurn := startStageFileChurn(t, filepath.Join(root, ".ket/decisions"))

		const n = 6
		start := make(chan struct{})
		var wg sync.WaitGroup
		ids := make([]string, n)
		errs := make([]int, n)
		stdouts := make([]string, n)
		stderrs := make([]string, n)
		for i := range n {
			wg.Add(1)
			go func(idx int) {
				defer wg.Done()
				<-start
				var out, errBuf bytes.Buffer
				code := Run(context.Background(), []string{
					"--root", root, "adr", "init",
					"--title", "Concurrent ADR", "--capability", "billing", "--json",
				}, strings.NewReader(""), &out, &errBuf)
				errs[idx] = code
				stdouts[idx] = out.String()
				stderrs[idx] = errBuf.String()
				if code == 0 {
					var resp v2.Response
					if err := json.Unmarshal(out.Bytes(), &resp); err == nil {
						ids[idx], _ = resp.Result["decision_id"].(string)
					}
				}
			}(i)
		}
		close(start)
		wg.Wait()
		stopChurn()

		for i, code := range errs {
			if code != 0 {
				t.Fatalf("worker %d exited with %d\nstdout=%s\nstderr=%s", i, code, stdouts[i], stderrs[i])
			}
		}
		slices.Sort(ids)
		want := []string{"ADR-002", "ADR-003", "ADR-004", "ADR-005", "ADR-006", "ADR-007"}
		if !slices.Equal(ids, want) {
			t.Fatalf("concurrent ADR IDs = %v, want %v", ids, want)
		}
		val, _ := run(t, root, 0, "validate", "--json")
		if val.Status != "completed" {
			t.Fatalf("validate failed after concurrent adr init: %+v", val.Diagnostics)
		}
	})

	t.Run("rejects unsafe decisions directory boundaries", func(t *testing.T) {
		root := setupScaffoldProject(t, false)
		dDir := filepath.Join(root, ".ket/decisions")
		if err := os.RemoveAll(dDir); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(t.TempDir(), dDir); err != nil {
			t.Fatal(err)
		}
		rLink, _ := run(t, root, 1, "adr", "init", "--title", "Unsafe symlink", "--capability", "billing", "--json")
		if !hasDiagnostic(rLink, "KET_PATH_UNSAFE") {
			t.Fatalf("symlink dir: expected KET_PATH_UNSAFE, got %+v", rLink.Diagnostics)
		}

		if err := os.Remove(dDir); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(dDir, []byte("not a directory\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		rFile, _ := run(t, root, 1, "adr", "init", "--title", "Unsafe file", "--capability", "billing", "--json")
		if !hasDiagnostic(rFile, "KET_PATH_UNSAFE") {
			t.Fatalf("file dir: expected KET_PATH_UNSAFE, got %+v", rFile.Diagnostics)
		}
	})

	t.Run("works before .ket is committed to HEAD (nil headTree)", func(t *testing.T) {
		root := testgit.Init(t, "sha1")
		testgit.Write(t, root, "README.md", "# Repo\n")
		commit(t, root, "initial code commit without .ket")
		run(t, root, 0, "setup", "--yes", "--project-id", "uncommitted-dotket")
		editJSON(t, filepath.Join(root, defaultKnowledgeDir), configFile, func(c map[string]any) {
			c["capabilities"] = []map[string]any{{"id": "billing", "owners": []string{"@alice"}}}
		})

		qResp, _ := run(t, root, 0, "question", "init", "--capability", "billing", "--title", "Uncommitted Q", "--json")
		resultField(t, qResp, "question_id", "Q-001")
		adrResp, _ := run(t, root, 0, "adr", "init", "--title", "Uncommitted ADR", "--capability", "billing", "--json")
		resultField(t, adrResp, "decision_id", "ADR-001")
	})
}

func TestTaskStatusReadOnlySummary(t *testing.T) {
	t.Parallel()
	root := setupScaffoldProject(t, false)
	run(t, root, 0, "task", "init", "012-status-demo",
		"--title", "Task status summary",
		"--owner", "@alice",
		"--stages", "design,review",
		"--capability", "billing",
		"--contract", "orders",
		"--question", "Q-001",
		"--json",
	)
	// Update Q-001 in worktree with a past due date so overdue is visible.
	testgit.Write(t, root, ".ket/questions/Q-001.meta.json", `{
  "schema_version": 2,
  "question_id": "Q-001",
  "document": "Q-001.md",
  "capability": "billing",
  "status": "open",
  "raised_by": "@alice",
  "raised_on": "2026-11-01",
  "owner": "@alice",
  "due": "2026-11-15"
}
`)

	r, _ := run(t, root, 0, "task", "status", "012-status-demo", "--as-of", "2026-12-03", "--json")
	resultField(t, r, "task_slug", "012-status-demo")
	resultField(t, r, "status", "in_progress")
	resultField(t, r, "source_kind", "task_worktree")
	counts := r.Result["counts"].(map[string]any)
	if counts["open_questions"].(float64) != 1 || counts["overdue_questions"].(float64) != 1 {
		t.Fatalf("unexpected counts: %#v", counts)
	}
	qs := r.Result["questions"].([]any)
	q0 := qs[0].(map[string]any)
	if q0["source_kind"] != "task_worktree" || q0["overdue"] != true {
		t.Fatalf("unexpected question summary: %#v", q0)
	}

	_, text := run(t, root, 0, "task", "status", "012-status-demo", "--as-of", "2026-12-03")
	for _, want := range []string{
		"Task 012-status-demo [in_progress] (task_worktree)",
		"Capabilities (1):",
		"billing (declared, recorded=1/1",
		"Contracts (1):",
		"orders (present)",
		"Q-001 [open, worktree, OVERDUE]",
		"Next steps:",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("task status text missing %q:\n%s", want, text)
		}
	}

	// Missing task -> exit 1
	rMiss, _ := run(t, root, 1, "task", "status", "013-nonexistent", "--json")
	if !hasDiagnostic(rMiss, "KET_TASK_NOT_FOUND") {
		t.Fatalf("expected KET_TASK_NOT_FOUND, got %+v", rMiss.Diagnostics)
	}

	// Commit task and verify pinned --knowledge-rev replay works without reading worktree edits.
	sha := commit(t, root, "commit 012-status-demo")
	testgit.Write(t, root, ".ket/questions/Q-001.meta.json", `{
  "schema_version": 2,
  "question_id": "Q-001",
  "document": "Q-001.md",
  "capability": "billing",
  "status": "answered",
  "raised_by": "@alice",
  "raised_on": "2026-11-01",
  "owner": "@alice",
  "answer": {
    "summary": "Answered in worktree only",
    "answered_by": "@pm",
    "answered_on": "2026-12-03",
    "channel": "chat",
    "recorded_by": "@alice"
  }
}
`)
	rPinned, _ := run(t, root, 0, "task", "status", "012-status-demo", "--knowledge-rev", sha, "--json")
	resultField(t, rPinned, "source_kind", "git_tree")
	if rPinned.Result["counts"].(map[string]any)["open_questions"].(float64) != 1 {
		t.Fatalf("pinned replay leaked worktree answer: %#v", rPinned.Result["counts"])
	}
	if _, hasAsOf := rPinned.Result["as_of"]; hasAsOf {
		t.Fatalf("pinned replay without --as-of should not inject wall-clock as_of: %#v", rPinned.Result)
	}
}
