package cli

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"testing"

	"ket/internal/testgit"
)

func setupV2ContextRepo(t *testing.T) string {
	t.Helper()
	root := testgit.Init(t, "sha1")
	testgit.Run(t, root, "symbolic-ref", "HEAD", "refs/heads/main")
	run(t, root, 0, "setup", "--yes", "--project-id", "v2-ctx")
	editJSON(t, root, configFile, func(c map[string]any) {
		c["capabilities"] = []map[string]any{
			{"id": "subscription", "owners": []string{"@alice", "@pm-lead"}, "description": "Subscription lifecycle"},
			{"id": "billing", "owners": []string{"@carol"}, "description": "Billing calculations"},
		}
		c["repositories"] = []map[string]any{
			{"id": "main", "role": "service", "location": "self"},
			{"id": "billing-svc", "role": "service", "location": "external"},
			{"id": "reporting-svc", "role": "analytics", "location": "external"},
		}
		c["impact_rules"] = []map[string]any{
			{
				"id":           "sub-billing-rule",
				"repository":   "billing-svc",
				"glob":         "src/subscription/**",
				"capabilities": []string{"subscription"},
				"contracts":    []string{},
				"reason":       "Billing service consumes subscription renewal rules",
			},
		}
	})
	return root
}

func TestV2ContextImmediateNewTaskAndWorktreeIsolation(t *testing.T) {
	root := setupV2ContextRepo(t)

	testgit.Write(t, root, "knowledge/references/subscription/rules.md", "# Subscription Rules\n\nCOMMITTED WRITTEN RULE BODY.\n")
	testgit.Write(t, root, "knowledge/references/subscription/rules.meta.json", `{
  "schema_version": 2,
  "document": "rules.md",
  "capability": "subscription",
  "owners": ["@alice"],
  "status": "recorded",
  "provenance": "written",
  "sources": [{"type": "doc", "ref": "PRD-101"}]
}`)
	baseSHA := commit(t, root, "baseline before task creation")

	// Create two new tasks in worktree without committing.
	run(t, root, 0, "task", "init", "new-task", "--owner", "@dev-one", "--json")
	run(t, root, 0, "task", "init", "other-task", "--owner", "@dev-two", "--json")

	editJSON(t, root, "knowledge/iterations/new-task/iteration.json", func(rec map[string]any) {
		rec["related_capabilities"] = []string{"subscription"}
	})
	const draftBody = "# new-task\n\nNEW TASK DRAFT MARKER\n"
	testgit.Write(t, root, "knowledge/iterations/new-task/00-index.md", draftBody)
	testgit.Write(t, root, "knowledge/iterations/other-task/00-index.md", "# other-task\n\nOTHER TASK DRAFT MUST NOT LEAK\n")
	// Uncommitted edit to long-term knowledge must never leak into context.
	testgit.Write(t, root, "knowledge/references/subscription/rules.md", "# Subscription Rules\n\nUNCOMMITTED RULE EDIT MUST NOT LEAK.\n")

	wantDraftHash := sha256.Sum256([]byte(draftBody))
	wantDraftHex := hex.EncodeToString(wantDraftHash[:])

	// 1. Default context immediately reads new task worktree draft + pins knowledge HEAD.
	r, raw := run(t, root, 0, "context", "--task", "new-task", "--json")
	resultField(t, r, "resolved_revision", baseSHA)
	resultField(t, r, "snapshot_consistency", "best_effort")
	foundDraft := false
	for _, it := range r.Result["items"].([]any) {
		item := it.(map[string]any)
		p := item["path"].(string)
		if strings.Contains(p, "other-task") {
			t.Fatalf("other task leaked into items: %s", raw)
		}
		if p == "knowledge/iterations/new-task/00-index.md" && item["source_kind"] == "task_worktree" {
			foundDraft = true
			if item["content_sha256"] != wantDraftHex {
				t.Fatalf("draft sha256 = %v, want %s", item["content_sha256"], wantDraftHex)
			}
			if item["revision"] != nil {
				t.Fatalf("worktree draft should have nil revision, got %v", item["revision"])
			}
		}
	}
	if !foundDraft {
		t.Fatalf("missing new-task worktree draft item: %s", raw)
	}

	_, md := run(t, root, 0, "context", "--task", "new-task", "--format", "markdown")
	if !strings.Contains(md, "NEW TASK DRAFT MARKER") || !strings.Contains(md, "COMMITTED WRITTEN RULE BODY.") {
		t.Fatalf("expected worktree draft and committed rule body:\n%s", md)
	}
	if !strings.Contains(md, wantDraftHex) {
		t.Fatalf("markdown missing worktree draft SHA256 fingerprint %s:\n%s", wantDraftHex, md)
	}
	for _, forbidden := range []string{"OTHER TASK DRAFT MUST NOT LEAK", "UNCOMMITTED RULE EDIT MUST NOT LEAK"} {
		if strings.Contains(md, forbidden) {
			t.Fatalf("context leaked %q:\n%s", forbidden, md)
		}
	}

	// 2. Explicit --knowledge-rev pinned before task creation WITHOUT --include-worktree must not include worktree draft.
	r, raw = run(t, root, 2, "context", "--task", "new-task", "--knowledge-rev", baseSHA, "--json")
	expectDiagnostic(t, r, "KET_TASK_NOT_FOUND")
	if strings.Contains(raw, "task_worktree") || strings.Contains(raw, "new-task/00-index.md") {
		t.Fatalf("fixed --knowledge-rev leaked worktree draft: %s", raw)
	}

	// 3. Explicit --knowledge-rev pinned before task creation WITH --include-worktree overlays current task draft only.
	r, _ = run(t, root, 0, "context", "--task", "new-task", "--knowledge-rev", baseSHA, "--include-worktree", "--json")
	resultField(t, r, "resolved_revision", baseSHA)
	resultField(t, r, "snapshot_consistency", "best_effort")
	_, md = run(t, root, 0, "context", "--task", "new-task", "--knowledge-rev", baseSHA, "--include-worktree", "--format", "markdown")
	if !strings.Contains(md, "NEW TASK DRAFT MARKER") || !strings.Contains(md, "COMMITTED WRITTEN RULE BODY.") {
		t.Fatalf("expected overlaid draft and pinned rule body:\n%s", md)
	}
	for _, forbidden := range []string{"OTHER TASK DRAFT MUST NOT LEAK", "UNCOMMITTED RULE EDIT MUST NOT LEAK"} {
		if strings.Contains(md, forbidden) {
			t.Fatalf("--include-worktree leaked %q:\n%s", forbidden, md)
		}
	}

	// 4. Commit new-task (restoring rule), then edit new-task in worktree to verify fixed vs overlaid snapshot.
	testgit.Write(t, root, "knowledge/references/subscription/rules.md", "# Subscription Rules\n\nCOMMITTED WRITTEN RULE BODY.\n")
	taskSHA := commit(t, root, "commit new-task")
	testgit.Write(t, root, "knowledge/iterations/new-task/00-index.md", "# new-task\n\nUPDATED WORKTREE DRAFT\n")

	_, mdFixed := run(t, root, 0, "context", "--task", "new-task", "--knowledge-rev", taskSHA, "--format", "markdown")
	if !strings.Contains(mdFixed, "NEW TASK DRAFT MARKER") || strings.Contains(mdFixed, "UPDATED WORKTREE DRAFT") {
		t.Fatalf("fixed --knowledge-rev should read committed task only:\n%s", mdFixed)
	}
	rOverlay, _ := run(t, root, 0, "context", "--task", "new-task", "--knowledge-rev", taskSHA, "--include-worktree", "--json")
	resultField(t, rOverlay, "snapshot_consistency", "best_effort")
	sawOverride := false
	for _, it := range rOverlay.Result["items"].([]any) {
		item := it.(map[string]any)
		if item["path"] == "knowledge/iterations/new-task/00-index.md" && item["source_kind"] == "task_worktree" {
			if item["overrides_snapshot"] != true {
				t.Fatalf("expected overrides_snapshot=true when overlaying committed task file, got %v", item["overrides_snapshot"])
			}
			sawOverride = true
		}
	}
	if !sawOverride {
		t.Fatal("missing overlaid task_worktree item")
	}
}

func TestV2ContextKnowledgeEligibilityAndProvenance(t *testing.T) {
	root := setupV2ContextRepo(t)

	// Answered oral question used as recording source for oral_recorded rule and ADR.
	testgit.Write(t, root, "knowledge/questions/Q-010.md", "# Q-010: Short-month renewal\n\nOral confirmation details.\n")
	testgit.Write(t, root, "knowledge/questions/Q-010.meta.json", `{
  "schema_version": 2,
  "question_id": "Q-010",
  "document": "Q-010.md",
  "capability": "subscription",
  "status": "answered",
  "raised_by": "@dev-bob",
  "raised_on": "2026-03-01",
  "owner": "@alice",
  "answer": {
    "summary": "Clamp to last day of target month",
    "answered_by": "@pm-dana",
    "answered_on": "2026-03-05",
    "channel": "oral",
    "recorded_by": "@alice",
    "trace_ref": "weekly-sync-2026-03-05"
  },
  "written_back_to": [
    {"path": "knowledge/references/subscription/rules-oral.md"}
  ]
}`)

	// 1. Written recorded rule -> authoritative.
	testgit.Write(t, root, "knowledge/references/subscription/rules.md", "# Written Rule\n\nWRITTEN RECORDED BODY\n")
	testgit.Write(t, root, "knowledge/references/subscription/rules.meta.json", `{
  "schema_version": 2,
  "document": "rules.md",
  "capability": "subscription",
  "owners": ["@alice"],
  "status": "recorded",
  "provenance": "written",
  "sources": [{"type": "doc", "ref": "SPEC-1"}]
}`)

	// 2. Oral recorded rule -> authoritative with recording source.
	testgit.Write(t, root, "knowledge/references/subscription/rules-oral.md", "# Oral Rule\n\nORAL RECORDED BODY\n")
	testgit.Write(t, root, "knowledge/references/subscription/rules-oral.meta.json", `{
  "schema_version": 2,
  "document": "rules-oral.md",
  "capability": "subscription",
  "owners": ["@alice"],
  "status": "recorded",
  "provenance": "oral_recorded",
  "sources": [{"type": "question", "ref": "Q-010", "note": "confirmed in weekly sync"}]
}`)

	// 3. Draft written rule -> candidate.
	testgit.Write(t, root, "knowledge/references/subscription/rules-draft.md", "# Draft Rule\n\nDRAFT CANDIDATE BODY\n")
	testgit.Write(t, root, "knowledge/references/subscription/rules-draft.meta.json", `{
  "schema_version": 2,
  "document": "rules-draft.md",
  "capability": "subscription",
  "owners": ["@alice"],
  "status": "draft",
  "provenance": "written"
}`)

	// 4. Code-derived rule -> candidate.
	testgit.Write(t, root, "knowledge/references/subscription/rules-code.md", "# Code Derived\n\nCODE DERIVED CANDIDATE BODY\n")
	testgit.Write(t, root, "knowledge/references/subscription/rules-code.meta.json", `{
  "schema_version": 2,
  "document": "rules-code.md",
  "capability": "subscription",
  "owners": ["@alice"],
  "status": "draft",
  "provenance": "code_derived",
  "sources": [{"type": "code", "ref": "src/renew.go:42"}]
}`)

	// 5. AI-draft rule -> candidate.
	testgit.Write(t, root, "knowledge/references/subscription/rules-ai.md", "# AI Draft\n\nAI DRAFT CANDIDATE BODY\n")
	testgit.Write(t, root, "knowledge/references/subscription/rules-ai.meta.json", `{
  "schema_version": 2,
  "document": "rules-ai.md",
  "capability": "subscription",
  "owners": ["@alice"],
  "status": "draft",
  "provenance": "ai_draft"
}`)

	// 6. Recorded data contract -> authoritative; draft contract -> candidate.
	testgit.Write(t, root, "knowledge/contracts/data/c-sub.md", "# Subscription Contract\n\nRECORDED CONTRACT BODY\n")
	testgit.Write(t, root, "knowledge/contracts/data/c-sub.meta.json", `{
  "schema_version": 2,
  "contract_id": "c-sub",
  "document": "c-sub.md",
  "kind": "data_table",
  "status": "recorded",
  "provenance": "written",
  "tables": [{"name": "subscriptions"}],
  "owner_repository": "main",
  "owners": ["@dba"],
  "declared_writers": [{"repository_id": "main"}],
  "declared_readers": [{"repository_id": "reporting-svc"}],
  "capabilities": ["subscription"],
  "change_rules": "Notify @dba before altering columns"
}`)
	testgit.Write(t, root, "knowledge/contracts/data/c-draft.md", "# Draft Contract\n\nDRAFT CONTRACT CANDIDATE BODY\n")
	testgit.Write(t, root, "knowledge/contracts/data/c-draft.meta.json", `{
  "schema_version": 2,
  "contract_id": "c-draft",
  "document": "c-draft.md",
  "kind": "data_table",
  "status": "draft",
  "provenance": "code_derived",
  "tables": [{"name": "subscription_tmp"}],
  "owner_repository": "main",
  "owners": ["@dba"],
  "declared_writers": [],
  "declared_readers": [],
  "capabilities": ["subscription"],
  "change_rules": "Draft"
}`)

	// 7. Accepted oral product ADR -> authoritative with recording source.
	testgit.Write(t, root, "knowledge/decisions/ADR-010.md", "# ADR-010\n\nORAL ACCEPTED ADR BODY\n")
	testgit.Write(t, root, "knowledge/decisions/ADR-010.meta.json", `{
  "schema_version": 2,
  "decision_id": "ADR-010",
  "document": "ADR-010.md",
  "status": "accepted",
  "decision_kind": "product",
  "provenance": "oral_recorded",
  "source_questions": ["Q-010"],
  "capabilities": ["subscription"],
  "contracts": ["c-sub"],
  "review_evidence": [],
  "supersedes": []
}`)

	run(t, root, 0, "task", "init", "check-prov", "--json")
	editJSON(t, root, "knowledge/iterations/check-prov/iteration.json", func(rec map[string]any) {
		rec["related_capabilities"] = []string{"subscription"}
	})
	commit(t, root, "mixed v2 knowledge")

	// Validate JSON classification for the selected snapshot.
	r, raw := run(t, root, 0, "context", "--task", "check-prov", "--json")
	byPath := map[string]map[string]any{}
	for _, it := range r.Result["items"].([]any) {
		item := it.(map[string]any)
		byPath[item["path"].(string)] = item
	}

	wantElig := map[string]string{
		"knowledge/references/subscription/rules.md":       "AUTHORITATIVE",
		"knowledge/references/subscription/rules-oral.md":  "AUTHORITATIVE",
		"knowledge/contracts/data/c-sub.md":                "AUTHORITATIVE",
		"knowledge/decisions/ADR-010.md":                   "AUTHORITATIVE",
		"knowledge/references/subscription/rules-draft.md": "CANDIDATE",
		"knowledge/references/subscription/rules-code.md":  "CANDIDATE",
		"knowledge/references/subscription/rules-ai.md":    "CANDIDATE",
		"knowledge/contracts/data/c-draft.md":              "CANDIDATE",
	}
	for p, want := range wantElig {
		item, ok := byPath[p]
		if !ok {
			t.Fatalf("missing item %s in result:\n%s", p, raw)
		}
		if item["eligibility"] != want {
			t.Fatalf("item %s eligibility = %v, want %s (reason=%v)", p, item["eligibility"], want, item["eligibility_reason"])
		}
	}
	// Verify recording_source is populated for oral_recorded rule and ADR.
	oralRule := byPath["knowledge/references/subscription/rules-oral.md"]
	if rec, _ := oralRule["recording_source"].(string); !strings.Contains(rec, "@pm-dana") || !strings.Contains(rec, "Q-010") {
		t.Fatalf("oral_recorded rule missing recording_source details: %+v", oralRule)
	}
	oralADR := byPath["knowledge/decisions/ADR-010.md"]
	if rec, _ := oralADR["recording_source"].(string); !strings.Contains(rec, "@pm-dana") || !strings.Contains(rec, "Q-010") {
		t.Fatalf("oral_recorded ADR missing recording_source details: %+v", oralADR)
	}

	// Default Markdown: shows authoritative bodies + oral recording provenance; hides candidate bodies (shows refs + reasons only).
	_, mdDefault := run(t, root, 0, "context", "--task", "check-prov", "--format", "markdown")
	for _, want := range []string{
		"WRITTEN RECORDED BODY",
		"ORAL RECORDED BODY",
		"RECORDED CONTRACT BODY",
		"ORAL ACCEPTED ADR BODY",
		"oral_recorded",
		"@pm-dana",
		"knowledge/references/subscription/rules-draft.md",
		"knowledge/references/subscription/rules-code.md",
		"knowledge/references/subscription/rules-ai.md",
		"knowledge/contracts/data/c-draft.md",
		"code_derived",
		"ai_draft",
	} {
		if !strings.Contains(mdDefault, want) {
			t.Fatalf("default markdown missing %q:\n%s", want, mdDefault)
		}
	}
	for _, hidden := range []string{
		"DRAFT CANDIDATE BODY",
		"CODE DERIVED CANDIDATE BODY",
		"AI DRAFT CANDIDATE BODY",
		"DRAFT CONTRACT CANDIDATE BODY",
	} {
		if strings.Contains(mdDefault, hidden) {
			t.Fatalf("default markdown must not expand candidate body %q:\n%s", hidden, mdDefault)
		}
	}

	// With --include-candidates: expands candidate bodies with provenance markers.
	_, mdCand := run(t, root, 0, "context", "--task", "check-prov", "--format", "markdown", "--include-candidates")
	for _, want := range []string{
		"DRAFT CANDIDATE BODY",
		"CODE DERIVED CANDIDATE BODY",
		"AI DRAFT CANDIDATE BODY",
		"DRAFT CONTRACT CANDIDATE BODY",
		"code_derived",
		"ai_draft",
	} {
		if !strings.Contains(mdCand, want) {
			t.Fatalf("--include-candidates markdown missing %q:\n%s", want, mdCand)
		}
	}

}

func TestV2ContextFirstScreenSummaryQuestionsContractsAndLimited(t *testing.T) {
	root := setupV2ContextRepo(t)

	// Capability rule with an open scenario pointing to Q-001 (tests deduplication across task + capability + rule).
	testgit.Write(t, root, "knowledge/references/subscription/rules.md", "# Subscription Rules\n\nCore renewal logic.\n")
	testgit.Write(t, root, "knowledge/references/subscription/rules.meta.json", `{
  "schema_version": 2,
  "document": "rules.md",
  "capability": "subscription",
  "owners": ["@alice"],
  "status": "recorded",
  "provenance": "written",
  "sources": [{"type": "doc", "ref": "PRD-200"}],
  "dimensions": {"channel": ["ios", "web"]},
  "scenarios": [
    {"id": "ios-short-month", "status": "open", "when": {"channel": "ios"}, "question_id": "Q-001"}
  ]
}`)
	testgit.Write(t, root, "knowledge/references/subscription/rules-ai.md", "# AI Candidate\n\nSuggested edge case.\n")
	testgit.Write(t, root, "knowledge/references/subscription/rules-ai.meta.json", `{
  "schema_version": 2,
  "document": "rules-ai.md",
  "capability": "subscription",
  "owners": ["@alice"],
  "status": "draft",
  "provenance": "ai_draft"
}`)

	// Data contract with two tables and cross-repo reader.
	testgit.Write(t, root, "knowledge/contracts/data/c-subscription.md", "# Subscription Tables\n\nSchema semantics.\n")
	testgit.Write(t, root, "knowledge/contracts/data/c-subscription.meta.json", `{
  "schema_version": 2,
  "contract_id": "c-subscription",
  "document": "c-subscription.md",
  "kind": "data_table",
  "status": "recorded",
  "provenance": "written",
  "tables": [
    {"name": "subscriptions", "description": "Active subscriptions"},
    {"name": "subscription_events", "description": "Lifecycle audit"}
  ],
  "owner_repository": "main",
  "owners": ["@dba"],
  "declared_writers": [{"repository_id": "main"}],
  "declared_readers": [{"repository_id": "reporting-svc"}],
  "capabilities": ["subscription"],
  "change_rules": "Coordinate schema changes with @dba and reporting-svc"
}`)

	// Q-001: open, directly linked by t-direct AND in capability subscription AND referenced by rule scenario.
	testgit.Write(t, root, "knowledge/questions/Q-001.md", "# Q-001: Short month renewal\n\nNeeds product confirmation.\n")
	testgit.Write(t, root, "knowledge/questions/Q-001.meta.json", `{
  "schema_version": 2,
  "question_id": "Q-001",
  "document": "Q-001.md",
  "capability": "subscription",
  "status": "open",
  "raised_by": "@alice",
  "raised_on": "2026-03-01",
  "owner": "@alice",
  "asked_to": "@pm-lead",
  "due": "2026-04-15",
  "impact_repositories": ["billing-svc"],
  "interim_assumption": "Clamp to last day of month"
}`)

	// Q-002: open, linked only via capability subscription (not direct task link).
	testgit.Write(t, root, "knowledge/questions/Q-002.md", "# Q-002: Grace period timezone\n\nNeeds confirmation.\n")
	testgit.Write(t, root, "knowledge/questions/Q-002.meta.json", `{
  "schema_version": 2,
  "question_id": "Q-002",
  "document": "Q-002.md",
  "capability": "subscription",
  "status": "open",
  "raised_by": "@bob",
  "raised_on": "2026-03-02",
  "owner": "@bob",
  "due": "2026-04-20"
}`)

	// Q-003: answered, pending writeback (oral).
	testgit.Write(t, root, "knowledge/questions/Q-003.md", "# Q-003: Leap year renewal\n\nAnswered orally.\n")
	testgit.Write(t, root, "knowledge/questions/Q-003.meta.json", `{
  "schema_version": 2,
  "question_id": "Q-003",
  "document": "Q-003.md",
  "capability": "subscription",
  "status": "answered",
  "raised_by": "@alice",
  "raised_on": "2026-03-01",
  "owner": "@alice",
  "answer": {
    "summary": "Feb 29 renews on Feb 28 in non-leap years",
    "answered_by": "@pm-lead",
    "answered_on": "2026-03-08",
    "channel": "oral",
    "recorded_by": "@alice",
    "trace_ref": "meeting-2026-03-08"
  }
}`)

	// Q-004: answered AND already written back (must NOT show as pending writeback).
	testgit.Write(t, root, "knowledge/questions/Q-004.md", "# Q-004: Already written back\n")
	testgit.Write(t, root, "knowledge/questions/Q-004.meta.json", `{
  "schema_version": 2,
  "question_id": "Q-004",
  "document": "Q-004.md",
  "capability": "subscription",
  "status": "answered",
  "raised_by": "@alice",
  "raised_on": "2026-03-01",
  "owner": "@alice",
  "answer": {
    "summary": "Settled",
    "answered_by": "@pm-lead",
    "answered_on": "2026-03-06",
    "channel": "chat",
    "recorded_by": "@alice",
    "trace_ref": "chat#42"
  },
  "written_back_to": [{"path": "knowledge/references/subscription/rules.md"}]
}`)

	// Tasks: direct open link, indirect only, and unmapped.
	run(t, root, 0, "task", "init", "t-direct", "--owner", "@dev-owner", "--json")
	editJSON(t, root, "knowledge/iterations/t-direct/iteration.json", func(rec map[string]any) {
		rec["related_capabilities"] = []string{"subscription"}
		rec["related_contracts"] = []string{"c-subscription"}
		rec["related_questions"] = []string{"Q-001"}
	})
	run(t, root, 0, "task", "init", "t-indirect", "--json")
	editJSON(t, root, "knowledge/iterations/t-indirect/iteration.json", func(rec map[string]any) {
		rec["related_capabilities"] = []string{"subscription"}
	})
	run(t, root, 0, "task", "init", "t-unmapped", "--json")

	commit(t, root, "summary fixture")

	// 1. Direct task with open question Q-001.
	r, raw := run(t, root, 0, "context", "--task", "t-direct", "--json")
	resultField(t, r, "discovery_status", "COMPLETE")
	summary, ok := r.Result["summary"].(map[string]any)
	if !ok {
		t.Fatalf("missing result.summary in JSON:\n%s", raw)
	}
	if summary["open_question_count"] != float64(2) {
		t.Fatalf("open_question_count = %v, want 2 (deduplicated):\n%s", summary["open_question_count"], raw)
	}
	if summary["design_converged"] != false {
		t.Fatalf("design_converged = %v, want false when task directly links open Q-001", summary["design_converged"])
	}
	prompt, _ := summary["design_convergence_prompt"].(string)
	if !strings.Contains(prompt, "Q-001") {
		t.Fatalf("design_convergence_prompt should mention Q-001, got %q", prompt)
	}
	if summary["pending_writeback_count"] != float64(1) {
		t.Fatalf("pending_writeback_count = %v, want 1 (Q-003 only):\n%s", summary["pending_writeback_count"], raw)
	}
	provCounts := summary["provenance_counts"].(map[string]any)
	if provCounts["written"] != float64(2) || provCounts["ai_draft"] != float64(1) {
		t.Fatalf("unexpected provenance_counts: %+v", provCounts)
	}

	// Verify first-screen Markdown summary appears BEFORE document partitions.
	_, md := run(t, root, 0, "context", "--task", "t-direct", "--format", "markdown")
	firstSectionIdx := strings.Index(md, "\n## Eligible project knowledge")
	if firstSectionIdx < 0 {
		t.Fatalf("missing authoritative section:\n%s", md)
	}
	firstScreen := md[:firstSectionIdx]
	for _, want := range []string{
		"subscription",
		"Open questions: 2",
		"Q-001",
		"@alice",
		"2026-04-15",
		"Q-002",
		"@bob",
		"2026-04-20",
		"Design not converged",
		"Pending writebacks: 1",
		"Q-003",
		"oral_recorded",
		"@pm-lead",
		"subscriptions",
		"subscription_events",
		"billing-svc",
		"reporting-svc",
		"@dba",
		"written=2",
		"ai_draft=1",
	} {
		if !strings.Contains(firstScreen, want) {
			t.Fatalf("first-screen summary missing %q:\n%s", want, firstScreen)
		}
	}
	if strings.Contains(firstScreen, "Q-004") {
		t.Fatalf("already-written-back Q-004 should not appear in pending writebacks:\n%s", firstScreen)
	}

	// 2. Indirect task (no direct related_questions): open questions still counted, design_converged is true.
	rInd, _ := run(t, root, 0, "context", "--task", "t-indirect", "--json")
	indSummary := rInd.Result["summary"].(map[string]any)
	if indSummary["open_question_count"] != float64(2) {
		t.Fatalf("indirect open_question_count = %v, want 2", indSummary["open_question_count"])
	}
	if indSummary["design_converged"] != true {
		t.Fatalf("indirect design_converged = %v, want true", indSummary["design_converged"])
	}
	_, mdInd := run(t, root, 0, "context", "--task", "t-indirect", "--format", "markdown")
	if strings.Contains(mdInd, "Design not converged") {
		t.Fatalf("indirect task should not show design-not-converged prompt:\n%s", mdInd)
	}

	// 3. Unmapped task: LIMITED with usable navigation hints in JSON and Markdown.
	rLim, rawLim := run(t, root, 0, "context", "--task", "t-unmapped", "--json")
	resultField(t, rLim, "discovery_status", "LIMITED")
	expectDiagnostic(t, rLim, "KET_EVIDENCE_INCOMPLETE")
	limSummary := rLim.Result["summary"].(map[string]any)
	hints, _ := limSummary["navigation_hints"].([]any)
	if len(hints) == 0 {
		t.Fatalf("LIMITED context missing navigation_hints:\n%s", rawLim)
	}
	_, mdLim := run(t, root, 0, "context", "--task", "t-unmapped", "--format", "markdown")
	if !strings.Contains(mdLim, "Discovery: LIMITED") || !strings.Contains(mdLim, "Navigation") || !strings.Contains(mdLim, "subscription") {
		t.Fatalf("LIMITED markdown missing usable navigation hints:\n%s", mdLim)
	}
}

func TestV2ContextDeterminismAndMarkdownBudget(t *testing.T) {
	root := setupV2ContextRepo(t)

	// Two large recorded rules that together exceed contextBodySize (256 KiB).
	testgit.Write(t, root, "knowledge/references/subscription/rules-a.md", "FIRST RULE WHOLE BODY\n"+strings.Repeat("a", 160<<10)+"\n")
	testgit.Write(t, root, "knowledge/references/subscription/rules-a.meta.json", `{
  "schema_version": 2,
  "document": "rules-a.md",
  "capability": "subscription",
  "owners": ["@alice"],
  "status": "recorded",
  "provenance": "written",
  "sources": [{"type": "doc", "ref": "DOC-A"}]
}`)
	testgit.Write(t, root, "knowledge/references/subscription/rules-b.md", "SECOND RULE WHOLE BODY\n"+strings.Repeat("b", 160<<10)+"\n")
	testgit.Write(t, root, "knowledge/references/subscription/rules-b.meta.json", `{
  "schema_version": 2,
  "document": "rules-b.md",
  "capability": "subscription",
  "owners": ["@alice"],
  "status": "recorded",
  "provenance": "written",
  "sources": [{"type": "doc", "ref": "DOC-B"}]
}`)
	run(t, root, 0, "task", "init", "budget-task", "--json")
	editJSON(t, root, "knowledge/iterations/budget-task/iteration.json", func(rec map[string]any) {
		rec["related_capabilities"] = []string{"subscription"}
	})
	sha := commit(t, root, "large v2 rules for budget test")

	// Determinism check for both JSON and Markdown.
	_, json1 := run(t, root, 0, "context", "--task", "budget-task", "--knowledge-rev", sha, "--json")
	_, json2 := run(t, root, 0, "context", "--task", "budget-task", "--knowledge-rev", sha, "--json")
	if json1 != json2 {
		t.Fatal("non-deterministic JSON output for identical fixed inputs")
	}

	_, md1 := run(t, root, 0, "context", "--task", "budget-task", "--knowledge-rev", sha, "--format", "markdown")
	_, md2 := run(t, root, 0, "context", "--task", "budget-task", "--knowledge-rev", sha, "--format", "markdown")
	if md1 != md2 {
		t.Fatal("non-deterministic Markdown output for identical fixed inputs")
	}
	if len(md1) > contextBodySize {
		t.Fatalf("markdown exceeded budget: %d > %d", len(md1), contextBodySize)
	}
	if !strings.Contains(md1, "FIRST RULE WHOLE BODY") {
		t.Fatalf("first whole rule should be rendered")
	}
	if strings.Contains(md1, "SECOND RULE WHOLE BODY") {
		t.Fatalf("second whole rule should be omitted when exceeding markdown budget")
	}
	if !strings.Contains(md1, "Known omissions: 1") || !strings.Contains(md1, "markdown_render_budget") {
		t.Fatalf("markdown missing omission count and reason:\n%s", md1[:min(len(md1), 2048)])
	}
}

func TestV2ContextDecisionProvenanceGuard(t *testing.T) {
	root := setupV2ContextRepo(t)

	// 1. Accepted oral product ADR with no answered source stays a candidate.
	testgit.Write(t, root, "knowledge/decisions/ADR-001.md", "# ADR-001 Product No Prov\n")
	testgit.Write(t, root, "knowledge/decisions/ADR-001.meta.json", `{
  "schema_version": 2, "decision_id": "ADR-001", "document": "ADR-001.md",
  "status": "accepted", "decision_kind": "product", "provenance": "oral_recorded",
  "capabilities": ["subscription"], "contracts": [],
  "review_evidence": [], "supersedes": []
}`)

	// 2. Accepted technical ADR with ai_draft provenance -> must stay CANDIDATE .
	testgit.Write(t, root, "knowledge/decisions/ADR-002.md", "# ADR-002 AI Draft\n")
	testgit.Write(t, root, "knowledge/decisions/ADR-002.meta.json", `{
  "schema_version": 2, "decision_id": "ADR-002", "document": "ADR-002.md",
  "status": "accepted", "decision_kind": "technical", "provenance": "ai_draft",
  "capabilities": ["subscription"], "contracts": [],
  "review_evidence": [{"system": "git-pr", "reference": "PR-2"}], "supersedes": []
}`)

	// 3. Accepted technical ADR with code_derived provenance -> must stay CANDIDATE .
	testgit.Write(t, root, "knowledge/decisions/ADR-003.md", "# ADR-003 Code Derived\n")
	testgit.Write(t, root, "knowledge/decisions/ADR-003.meta.json", `{
  "schema_version": 2, "decision_id": "ADR-003", "document": "ADR-003.md",
  "status": "accepted", "decision_kind": "technical", "provenance": "code_derived",
  "capabilities": ["subscription"], "contracts": [],
  "review_evidence": [{"system": "git-pr", "reference": "PR-3"}], "supersedes": []
}`)

	// 4. Accepted written technical ADR is authoritative.
	testgit.Write(t, root, "knowledge/decisions/ADR-004.md", "# ADR-004 Written Technical\n")
	testgit.Write(t, root, "knowledge/decisions/ADR-004.meta.json", `{
  "schema_version": 2, "decision_id": "ADR-004", "document": "ADR-004.md",
  "status": "accepted", "decision_kind": "technical", "provenance": "written",
  "capabilities": ["subscription"], "contracts": [],
  "review_evidence": [{"system": "git-pr", "reference": "PR-4"}], "supersedes": []
}`)

	run(t, root, 0, "task", "init", "adr-prov-task", "--json")
	editJSON(t, root, "knowledge/iterations/adr-prov-task/iteration.json", func(rec map[string]any) {
		rec["related_capabilities"] = []string{"subscription"}
	})
	sha := commit(t, root, "adrs for provenance guard")

	checkEligibility := func(label string, args ...string) {
		t.Helper()
		r, _ := run(t, root, 0, args...)
		byPath := map[string]string{}
		for _, raw := range r.Result["items"].([]any) {
			it := raw.(map[string]any)
			byPath[it["path"].(string)] = it["eligibility"].(string)
		}
		for _, cand := range []string{
			"knowledge/decisions/ADR-001.md",
			"knowledge/decisions/ADR-002.md",
			"knowledge/decisions/ADR-003.md",
		} {
			if got := byPath[cand]; got != "CANDIDATE" {
				t.Fatalf("%s: %s eligibility = %q, want CANDIDATE", label, cand, got)
			}
		}
		if got := byPath["knowledge/decisions/ADR-004.md"]; got != "AUTHORITATIVE" {
			t.Fatalf("%s: ADR-004 eligibility = %q, want AUTHORITATIVE", label, got)
		}
	}

	checkEligibility("fixed snapshot", "context", "--task", "adr-prov-task", "--knowledge-rev", sha, "--json")
}

func TestV2ContextManyUnrelatedMetaFilesDoNotExhaustDocumentBudget(t *testing.T) {
	root := setupV2ContextRepo(t)

	// Target capability objects that our single-capability task should load cleanly.
	testgit.Write(t, root, "knowledge/references/subscription/rules.md", "# Subscription Rules\n\nTARGET RULE BODY\n")
	testgit.Write(t, root, "knowledge/references/subscription/rules.meta.json", `{
  "schema_version": 2, "document": "rules.md", "capability": "subscription",
  "owners": ["@alice"], "status": "recorded", "provenance": "written",
  "sources": [{"type": "doc", "ref": "PRD-1"}]
}`)
	testgit.Write(t, root, "knowledge/contracts/data/sub_ledger.md", "# Sub Ledger\n\nTARGET CONTRACT BODY\n")
	testgit.Write(t, root, "knowledge/contracts/data/sub_ledger.meta.json", `{
  "schema_version": 2, "contract_id": "sub_ledger", "document": "sub_ledger.md",
  "kind": "data_table", "status": "recorded", "provenance": "written",
  "tables": [{"name": "sub_ledger"}], "owner_repository": "main",
  "owners": ["@alice"], "declared_writers": [], "declared_readers": [],
  "capabilities": ["subscription"], "change_rules": "Additive only."
}`)
	testgit.Write(t, root, "knowledge/questions/Q-900.md", "# Q-900\n\nTARGET QUESTION BODY\n")
	testgit.Write(t, root, "knowledge/questions/Q-900.meta.json", `{
  "schema_version": 2, "question_id": "Q-900", "document": "Q-900.md",
  "capability": "subscription", "status": "open",
  "raised_by": "@alice", "raised_on": "2026-03-01", "owner": "@alice"
}`)

	// Populate >260 unrelated .meta.json files across rules, contracts, and questions.
	for i := 1; i <= 100; i++ {
		capID := fmt.Sprintf("other-cap-%03d", i)
		testgit.Write(t, root, fmt.Sprintf("knowledge/references/%s/rules.md", capID), "# Rule\n")
		testgit.Write(t, root, fmt.Sprintf("knowledge/references/%s/rules.meta.json", capID), fmt.Sprintf(`{
  "schema_version": 2, "document": "rules.md", "capability": %q,
  "owners": ["@bob"], "status": "recorded", "provenance": "written",
  "sources": [{"type": "doc", "ref": "DOC-%d"}]
}`, capID, i))
	}
	for i := 1; i <= 100; i++ {
		cid := fmt.Sprintf("other_contract_%03d", i)
		testgit.Write(t, root, fmt.Sprintf("knowledge/contracts/data/%s.md", cid), "# Contract\n")
		testgit.Write(t, root, fmt.Sprintf("knowledge/contracts/data/%s.meta.json", cid), fmt.Sprintf(`{
  "schema_version": 2, "contract_id": %q, "document": "%s.md",
  "kind": "data_table", "status": "recorded", "provenance": "written",
  "tables": [{"name": %q}], "owner_repository": "main",
  "owners": ["@bob"], "declared_writers": [], "declared_readers": [],
  "capabilities": ["billing"], "change_rules": "Additive only."
}`, cid, cid, cid))
	}
	for i := 1; i <= 70; i++ {
		qid := fmt.Sprintf("Q-%03d", i)
		testgit.Write(t, root, fmt.Sprintf("knowledge/questions/%s.md", qid), "# Question\n")
		testgit.Write(t, root, fmt.Sprintf("knowledge/questions/%s.meta.json", qid), fmt.Sprintf(`{
  "schema_version": 2, "question_id": %q, "document": "%s.md",
  "capability": "billing", "status": "open",
  "raised_by": "@bob", "raised_on": "2026-03-01", "owner": "@bob"
}`, qid, qid))
	}

	run(t, root, 0, "task", "init", "single-cap-task", "--json")
	editJSON(t, root, "knowledge/iterations/single-cap-task/iteration.json", func(rec map[string]any) {
		rec["related_capabilities"] = []string{"subscription"}
	})
	sha := commit(t, root, "270 unrelated meta files plus target subscription objects")

	r, _ := run(t, root, 0, "context", "--task", "single-cap-task", "--knowledge-rev", sha, "--json")
	resultField(t, r, "discovery_status", "COMPLETE")
	if got := r.Result["omitted_count"].(float64); got != 0 {
		t.Fatalf("expected omitted_count=0, got %v (omitted=%+v)", got, r.Result["omitted_references"])
	}
	if hasDiagnostic(r, "KET_CONTEXT_LIMIT") {
		t.Fatalf("unexpected KET_CONTEXT_LIMIT: %+v", r.Diagnostics)
	}
	paths := map[string]bool{}
	for _, raw := range r.Result["items"].([]any) {
		paths[raw.(map[string]any)["path"].(string)] = true
	}
	for _, want := range []string{
		"knowledge/references/subscription/rules.md",
		"knowledge/contracts/data/sub_ledger.md",
		"knowledge/questions/Q-900.md",
	} {
		if !paths[want] {
			t.Fatalf("missing expected target item %q in %+v", want, paths)
		}
	}
}

func TestV2ContextWorktreeNewAndModifiedQuestions(t *testing.T) {
	root := setupV2ContextRepo(t)

	testgit.Write(t, root, "knowledge/references/subscription/rules.md", "# Subscription Rules\n\nCOMMITTED RULE BODY.\n")
	testgit.Write(t, root, "knowledge/references/subscription/rules.meta.json", `{
  "schema_version": 2,
  "document": "rules.md",
  "capability": "subscription",
  "owners": ["@alice"],
  "status": "recorded",
  "provenance": "written",
  "sources": [{"type": "doc", "ref": "PRD-300"}],
  "dimensions": {"channel": ["ios", "web"]},
  "scenarios": [
    {"id": "ios-grace", "status": "open", "when": {"channel": "ios"}, "question_id": "Q-001"}
  ]
}`)
	// Q-001 starts open in HEAD; later answered in worktree.
	testgit.Write(t, root, "knowledge/questions/Q-001.md", "# Q-001\n\nCOMMITTED OPEN Q-001 BODY.\n")
	testgit.Write(t, root, "knowledge/questions/Q-001.meta.json", `{
  "schema_version": 2,
  "question_id": "Q-001",
  "document": "Q-001.md",
  "capability": "subscription",
  "status": "open",
  "raised_by": "@alice",
  "raised_on": "2026-03-01",
  "owner": "@alice",
  "due": "2026-04-15"
}`)
	// Q-002 starts open in HEAD and stays untouched in worktree.
	testgit.Write(t, root, "knowledge/questions/Q-002.md", "# Q-002\n\nCOMMITTED UNTOUCHED Q-002 BODY.\n")
	testgit.Write(t, root, "knowledge/questions/Q-002.meta.json", `{
  "schema_version": 2,
  "question_id": "Q-002",
  "document": "Q-002.md",
  "capability": "subscription",
  "status": "open",
  "raised_by": "@bob",
  "raised_on": "2026-03-02",
  "owner": "@bob",
  "due": "2026-04-20"
}`)
	// Oral product ADR citing Q-001 with no review_evidence: must stay CANDIDATE in HEAD even after Q-001 is answered only in worktree.
	testgit.Write(t, root, "knowledge/decisions/ADR-020.md", "# ADR-020\n\nORAL PRODUCT ADR BODY.\n")
	testgit.Write(t, root, "knowledge/decisions/ADR-020.meta.json", `{
  "schema_version": 2,
  "decision_id": "ADR-020",
  "document": "ADR-020.md",
  "status": "accepted",
  "decision_kind": "product",
  "provenance": "oral_recorded",
  "source_questions": ["Q-001"],
  "capabilities": ["subscription"],
  "contracts": [],
  "review_evidence": [],
  "supersedes": []
}`)

	run(t, root, 0, "task", "init", "wt-q-task", "--owner", "@alice", "--json")
	editJSON(t, root, "knowledge/iterations/wt-q-task/iteration.json", func(rec map[string]any) {
		rec["related_capabilities"] = []string{"subscription"}
		rec["related_questions"] = []string{"Q-001", "Q-002"}
	})
	run(t, root, 0, "task", "init", "other-q-task", "--owner", "@bob", "--json")
	baseSHA := commit(t, root, "baseline with committed open questions and task")

	// Worktree updates (uncommitted):
	// 1. Add new Q-010 and link it in wt-q-task iteration.json and 00-index.md.
	const q010Body = "# Q-010\n\nWORKTREE NEW Q-010 BODY.\n"
	testgit.Write(t, root, "knowledge/questions/Q-010.md", q010Body)
	testgit.Write(t, root, "knowledge/questions/Q-010.meta.json", `{
  "schema_version": 2,
  "question_id": "Q-010",
  "document": "Q-010.md",
  "capability": "subscription",
  "status": "open",
  "raised_by": "@alice",
  "raised_on": "2026-03-10",
  "owner": "@alice",
  "due": "2026-04-25",
  "interim_assumption": "Use 3-day grace window"
}`)
	editJSON(t, root, "knowledge/iterations/wt-q-task/iteration.json", func(rec map[string]any) {
		rec["related_questions"] = []string{"Q-001", "Q-002", "Q-010"}
	})
	testgit.Write(t, root, "knowledge/iterations/wt-q-task/00-index.md", "# wt-q-task\n\nSee [Q-010](../../questions/Q-010.md) and [Q-001](../../questions/Q-001.md).\n")

	// 2. Answer committed Q-001 in worktree (pending writeback).
	const q001UpdatedBody = "# Q-001\n\nWORKTREE ANSWERED Q-001 BODY.\n"
	testgit.Write(t, root, "knowledge/questions/Q-001.md", q001UpdatedBody)
	testgit.Write(t, root, "knowledge/questions/Q-001.meta.json", `{
  "schema_version": 2,
  "question_id": "Q-001",
  "document": "Q-001.md",
  "capability": "subscription",
  "status": "answered",
  "raised_by": "@alice",
  "raised_on": "2026-03-01",
  "owner": "@alice",
  "due": "2026-04-15",
  "answer": {
    "summary": "Clamp grace period to UTC midnight",
    "answered_by": "@pm-lead",
    "answered_on": "2026-03-11",
    "channel": "oral",
    "recorded_by": "@alice",
    "trace_ref": "sync-2026-03-11"
  }
}`)

	// 3. Create unrelated uncommitted Q-011 in the SAME capability (referenced only by other-q-task): must NEVER leak.
	testgit.Write(t, root, "knowledge/questions/Q-011.md", "# Q-011\n\nUNRELATED WORKTREE Q-011 MUST NOT LEAK.\n")
	testgit.Write(t, root, "knowledge/questions/Q-011.meta.json", `{
  "schema_version": 2,
  "question_id": "Q-011",
  "document": "Q-011.md",
  "capability": "subscription",
  "status": "open",
  "raised_by": "@bob",
  "raised_on": "2026-03-10",
  "owner": "@bob"
}`)
	editJSON(t, root, "knowledge/iterations/other-q-task/iteration.json", func(rec map[string]any) {
		rec["related_capabilities"] = []string{"subscription"}
		rec["related_questions"] = []string{"Q-011"}
	})

	q010Sum := sha256.Sum256([]byte(q010Body))
	wantQ010Hex := hex.EncodeToString(q010Sum[:])
	q001Sum := sha256.Sum256([]byte(q001UpdatedBody))
	wantQ001Hex := hex.EncodeToString(q001Sum[:])

	verifyWorktreeOverlay := func(label string, extraArgs ...string) {
		t.Helper()
		jsonArgs := append([]string{"context", "--task", "wt-q-task"}, extraArgs...)
		jsonArgs = append(jsonArgs, "--json")
		r, raw := run(t, root, 0, jsonArgs...)
		resultField(t, r, "resolved_revision", baseSHA)
		resultField(t, r, "snapshot_consistency", "best_effort")
		resultField(t, r, "discovery_status", "COMPLETE")
		if hasDiagnostic(r, "KET_EVIDENCE_INCOMPLETE") || hasDiagnostic(r, "KET_LINK_BROKEN") {
			t.Fatalf("%s: unexpected diagnostics: %+v", label, r.Diagnostics)
		}

		itemsByPath := map[string][]map[string]any{}
		for _, rawItem := range r.Result["items"].([]any) {
			it := rawItem.(map[string]any)
			p := it["path"].(string)
			itemsByPath[p] = append(itemsByPath[p], it)
		}

		// Q-011 must never leak.
		if _, leaked := itemsByPath["knowledge/questions/Q-011.md"]; leaked || strings.Contains(raw, "Q-011") {
			t.Fatalf("%s: unrelated worktree Q-011 leaked:\n%s", label, raw)
		}

		// Q-010: single task_worktree CANDIDATE entry, overrides_snapshot=false.
		q010Items := itemsByPath["knowledge/questions/Q-010.md"]
		if len(q010Items) != 1 {
			t.Fatalf("%s: expected 1 Q-010 item, got %d (%s)", label, len(q010Items), raw)
		}
		q010 := q010Items[0]
		if q010["source_kind"] != "task_worktree" || q010["verification_scope"] != "worktree" || q010["evidence_status"] != "UNVERIFIED" {
			t.Fatalf("%s: unexpected Q-010 provenance fields: %+v", label, q010)
		}
		if q010["revision"] != nil || q010["content_sha256"] != wantQ010Hex || q010["overrides_snapshot"] != false {
			t.Fatalf("%s: unexpected Q-010 fingerprint/override fields: %+v", label, q010)
		}
		if q010["eligibility"] != "CANDIDATE" || q010["eligibility_reason"] != "open_question" {
			t.Fatalf("%s: unexpected Q-010 eligibility: %+v", label, q010)
		}

		// Q-001: single replacement task_worktree CANDIDATE entry, overrides_snapshot=true, answered_pending_writeback.
		q001Items := itemsByPath["knowledge/questions/Q-001.md"]
		if len(q001Items) != 1 {
			t.Fatalf("%s: expected single replacement Q-001 item, got %d (%+v)", label, len(q001Items), q001Items)
		}
		q001 := q001Items[0]
		if q001["source_kind"] != "task_worktree" || q001["overrides_snapshot"] != true || q001["content_sha256"] != wantQ001Hex {
			t.Fatalf("%s: unexpected Q-001 worktree override fields: %+v", label, q001)
		}
		if q001["object_status"] != "answered" || q001["eligibility"] != "CANDIDATE" || q001["eligibility_reason"] != "answered_pending_writeback" {
			t.Fatalf("%s: unexpected Q-001 status/eligibility: %+v", label, q001)
		}

		// Q-002: untouched committed question stays git_tree VERIFIED without overrides_snapshot.
		q002Items := itemsByPath["knowledge/questions/Q-002.md"]
		if len(q002Items) != 1 {
			t.Fatalf("%s: expected 1 Q-002 item, got %d", label, len(q002Items))
		}
		if q002Items[0]["source_kind"] != "git_tree" || q002Items[0]["evidence_status"] != "VERIFIED" || q002Items[0]["overrides_snapshot"] != nil {
			t.Fatalf("%s: untouched committed Q-002 should remain git_tree VERIFIED: %+v", label, q002Items[0])
		}

		// ADR-020: must NOT be elevated to AUTHORITATIVE by uncommitted worktree answer on Q-001.
		adrItems := itemsByPath["knowledge/decisions/ADR-020.md"]
		if len(adrItems) != 1 || adrItems[0]["eligibility"] != "CANDIDATE" || adrItems[0]["eligibility_reason"] != "missing_oral_decision_evidence" {
			t.Fatalf("%s: worktree Q-001 answer must not elevate committed oral ADR: %+v", label, adrItems)
		}

		// Summary counts and source_kind tags.
		summary := r.Result["summary"].(map[string]any)
		if summary["open_question_count"] != float64(2) || summary["design_converged"] != false {
			t.Fatalf("%s: unexpected open question summary: %+v", label, summary)
		}
		openByID := map[string]map[string]any{}
		for _, entry := range summary["open_questions"].([]any) {
			m := entry.(map[string]any)
			openByID[m["question_id"].(string)] = m
		}
		if openByID["Q-010"]["source_kind"] != "task_worktree" {
			t.Fatalf("%s: summary open_questions Q-010 missing source_kind=task_worktree: %+v", label, openByID["Q-010"])
		}
		if _, hasSource := openByID["Q-002"]["source_kind"]; hasSource {
			t.Fatalf("%s: untouched committed Q-002 should omit summary source_kind: %+v", label, openByID["Q-002"])
		}
		if summary["pending_writeback_count"] != float64(1) {
			t.Fatalf("%s: pending_writeback_count = %v, want 1", label, summary["pending_writeback_count"])
		}
		wb := summary["pending_writebacks"].([]any)[0].(map[string]any)
		if wb["question_id"] != "Q-001" || wb["source_kind"] != "task_worktree" || wb["provenance"] != "oral_recorded" {
			t.Fatalf("%s: unexpected pending_writebacks[0]: %+v", label, wb)
		}

		// Default Markdown: shows [worktree] tags and SHA-256 headers, keeps CANDIDATE bodies collapsed.
		mdArgs := append([]string{"context", "--task", "wt-q-task"}, extraArgs...)
		mdArgs = append(mdArgs, "--format", "markdown")
		_, md := run(t, root, 0, mdArgs...)
		for _, want := range []string{
			"Discovery: COMPLETE",
			"Open questions: 2",
			"Q-010 [direct] [worktree]",
			"Q-002 [direct] (subscription)",
			"Pending writebacks: 1",
			"Q-001 (subscription) owner=@alice [worktree] [oral_recorded]",
			wantQ010Hex,
			wantQ001Hex,
		} {
			if !strings.Contains(md, want) {
				t.Fatalf("%s: markdown missing %q:\n%s", label, want, md)
			}
		}
		for _, forbidden := range []string{
			"Q-002 [direct] [worktree]",
			"WORKTREE NEW Q-010 BODY.",
			"WORKTREE ANSWERED Q-001 BODY.",
			"Q-011",
		} {
			if strings.Contains(md, forbidden) {
				t.Fatalf("%s: default markdown should not contain %q:\n%s", label, forbidden, md)
			}
		}

		// With --include-candidates: expands worktree Q-ID bodies while still isolating Q-011.
		candArgs := append(mdArgs, "--include-candidates")
		_, mdCand := run(t, root, 0, candArgs...)
		for _, want := range []string{"WORKTREE NEW Q-010 BODY.", "WORKTREE ANSWERED Q-001 BODY."} {
			if !strings.Contains(mdCand, want) {
				t.Fatalf("%s: --include-candidates missing %q:\n%s", label, want, mdCand)
			}
		}
		if strings.Contains(mdCand, "Q-011") {
			t.Fatalf("%s: --include-candidates leaked Q-011:\n%s", label, mdCand)
		}
	}

	// 1. Default mode (HEAD + current task worktree).
	verifyWorktreeOverlay("default mode")

	// 2. Explicit --knowledge-rev WITH --include-worktree.
	verifyWorktreeOverlay("pinned + include-worktree", "--knowledge-rev", baseSHA, "--include-worktree")

	// 3. Explicit --knowledge-rev WITHOUT --include-worktree must replay immutable commit only.
	rFixed, rawFixed := run(t, root, 0, "context", "--task", "wt-q-task", "--knowledge-rev", baseSHA, "--json")
	resultField(t, rFixed, "snapshot_consistency", "fixed_git_commits")
	resultField(t, rFixed, "discovery_status", "COMPLETE")
	if strings.Contains(rawFixed, "task_worktree") || strings.Contains(rawFixed, "Q-010") || strings.Contains(rawFixed, "Q-011") {
		t.Fatalf("pinned --knowledge-rev leaked worktree question data:\n%s", rawFixed)
	}
	fixedSummary := rFixed.Result["summary"].(map[string]any)
	if fixedSummary["open_question_count"] != float64(2) || fixedSummary["pending_writeback_count"] != float64(0) {
		t.Fatalf("pinned --knowledge-rev should see committed open Q-001 and Q-002 only: %+v", fixedSummary)
	}
	_, mdFixed := run(t, root, 0, "context", "--task", "wt-q-task", "--knowledge-rev", baseSHA, "--format", "markdown")
	if strings.Contains(mdFixed, "[worktree]") || strings.Contains(mdFixed, "Q-010") {
		t.Fatalf("pinned markdown leaked worktree marker or Q-010:\n%s", mdFixed)
	}
}

func TestV2ContextWorktreeQuestionBodyEditAndInvalidMeta(t *testing.T) {
	root := setupV2ContextRepo(t)

	testgit.Write(t, root, "knowledge/questions/Q-001.md", "# Q-001\n\nCOMMITTED BODY.\n")
	testgit.Write(t, root, "knowledge/questions/Q-001.meta.json", `{
  "schema_version": 2,
  "question_id": "Q-001",
  "document": "Q-001.md",
  "capability": "subscription",
  "status": "open",
  "raised_by": "@alice",
  "raised_on": "2026-03-01",
  "owner": "@alice"
}`)
	run(t, root, 0, "task", "init", "body-edit-task", "--json")
	editJSON(t, root, "knowledge/iterations/body-edit-task/iteration.json", func(rec map[string]any) {
		rec["related_questions"] = []string{"Q-001"}
	})
	commit(t, root, "baseline for body edit test")

	// 1. Editing only Q-001.md (keeping Q-001.meta.json unchanged) still activates task_worktree override.
	const editedBody = "# Q-001\n\nEDITED BODY ONLY.\n"
	testgit.Write(t, root, "knowledge/questions/Q-001.md", editedBody)
	sum := sha256.Sum256([]byte(editedBody))
	wantHex := hex.EncodeToString(sum[:])

	r, raw := run(t, root, 0, "context", "--task", "body-edit-task", "--json")
	resultField(t, r, "discovery_status", "COMPLETE")
	found := false
	for _, rawItem := range r.Result["items"].([]any) {
		it := rawItem.(map[string]any)
		if it["path"] == "knowledge/questions/Q-001.md" {
			found = true
			if it["source_kind"] != "task_worktree" || it["overrides_snapshot"] != true || it["content_sha256"] != wantHex {
				t.Fatalf("expected task_worktree override on body-only edit, got %+v", it)
			}
		}
	}
	if !found {
		t.Fatalf("missing Q-001 item:\n%s", raw)
	}

	// 2. Malformed worktree Q-099.meta.json fails loud with KET_SCHEMA_INVALID and does not emit misleading missing_question.
	testgit.Write(t, root, "knowledge/questions/Q-099.md", "# Q-099\n")
	testgit.Write(t, root, "knowledge/questions/Q-099.meta.json", `{"schema_version": 2, "question_id": "Q-099"`)
	editJSON(t, root, "knowledge/iterations/body-edit-task/iteration.json", func(rec map[string]any) {
		rec["related_questions"] = []string{"Q-001", "Q-099"}
	})
	rBad, rawBad := run(t, root, 1, "context", "--task", "body-edit-task", "--json")
	resultField(t, rBad, "discovery_status", "LIMITED")
	expectDiagnostic(t, rBad, "KET_SCHEMA_INVALID")
	if strings.Contains(rawBad, "missing_question") {
		t.Fatalf("malformed worktree question should not also report missing_question:\n%s", rawBad)
	}
}
