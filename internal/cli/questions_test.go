package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ket/internal/testgit"
	"ket/schemas/v2"
)

func setupV2QuestionsProject(t *testing.T) string {
	t.Helper()
	return setupV2RulesProject(t, []map[string]any{
		{"id": "points", "owners": []string{"@alice"}},
		{"id": "billing", "owners": []string{"@bob"}},
	})
}

func writeQuestion(t *testing.T, root, qid, body, metaJSON string) {
	t.Helper()
	testgit.Write(t, root, ".ket/questions/"+qid+".md", body)
	testgit.Write(t, root, ".ket/questions/"+qid+".meta.json", metaJSON)
}

func diagnosticByCode(r v2.Response, code string) (v2.Diagnostic, bool) {
	for _, d := range r.Diagnostics {
		if d.Code == code {
			return d, true
		}
	}
	return v2.Diagnostic{}, false
}

func TestQuestionLifecycleOpenAnsweredWritebackAndClosure(t *testing.T) {
	t.Parallel()
	root := setupV2QuestionsProject(t)
	run(t, root, 0, "task", "init", "001-short-month-points", "--json")

	// 1. Open question linked to task and rule open scenario.
	writeQuestion(t, root, "Q-001", "# Q-001: Short month accrual day\n\nPending PM answer.\n", `{
  "schema_version": 2,
  "question_id": "Q-001",
  "document": "Q-001.md",
  "capability": "points",
  "status": "open",
  "raised_by": "@alice",
  "raised_on": "2026-11-20",
  "owner": "@bob",
  "asked_to": "@pm-carol",
  "due": "2026-11-28",
  "impact_repositories": ["main"],
  "source_task": "001-short-month-points",
  "interim_assumption": "Use last calendar day of the month."
}`)
	testgit.Write(t, root, ".ket/references/points/index.md", "[Rules](rules.md)\n")
	testgit.Write(t, root, ".ket/references/points/rules.md", "# Points Rules\n\nPending Q-001.\n")
	testgit.Write(t, root, ".ket/references/points/rules.meta.json", `{
  "schema_version": 2,
  "document": "rules.md",
  "capability": "points",
  "owners": ["@alice"],
  "status": "recorded",
  "provenance": "written",
  "sources": [{"type": "doc", "ref": "docs/prd.md"}],
  "dimensions": {"month_type": ["normal", "short"]},
  "scenarios": [
    {"id": "normal", "status": "defined", "when": {"month_type": "normal"}, "sources": [{"type": "doc", "ref": "docs/prd.md"}]},
    {"id": "short", "status": "open", "when": {"month_type": "short"}, "question_id": "Q-001"}
  ]
}`)
	editJSON(t, root, ".ket/iterations/001-short-month-points/iteration.json", func(rec map[string]any) {
		rec["related_capabilities"] = []string{"points"}
		rec["related_questions"] = []string{"Q-001"}
		rec["knowledge_refs"] = []string{"questions/Q-001.md"}
	})

	r, _ := run(t, root, 0, "validate", "--json")
	if got := findCheck(t, r, "questions"); got != "PASS" {
		t.Fatalf("questions = %q, want PASS; diagnostics: %+v", got, r.Diagnostics)
	}
	if got := findCheck(t, r, "question_due_dates"); got == "NOT_RUN" {
		t.Fatalf("worktree validate without --as-of should run question_due_dates using local today, got NOT_RUN")
	}
	resultField(t, r, "as_of_source", "local_today")

	// 2. Question answered orally without trace_ref and without written_back_to -> WARNING + REVIEW_REQUIRED (exit 0).
	// Rule open scenario referencing answered Q-001 is still allowed during pending writeback.
	writeQuestion(t, root, "Q-001", "# Q-001: Short month accrual day\n\nAnswered in standup.\n", `{
  "schema_version": 2,
  "question_id": "Q-001",
  "document": "Q-001.md",
  "capability": "points",
  "status": "answered",
  "raised_by": "@alice",
  "raised_on": "2026-11-20",
  "owner": "@bob",
  "source_task": "001-short-month-points",
  "answer": {
    "summary": "Accrue on the last calendar day of the month.",
    "answered_by": "@pm-carol",
    "answered_on": "2026-11-25",
    "channel": "oral",
    "recorded_by": "@bob"
  }
}`)
	r, _ = run(t, root, 0, "validate", "--json")
	if got := findCheck(t, r, "questions"); got != "NEEDS_REVIEW" {
		t.Fatalf("questions = %q, want NEEDS_REVIEW; diagnostics: %+v", got, r.Diagnostics)
	}
	if got := findCheck(t, r, "capability_rules"); got != "PASS" {
		t.Fatalf("capability_rules = %q, want PASS while open scenario points to answered Q-001; diagnostics: %+v", got, r.Diagnostics)
	}
	if d, ok := diagnosticByCode(r, "KET_QUESTION_TRACE_MISSING"); !ok || d.Severity != "WARNING" {
		t.Fatalf("expected WARNING KET_QUESTION_TRACE_MISSING, got %+v", r.Diagnostics)
	}
	if d, ok := diagnosticByCode(r, "KET_QUESTION_WRITEBACK_PENDING"); !ok || d.Severity != "REVIEW_REQUIRED" {
		t.Fatalf("expected REVIEW_REQUIRED KET_QUESTION_WRITEBACK_PENDING, got %+v", r.Diagnostics)
	}

	// 3. Write back to rule and oral product ADR, update rule scenario to defined, commit, then close task as updated.
	testgit.Write(t, root, ".ket/references/points/rules.md", "# Points Rules\n\n## short-month-accrual\n\nAccrue on last calendar day.\n")
	testgit.Write(t, root, ".ket/references/points/rules.meta.json", `{
  "schema_version": 2,
  "document": "rules.md",
  "capability": "points",
  "owners": ["@alice"],
  "status": "recorded",
  "provenance": "oral_recorded",
  "sources": [{"type": "question", "ref": "Q-001"}],
  "dimensions": {"month_type": ["normal", "short"]},
  "scenarios": [
    {"id": "normal", "status": "defined", "when": {"month_type": "normal"}, "sources": [{"type": "doc", "ref": "docs/prd.md"}]},
    {"id": "short", "status": "defined", "when": {"month_type": "short"}, "sources": [{"type": "question", "ref": "Q-001"}]}
  ]
}`)
	testgit.Write(t, root, ".ket/decisions/ADR-001.md", "# ADR-001: Short month accrual\n\nRecorded from Q-001.\n")
	testgit.Write(t, root, ".ket/decisions/ADR-001.meta.json", `{
  "schema_version": 2,
  "decision_id": "ADR-001",
  "document": "ADR-001.md",
  "status": "accepted",
  "decision_kind": "product",
  "provenance": "oral_recorded",
  "source_questions": ["Q-001"],
  "capabilities": ["points"],
  "contracts": [],
  "review_evidence": [],
  "supersedes": []
}`)
	writeQuestion(t, root, "Q-001", "# Q-001: Short month accrual day\n\nWritten back to rules and ADR-001.\n", `{
  "schema_version": 2,
  "question_id": "Q-001",
  "document": "Q-001.md",
  "capability": "points",
  "status": "answered",
  "raised_by": "@alice",
  "raised_on": "2026-11-20",
  "owner": "@bob",
  "source_task": "001-short-month-points",
  "answer": {
    "summary": "Accrue on the last calendar day of the month.",
    "answered_by": "@pm-carol",
    "answered_on": "2026-11-25",
    "channel": "oral",
    "recorded_by": "@bob",
    "trace_ref": "standup/2026-11-25"
  },
  "written_back_to": [
    {"path": "references/points/rules.md", "anchor": "short-month-accrual"},
    {"path": "decisions/ADR-001.md"}
  ]
}`)
	writeQuestion(t, root, "Q-002", "# Q-002: Dropped question\n\nNo longer needed.\n", `{
  "schema_version": 2,
  "question_id": "Q-002",
  "document": "Q-002.md",
  "capability": "points",
  "status": "dropped",
  "raised_by": "@alice",
  "raised_on": "2026-11-20",
  "owner": "@bob",
  "source_task": "001-short-month-points",
  "dropped_reason": "Out of scope for this release."
}`)
	writebackSHA := commit(t, root, "write back Q-001 to rule and ADR")

	editJSON(t, root, ".ket/iterations/001-short-month-points/iteration.json", func(rec map[string]any) {
		rec["related_questions"] = []string{"Q-001", "Q-002"}
		rec["status"] = "closed"
		rec["closure"] = map[string]any{
			"disposition": "updated",
			"summary":     "Recorded short-month accrual decision in rule and ADR-001.",
			"knowledge_refs": []map[string]string{
				{"knowledge_revision": writebackSHA, "path": "references/points/rules.md"},
				{"knowledge_revision": writebackSHA, "path": "decisions/ADR-001.md"},
			},
		}
	})
	closedSHA := commit(t, root, "close task with writeback refs")

	r, _ = run(t, root, 0, "validate", "--json")
	if got := findCheck(t, r, "questions"); got != "PASS" {
		t.Fatalf("questions = %q, want PASS; diagnostics: %+v", got, r.Diagnostics)
	}
	if got := findCheck(t, r, "tasks"); got != "PASS" {
		t.Fatalf("tasks = %q, want PASS; diagnostics: %+v", got, r.Diagnostics)
	}
	if got := findCheck(t, r, "capability_rules"); got != "PASS" {
		t.Fatalf("capability_rules = %q, want PASS; diagnostics: %+v", got, r.Diagnostics)
	}
	// Baseline scope matches worktree cleanly.
	r, _ = run(t, root, 0, "validate", "--scope", "baseline", "--knowledge-rev", closedSHA, "--json")
	if got := findCheck(t, r, "questions"); got != "PASS" {
		t.Fatalf("baseline questions = %q, want PASS; diagnostics: %+v", got, r.Diagnostics)
	}
	if got := findCheck(t, r, "tasks"); got != "PASS" {
		t.Fatalf("baseline tasks = %q, want PASS; diagnostics: %+v", got, r.Diagnostics)
	}
}

func TestQuestionValidationErrorsAndReviews(t *testing.T) {
	t.Parallel()
	root := setupV2QuestionsProject(t)
	const dir = "questions/"
	meta := func(id, fields string) string {
		return fmt.Sprintf(`{
			"schema_version": 2, "question_id": %q, "document": %q,
			"capability": "points", "raised_by": "@a", "raised_on": "2026-11-20", "owner": "@b", %s
		}`, id, id+".md", fields)
	}
	write := func(id, fields string) {
		t.Helper()
		writeQuestion(t, root, id, "# "+id+"\n", meta(id, fields))
	}
	testgit.Write(t, root, ".ket/"+dir+"Q-001.md", "# Unpaired question\n")
	testgit.Write(t, root, ".ket/"+dir+"Q-002.meta.json", meta("Q-002", `"status": "open"`))
	writeQuestion(t, root, "Q-003", "# Mismatched ID\n", strings.Replace(meta("Q-003", `"status": "open"`), "Q-003", "Q-999", 1))
	write("Q-004", `"status": "open"`)
	testgit.Write(t, root, ".ket/"+dir+"sub/Q-004.md", "# Duplicate question\n")
	testgit.Write(t, root, ".ket/"+dir+"sub/Q-004.meta.json", meta("Q-004", `"status": "open"`))
	write("Q-005", `"status": "open", "unexpected": true`)
	write("Q-006", `"status": "dropped", "dropped_reason": "   "`)
	write("Q-007", `"status": "open", "due": "2026-02-30"`)
	write("Q-008", `"status": "open", "impact_repositories": ["unknown-repo"]`)

	const answer = `"status": "answered", "answer": {
		"summary": "confirmed", "answered_by": "@pm", "answered_on": "2026-11-21",
		"channel": "chat", "recorded_by": "@b", "trace_ref": "chat/1"
	}`
	write("Q-009", answer+`, "written_back_to": [{"path":"references/points/rules.md"}]`)
	testgit.Write(t, root, ".ket/archive/old.md", "# Archived note\n")
	write("Q-010", answer+`, "written_back_to": [{"path":"archive/old.md"}]`)

	r, _ := run(t, root, 1, "validate", "--json")
	for file, code := range map[string]string{
		"Q-001.md":            "KET_QUESTION_PAIR_MISSING",
		"Q-002.md":            "KET_QUESTION_PAIR_MISSING",
		"Q-003.meta.json":     "KET_QUESTION_INVALID",
		"sub/Q-004.meta.json": "KET_QUESTION_INVALID",
		"Q-005.meta.json":     "KET_SCHEMA_INVALID",
		"Q-006.meta.json":     "KET_QUESTION_INVALID",
		"Q-007.meta.json":     "KET_QUESTION_INVALID",
		"Q-008.meta.json":     "KET_REPOSITORY_UNKNOWN",
		"Q-009.meta.json":     "KET_QUESTION_WRITEBACK_INVALID",
		"Q-010.meta.json":     "KET_QUESTION_WRITEBACK_INVALID",
	} {
		expectFileDiagnostic(t, r, dir+file, code)
	}

	// Review diagnostics keep a zero exit code on their own.
	if err := os.RemoveAll(filepath.Join(root, defaultKnowledgeDir, dir)); err != nil {
		t.Fatal(err)
	}
	review := strings.Replace(meta("Q-001", `"status": "open", "source_task": "003-ghost-task"`), "points", "undeclared-cap", 1)
	writeQuestion(t, root, "Q-001", "# Review question\n", review)
	r, _ = run(t, root, 0, "validate", "--json")
	if got := findCheck(t, r, "questions"); got != "NEEDS_REVIEW" {
		t.Fatalf("questions = %q, want NEEDS_REVIEW", got)
	}
	for _, code := range []string{"KET_QUESTION_SOURCE_TASK_MISSING", "KET_CAPABILITY_UNDECLARED"} {
		if !contractHasDiagnostic(r, code, "REVIEW_REQUIRED") {
			t.Errorf("expected review diagnostic %s: %+v", code, r.Diagnostics)
		}
	}
}

func TestADRV2ValidationAndCrossChecks(t *testing.T) {
	t.Parallel()
	root := setupV2QuestionsProject(t)
	const adr = ".ket/decisions/ADR-001.meta.json"
	testgit.Write(t, root, ".ket/decisions/ADR-001.md", "# ADR-001\n")
	testgit.Write(t, root, adr, `{
		"schema_version": 2, "decision_id": "ADR-001", "document": "ADR-001.md",
		"status": "accepted", "decision_kind": "product", "provenance": "oral_recorded",
		"source_questions": ["Q-001"],
		"capabilities": ["points"], "contracts": [], "review_evidence": [], "supersedes": []
	}`)
	writeQuestion(t, root, "Q-001", "# Q-001\n", `{
		"schema_version": 2, "question_id": "Q-001", "document": "Q-001.md",
		"capability": "points", "status": "open", "raised_by": "@a", "raised_on": "2026-11-20", "owner": "@b"
	}`)
	r, _ := run(t, root, 1, "validate", "--json")
	expectDiagnostic(t, r, "KET_DECISION_EVIDENCE_MISSING")

	editJSON(t, root, ".ket/questions/Q-001.meta.json", func(q map[string]any) {
		q["status"] = "answered"
		q["answer"] = map[string]string{
			"summary": "confirmed", "answered_by": "@pm", "answered_on": "2026-11-21",
			"channel": "oral", "recorded_by": "@b", "trace_ref": "note/1",
		}
		q["written_back_to"] = []map[string]string{{"path": "decisions/ADR-001.md"}}
	})
	r, _ = run(t, root, 0, "validate", "--json")
	if got := findCheck(t, r, "decisions"); got != "PASS" {
		t.Fatalf("answered oral evidence should pass: %+v", r.Diagnostics)
	}

	editJSON(t, root, adr, func(a map[string]any) {
		a["source_questions"] = []string{"Q-999"}
	})
	r, _ = run(t, root, 1, "validate", "--json")
	expectDiagnostic(t, r, "KET_QUESTION_NOT_FOUND")
}

func TestRuleScenarioQuestionCrossChecks(t *testing.T) {
	t.Parallel()
	root := setupV2QuestionsProject(t)
	const dir = "references/points/"
	testgit.Write(t, root, ".ket/"+dir+"index.md", "# Points rules\n")

	testgit.Write(t, root, ".ket/references/points/rules-open.md", "# Rules\n")
	testgit.Write(t, root, ".ket/references/points/rules-open.meta.json", `{
  "schema_version": 2, "document": "rules-open.md", "capability": "points",
  "owners": ["@alice"], "status": "draft", "provenance": "written",
  "dimensions": {"d": ["a"]},
  "scenarios": [{"id": "s1", "status": "open", "when": {"d": "a"}, "question_id": "Q-404"}]
}`)

	writeQuestion(t, root, "Q-001", "# Q-001\n", `{
  "schema_version": 2, "question_id": "Q-001", "document": "Q-001.md",
  "capability": "points", "status": "dropped", "raised_by": "@a", "raised_on": "2026-11-20", "owner": "@b",
  "dropped_reason": "No longer relevant."
}`)
	testgit.Write(t, root, ".ket/references/points/rules-dropped.md", "# Rules\n")
	testgit.Write(t, root, ".ket/references/points/rules-dropped.meta.json", `{
  "schema_version": 2, "document": "rules-dropped.md", "capability": "points",
  "owners": ["@alice"], "status": "draft", "provenance": "written",
  "dimensions": {"d": ["a"]},
  "scenarios": [{"id": "s1", "status": "open", "when": {"d": "a"}, "question_id": "Q-001"}]
}`)

	testgit.Write(t, root, ".ket/references/points/rules-scenario.md", "# Rules\n")
	testgit.Write(t, root, ".ket/references/points/rules-scenario.meta.json", `{
  "schema_version": 2, "document": "rules-scenario.md", "capability": "points",
  "owners": ["@alice"], "status": "recorded", "provenance": "written",
  "sources": [{"type": "doc", "ref": "docs/prd.md"}],
  "dimensions": {"d": ["a"]},
  "scenarios": [{"id": "s1", "status": "defined", "when": {"d": "a"}, "sources": [{"type": "question", "ref": "Q-404"}]}]
}`)

	testgit.Write(t, root, ".ket/references/points/rules-source.md", "# Rules\n")
	testgit.Write(t, root, ".ket/references/points/rules-source.meta.json", `{
  "schema_version": 2, "document": "rules-source.md", "capability": "points",
  "owners": ["@alice"], "status": "recorded", "provenance": "oral_recorded",
  "sources": [{"type": "question", "ref": "Q-404"}]
}`)

	r, _ := run(t, root, 1, "validate", "--json")
	expectFileDiagnostic(t, r, dir+"rules-open.meta.json", "KET_QUESTION_NOT_FOUND")
	expectFileDiagnostic(t, r, dir+"rules-dropped.meta.json", "KET_RULE_INVALID")
	expectFileDiagnostic(t, r, dir+"rules-scenario.meta.json", "KET_QUESTION_NOT_FOUND")
	expectFileDiagnostic(t, r, dir+"rules-source.meta.json", "KET_QUESTION_NOT_FOUND")
}

func TestTaskRelatedQuestionsAndClosureRules(t *testing.T) {
	t.Parallel()
	root := setupV2QuestionsProject(t)
	const task = "002-t1"
	const iteration = ".ket/iterations/" + task + "/iteration.json"
	const question = ".ket/questions/Q-001.meta.json"
	const rule = "references/points/rules.md"
	const decision = "decisions/ADR-001.md"
	run(t, root, 0, "task", "init", task, "--json")
	oldSHA := commit(t, root, "before knowledge was recorded")
	testgit.Write(t, root, ".ket/references/points/index.md", "[Rules](rules.md)\n")
	testgit.Write(t, root, ".ket/"+rule, "# Points rules\n")
	testgit.Write(t, root, ".ket/references/points/rules.meta.json", `{
		"schema_version": 2, "document": "rules.md", "capability": "points",
		"owners": ["@alice"], "status": "recorded", "provenance": "written",
		"sources": [{"type": "doc", "ref": "docs/prd.md"}]
	}`)
	testgit.Write(t, root, ".ket/"+decision, "# ADR-001\n")
	testgit.Write(t, root, ".ket/decisions/ADR-001.meta.json", `{
		"schema_version": 2, "decision_id": "ADR-001", "document": "ADR-001.md",
		"status": "accepted", "decision_kind": "technical", "provenance": "written",
		"capabilities": ["points"], "contracts": [], "review_evidence": [], "supersedes": []
	}`)
	writeQuestion(t, root, "Q-001", "# Q-001\n", `{
		"schema_version": 2, "question_id": "Q-001", "document": "Q-001.md",
		"capability": "points", "status": "open", "raised_by": "@a", "raised_on": "2026-11-20", "owner": "@b"
	}`)
	sha := commit(t, root, "available knowledge and an open question")
	args := []string{"validate", "--task", task, "--json"}
	r, _ := run(t, root, 0, args...)
	if got := findCheck(t, r, "tasks"); got != "PASS" {
		t.Fatalf("initial task should pass: %+v", r.Diagnostics)
	}

	editJSON(t, root, iteration, func(rec map[string]any) {
		rec["related_questions"] = []string{"Q-999"}
	})
	r, _ = run(t, root, 1, args...)
	expectDiagnostic(t, r, "KET_QUESTION_NOT_FOUND")

	setClosure := func(closure map[string]any) {
		t.Helper()
		editJSON(t, root, iteration, func(rec map[string]any) {
			rec["related_questions"] = []string{"Q-001"}
			rec["status"] = "closed"
			rec["closure"] = closure
		})
	}
	deferred := map[string]any{
		"issue_ref": "ISSUE-123", "owner": "@bob",
		"target":       map[string]string{"type": "milestone", "value": "M2"},
		"question_ids": []string{"Q-001"},
	}
	closure := map[string]any{
		"disposition": "deferred", "summary": "Follow up next milestone.", "deferred": deferred,
	}
	setClosure(closure)
	run(t, root, 0, args...)
	deferred["question_ids"] = []string{"Q-999"}
	setClosure(closure)
	r, _ = run(t, root, 1, args...)
	expectDiagnostic(t, r, "KET_QUESTION_NOT_FOUND")

	update := func(path, rev string) {
		t.Helper()
		setClosure(map[string]any{
			"disposition": "updated", "summary": "Recorded the decision.",
			"knowledge_refs": []map[string]string{{"path": path, "knowledge_revision": rev}},
		})
		r, _ := run(t, root, 1, args...)
		expectDiagnostic(t, r, "KET_TASK_CLOSURE_INVALID")
	}
	update(rule, sha) // Still open.

	editJSON(t, root, question, func(q map[string]any) {
		q["status"] = "answered"
		q["answer"] = map[string]string{
			"summary": "Confirmed.", "answered_by": "@pm", "answered_on": "2026-11-21",
			"channel": "chat", "recorded_by": "@b", "trace_ref": "c/1",
		}
	})
	update(rule, sha) // Answered without writeback.

	noUpdate := map[string]any{"disposition": "no_update_needed", "summary": "Existing rules cover the decision."}
	setClosure(noUpdate)
	r, _ = run(t, root, 1, args...)
	expectDiagnostic(t, r, "KET_TASK_CLOSURE_INVALID")

	editJSON(t, root, question, func(q map[string]any) {
		q["written_back_to"] = []map[string]string{{"path": rule}}
	})
	run(t, root, 0, args...)

	update(decision, sha) // The closure references a different document.
	update(rule, oldSHA)  // The referenced commit predates the rule.

	noUpdate["summary"] = "   "
	setClosure(noUpdate)
	r, _ = run(t, root, 1, args...)
	expectDiagnostic(t, r, "KET_TASK_CLOSURE_INVALID")
}

func TestValidateAsOfDueDateBoundariesAndScopes(t *testing.T) {
	t.Parallel()
	root := setupV2QuestionsProject(t)
	run(t, root, 0, "task", "init", "002-t1", "--json")

	// Q-001: open, due 2026-11-28.
	writeQuestion(t, root, "Q-001", "# Q-001\n", `{
  "schema_version": 2, "question_id": "Q-001", "document": "Q-001.md",
  "capability": "points", "status": "open", "raised_by": "@a", "raised_on": "2026-11-20", "owner": "@b",
  "due": "2026-11-28", "source_task": "002-t1"
}`)
	// Q-002: answered, due 2026-11-25 (must NOT be flagged overdue even when as-of > due).
	testgit.Write(t, root, ".ket/references/points/index.md", "[Rules](rules.md)\n")
	testgit.Write(t, root, ".ket/references/points/rules.md", "# Rules\n")
	testgit.Write(t, root, ".ket/references/points/rules.meta.json", `{
  "schema_version": 2, "document": "rules.md", "capability": "points",
  "owners": ["@alice"], "status": "recorded", "provenance": "written",
  "sources": [{"type": "doc", "ref": "docs/prd.md"}]
}`)
	writeQuestion(t, root, "Q-002", "# Q-002\n", `{
  "schema_version": 2, "question_id": "Q-002", "document": "Q-002.md",
  "capability": "points", "status": "answered", "raised_by": "@a", "raised_on": "2026-11-20", "owner": "@b",
  "due": "2026-11-25",
  "answer": {"summary": "done", "answered_by": "@pm", "answered_on": "2026-11-22", "channel": "chat", "recorded_by": "@b", "trace_ref": "c/1"},
  "written_back_to": [{"path": "references/points/rules.md"}]
}`)
	// Q-003: dropped, due 2026-11-25 (must NOT be flagged overdue).
	writeQuestion(t, root, "Q-003", "# Q-003\n", `{
  "schema_version": 2, "question_id": "Q-003", "document": "Q-003.md",
  "capability": "points", "status": "dropped", "raised_by": "@a", "raised_on": "2026-11-20", "owner": "@b",
  "due": "2026-11-25", "dropped_reason": "Cancelled."
}`)
	sha := commit(t, root, "questions with due dates")

	// 1. Omitting --as-of in baseline mode -> NOT_RUN (deterministic, no wall clock);
	// omitting --as-of in worktree mode -> defaults to local today and flags past-due open Q-001.
	rBase, _ := run(t, root, 0, "validate", "--scope", "baseline", "--json")
	if got := findCheck(t, rBase, "question_due_dates"); got != "NOT_RUN" {
		t.Fatalf("baseline without --as-of: question_due_dates = %q, want NOT_RUN", got)
	}
	if hasDiagnostic(rBase, "KET_QUESTION_OVERDUE") {
		t.Fatalf("unexpected overdue diagnostic in baseline without --as-of: %+v", rBase.Diagnostics)
	}
	if _, hasAsOf := rBase.Result["as_of"]; hasAsOf {
		t.Fatalf("baseline without --as-of must not record wall-clock as_of: %#v", rBase.Result)
	}
	r, _ := run(t, root, 0, "validate", "--json")
	if got := findCheck(t, r, "question_due_dates"); got != "NEEDS_REVIEW" {
		t.Fatalf("worktree without --as-of: question_due_dates = %q, want NEEDS_REVIEW for overdue Q-001", got)
	}
	resultField(t, r, "as_of_source", "local_today")
	if !hasDiagnostic(r, "KET_QUESTION_OVERDUE") {
		t.Fatalf("expected KET_QUESTION_OVERDUE in worktree default due-date check: %+v", r.Diagnostics)
	}

	// 2. Day before due (2026-11-27) -> PASS, no overdue.
	r, _ = run(t, root, 0, "validate", "--as-of", "2026-11-27", "--json")
	if got := findCheck(t, r, "question_due_dates"); got != "PASS" {
		t.Fatalf("day before due: question_due_dates = %q, want PASS", got)
	}
	if hasDiagnostic(r, "KET_QUESTION_OVERDUE") {
		t.Fatalf("unexpected overdue day before due: %+v", r.Diagnostics)
	}

	// 3. Exact due date (2026-11-28) -> PASS (still actionable on due date).
	r, _ = run(t, root, 0, "validate", "--as-of", "2026-11-28", "--json")
	if got := findCheck(t, r, "question_due_dates"); got != "PASS" {
		t.Fatalf("on due date: question_due_dates = %q, want PASS", got)
	}
	if hasDiagnostic(r, "KET_QUESTION_OVERDUE") {
		t.Fatalf("unexpected overdue on due date: %+v", r.Diagnostics)
	}

	// 4. Day after due (2026-11-29) -> NEEDS_REVIEW + REVIEW_REQUIRED KET_QUESTION_OVERDUE (only Q-001).
	for _, scopeArgs := range [][]string{
		{"validate", "--as-of", "2026-11-29", "--json"},
		{"validate", "--scope", "baseline", "--knowledge-rev", sha, "--as-of", "2026-11-29", "--json"},
		{"validate", "--task", "002-t1", "--as-of", "2026-11-29", "--json"},
	} {
		r, _ = run(t, root, 0, scopeArgs...)
		if got := findCheck(t, r, "question_due_dates"); got != "NEEDS_REVIEW" {
			t.Fatalf("%v: question_due_dates = %q, want NEEDS_REVIEW", scopeArgs, got)
		}
		var overdue []v2.Diagnostic
		for _, d := range r.Diagnostics {
			if d.Code == "KET_QUESTION_OVERDUE" {
				overdue = append(overdue, d)
			}
		}
		if len(overdue) != 1 || overdue[0].Severity != "REVIEW_REQUIRED" || !strings.Contains(overdue[0].File, "Q-001.meta.json") {
			t.Fatalf("%v: unexpected overdue diagnostics: %+v", scopeArgs, overdue)
		}
	}

	// 5. Worktree changes do not leak into baseline --as-of evaluation.
	writeQuestion(t, root, "Q-001", "# Q-001\n", `{
  "schema_version": 2, "question_id": "Q-001", "document": "Q-001.md",
  "capability": "points", "status": "dropped", "raised_by": "@a", "raised_on": "2026-11-20", "owner": "@b",
  "due": "2026-11-28", "source_task": "002-t1", "dropped_reason": "Dropped in worktree."
}`)
	r, _ = run(t, root, 0, "validate", "--as-of", "2026-11-29", "--json")
	if got := findCheck(t, r, "question_due_dates"); got != "PASS" {
		t.Fatalf("worktree after drop: question_due_dates = %q, want PASS", got)
	}
	r, _ = run(t, root, 0, "validate", "--scope", "baseline", "--knowledge-rev", sha, "--as-of", "2026-11-29", "--json")
	if got := findCheck(t, r, "question_due_dates"); got != "NEEDS_REVIEW" {
		t.Fatalf("baseline still open: question_due_dates = %q, want NEEDS_REVIEW", got)
	}

	// 6. Invalid --as-of inputs -> exit 2 KET_INPUT_REQUIRED.
	for _, bad := range []string{"2026-11-9", "2026-02-30", "not-a-date", ""} {
		r, _ = run(t, root, 2, "validate", "--as-of", bad, "--json")
		expectDiagnostic(t, r, "KET_INPUT_REQUIRED")
	}
}
