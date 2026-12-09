package cli

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"ket/internal/testgit"
)

func TestSameCommitClosureAndSquashCompatibility(t *testing.T) {
	t.Parallel()
	t.Run("same-commit updated closure passes in worktree, baseline, and after history rewrite", func(t *testing.T) {
		root := setupScaffoldProject(t, false)
		run(t, root, 0, "task", "init", "001-single-commit-task", "--capability", "billing", "--question", "Q-001", "--json")

		// Answer Q-001, write back to rules.md, and close task in the exact same uncommitted change (omitting knowledge_revision).
		testgit.Write(t, root, ".ket/references/billing/rules.md", "# Billing Rules\n\nUpdated with Q-001 decision.\n")
		testgit.Write(t, root, ".ket/questions/Q-001.meta.json", `{
  "schema_version": 2,
  "question_id": "Q-001",
  "document": "Q-001.md",
  "capability": "billing",
  "status": "answered",
  "raised_by": "@alice",
  "raised_on": "2026-12-01",
  "owner": "@alice",
  "answer": {
    "summary": "Confirmed billing rule",
    "answered_by": "@pm",
    "answered_on": "2026-12-03",
    "channel": "chat",
    "recorded_by": "@alice",
    "trace_ref": "chat:demo-1"
  },
  "written_back_to": [
    {"path": "references/billing/rules.md"}
  ]
}
`)
		iterPath := filepath.Join(root, ".ket/iterations/001-single-commit-task/iteration.json")
		rawIter, err := os.ReadFile(iterPath)
		if err != nil {
			t.Fatal(err)
		}
		var rec map[string]any
		if err := json.Unmarshal(rawIter, &rec); err != nil {
			t.Fatal(err)
		}
		rec["status"] = "closed"
		rec["closure"] = map[string]any{
			"disposition": "updated",
			"summary":     "Single commit implementation, writeback, and closure",
			"knowledge_refs": []map[string]any{
				{"path": "references/billing/rules.md"},
			},
		}
		updatedIter, err := json.MarshalIndent(rec, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		testgit.Write(t, root, ".ket/iterations/001-single-commit-task/iteration.json", string(updatedIter)+"\n")

		// Passes worktree validation before committing.
		valWT, _ := run(t, root, 0, "validate", "--task", "001-single-commit-task", "--json")
		if valWT.Status != "completed" {
			t.Fatalf("worktree validate status = %q, diagnostics = %+v", valWT.Status, valWT.Diagnostics)
		}

		// Commit once and verify baseline validation passes.
		sha1 := commit(t, root, "single commit closure")
		valBase, _ := run(t, root, 0, "validate", "--scope", "baseline", "--knowledge-rev", sha1, "--task", "001-single-commit-task", "--json")
		if valBase.Status != "completed" {
			t.Fatalf("baseline validate status = %q, diagnostics = %+v", valBase.Status, valBase.Diagnostics)
		}

		// Simulate squash/rebase by amending the commit SHA; baseline validation still succeeds without KET_GIT_REV_UNAVAILABLE.
		testgit.Run(t, root, "commit", "--amend", "-m", "squashed single commit closure")
		shaSquashed := testgit.Run(t, root, "rev-parse", "HEAD")
		if shaSquashed == sha1 {
			t.Fatal("expected amended commit SHA to differ")
		}
		valSquashed, _ := run(t, root, 0, "validate", "--scope", "baseline", "--knowledge-rev", shaSquashed, "--task", "001-single-commit-task", "--json")
		if valSquashed.Status != "completed" {
			t.Fatalf("post-squash baseline validate status = %q, diagnostics = %+v", valSquashed.Status, valSquashed.Diagnostics)
		}
	})

	t.Run("same-commit closure still rejects missing, out-of-scope, or uncovered writeback targets", func(t *testing.T) {
		root := setupScaffoldProject(t, false)
		run(t, root, 0, "task", "init", "002-bad-closure", "--capability", "billing", "--json")
		iterPath := filepath.Join(root, ".ket/iterations/002-bad-closure/iteration.json")
		setClosurePath := func(targetPath string) {
			raw, err := os.ReadFile(iterPath)
			if err != nil {
				t.Fatal(err)
			}
			var rec map[string]any
			if err := json.Unmarshal(raw, &rec); err != nil {
				t.Fatal(err)
			}
			rec["status"] = "closed"
			rec["closure"] = map[string]any{
				"disposition":    "updated",
				"summary":        "Invalid closure ref",
				"knowledge_refs": []map[string]any{{"path": targetPath}},
			}
			out, _ := json.MarshalIndent(rec, "", "  ")
			testgit.Write(t, root, ".ket/iterations/002-bad-closure/iteration.json", string(out)+"\n")
		}

		setClosurePath("references/billing/nonexistent.md")
		r1, _ := run(t, root, 1, "validate", "--task", "002-bad-closure", "--json")
		if !hasDiagnostic(r1, "KET_TASK_CLOSURE_INVALID") {
			t.Fatalf("missing target: expected KET_TASK_CLOSURE_INVALID, got %+v", r1.Diagnostics)
		}

		setClosurePath("iterations/002-bad-closure/00-index.md")
		r2, _ := run(t, root, 1, "validate", "--task", "002-bad-closure", "--json")
		if !hasDiagnostic(r2, "KET_TASK_CLOSURE_INVALID") {
			t.Fatalf("task doc target: expected KET_TASK_CLOSURE_INVALID, got %+v", r2.Diagnostics)
		}
	})
}

func TestSelfRepoVerifiedAgainstOmittedRevisionAndStale(t *testing.T) {
	t.Parallel()
	t.Run("self repo omitted verified_against revision resolves last commit, tracks staleness, and survives squash", func(t *testing.T) {
		root := setupScaffoldProject(t, false)
		// Enable staleness and map src/billing/** -> billing capability & orders contract.
		cfgPath := filepath.Join(root, defaultKnowledgeDir, "ket.json")
		rawCfg, err := os.ReadFile(cfgPath)
		if err != nil {
			t.Fatal(err)
		}
		var cfg map[string]any
		if err := json.Unmarshal(rawCfg, &cfg); err != nil {
			t.Fatal(err)
		}
		cfg["staleness"] = map[string]any{"enabled": true}
		cfg["impact_rules"] = []map[string]any{
			{
				"id":           "billing-code",
				"repository":   "main",
				"glob":         "src/billing/**",
				"capabilities": []string{"billing"},
				"contracts":    []string{"orders"},
				"reason":       "Billing implementation",
			},
		}
		cfgOut, _ := json.MarshalIndent(cfg, "", "  ")
		testgit.Write(t, filepath.Join(root, defaultKnowledgeDir), "ket.json", string(cfgOut)+"\n")

		// Same commit: update billing code AND record verified_against without revision.
		testgit.Write(t, root, "src/billing/calc.go", "package billing\nfunc Calc() int { return 1 }\n")
		testgit.Write(t, root, ".ket/references/billing/rules.meta.json", `{
  "schema_version": 2,
  "document": "rules.md",
  "capability": "billing",
  "owners": ["@alice"],
  "status": "recorded",
  "provenance": "written",
  "sources": [{"type": "doc", "ref": "docs/billing.md"}],
  "verified_against": [
    {"repository_id": "main", "verified_on": "2026-12-03"}
  ],
  "coverage_check": true,
  "dimensions": {"plan": ["standard"], "cycle": ["monthly"]},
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
  "change_rules": "Notify billing owners",
  "verified_against": [
    {"repository_id": "main", "verified_on": "2026-12-03"}
  ]
}
`)
		val, _ := run(t, root, 0, "validate", "--json")
		if val.Status != "completed" {
			t.Fatalf("validate with omitted self revision failed: %+v", val.Diagnostics)
		}
		s1 := commit(t, root, "same commit code + knowledge")

		// Immediately after S1: NO_MAPPED_CHANGE with verified_revision == s1.
		st1, _ := run(t, root, 0, "stale", "--json")
		if st1.Status != "completed" {
			t.Fatalf("stale at S1 status = %q, diagnostics = %+v", st1.Status, st1.Diagnostics)
		}
		objs1 := st1.Result["objects"].([]any)
		if len(objs1) != 2 {
			t.Fatalf("expected 2 stale objects (rule + contract), got %d", len(objs1))
		}
		for _, rawObj := range objs1 {
			comp := rawObj.(map[string]any)["comparisons"].([]any)[0].(map[string]any)
			if comp["verdict"] != "NO_MAPPED_CHANGE" || comp["verified_revision"] != s1 {
				t.Fatalf("S1 comparison = %#v, want NO_MAPPED_CHANGE at %s", comp, s1)
			}
		}

		// Unrelated commit S2 does not trigger staleness and keeps verified_revision anchored at S1.
		testgit.Write(t, root, "README.md", "# Demo\n")
		commit(t, root, "unrelated doc change")
		st2, _ := run(t, root, 0, "stale", "--json")
		if st2.Status != "completed" {
			t.Fatalf("stale at S2 status = %q, diagnostics = %+v", st2.Status, st2.Diagnostics)
		}
		for _, rawObj := range st2.Result["objects"].([]any) {
			comp := rawObj.(map[string]any)["comparisons"].([]any)[0].(map[string]any)
			if comp["verdict"] != "NO_MAPPED_CHANGE" || comp["verified_revision"] != s1 {
				t.Fatalf("S2 comparison = %#v, want NO_MAPPED_CHANGE anchored at %s", comp, s1)
			}
		}

		// Mapped code change S3 triggers STALE_CANDIDATE for both rule and contract.
		testgit.Write(t, root, "src/billing/calc.go", "package billing\nfunc Calc() int { return 2 }\n")
		commit(t, root, "change billing code")
		st3, _ := run(t, root, 0, "stale", "--json")
		if !hasDiagnostic(st3, "KET_STALE_CANDIDATE") {
			t.Fatalf("expected KET_STALE_CANDIDATE after S3, got %+v", st3.Diagnostics)
		}
		for _, rawObj := range st3.Result["objects"].([]any) {
			comp := rawObj.(map[string]any)["comparisons"].([]any)[0].(map[string]any)
			if comp["verdict"] != "STALE_CANDIDATE" || comp["verified_revision"] != s1 {
				t.Fatalf("S3 comparison = %#v, want STALE_CANDIDATE from %s", comp, s1)
			}
		}

		// Shallow clone at depth 1 where metadata was modified in an earlier truncated commit -> UNKNOWN (shallow_history).
		shallowDir := filepath.Join(t.TempDir(), "shallow")
		cmd := exec.Command("git", "clone", "--depth=1", "file://"+root, shallowDir)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git shallow clone failed: %v\n%s", err, out)
		}
		stShallow, _ := run(t, shallowDir, 0, "stale", "--json")
		if !hasDiagnostic(stShallow, "KET_STALE_UNKNOWN") {
			t.Fatalf("expected KET_STALE_UNKNOWN on shallow clone, got %+v", stShallow.Diagnostics)
		}
		for _, rawObj := range stShallow.Result["objects"].([]any) {
			comp := rawObj.(map[string]any)["comparisons"].([]any)[0].(map[string]any)
			if comp["verdict"] != "UNKNOWN" || comp["reason"] != "shallow_history" {
				t.Fatalf("shallow comparison = %#v, want UNKNOWN (shallow_history)", comp)
			}
		}
	})

	t.Run("external repo still requires explicit verified_against revision in validate", func(t *testing.T) {
		root := setupScaffoldProject(t, true)
		testgit.Write(t, root, ".ket/references/billing/rules.meta.json", `{
  "schema_version": 2,
  "document": "rules.md",
  "capability": "billing",
  "owners": ["@alice"],
  "status": "recorded",
  "provenance": "written",
  "sources": [{"type": "doc", "ref": "docs/billing.md"}],
  "verified_against": [
    {"repository_id": "billing", "verified_on": "2026-12-03"}
  ],
  "coverage_check": true,
  "dimensions": {"plan": ["standard"], "cycle": ["monthly"]},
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
		testgit.Write(t, root, ".ket/contracts/data/orders.meta.json", `{
  "schema_version": 2,
  "contract_id": "orders",
  "document": "orders.md",
  "kind": "data_table",
  "status": "recorded",
  "provenance": "written",
  "tables": [{"name": "orders"}],
  "owner_repository": "billing",
  "owners": ["@alice"],
  "declared_writers": [{"repository_id": "billing"}],
  "declared_readers": [{"repository_id": "billing"}],
  "capabilities": ["billing"],
  "change_rules": "Notify billing owners",
  "verified_against": [
    {"repository_id": "billing", "verified_on": "2026-12-03"}
  ]
}
`)
		r, _ := run(t, root, 1, "validate", "--json")
		if !hasDiagnostic(r, "KET_RULE_INVALID") {
			t.Fatalf("expected KET_RULE_INVALID for external repo without revision, got %+v", r.Diagnostics)
		}
		if !hasDiagnostic(r, "KET_CONTRACT_INVALID") {
			t.Fatalf("expected KET_CONTRACT_INVALID for external repo without revision, got %+v", r.Diagnostics)
		}
	})
}
