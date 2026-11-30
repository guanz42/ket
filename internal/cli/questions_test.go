package cli

import (
	"slices"
	"strings"
	"testing"

	"ket/internal/testgit"
	"ket/schemas/v1"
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
	testgit.Write(t, root, "knowledge/questions/"+qid+".md", body)
	testgit.Write(t, root, "knowledge/questions/"+qid+".meta.json", metaJSON)
}

func diagnosticByCode(r v1.Response, code string) (v1.Diagnostic, bool) {
	for _, d := range r.Diagnostics {
		if d.Code == code {
			return d, true
		}
	}
	return v1.Diagnostic{}, false
}

func TestQuestionLifecycleOpenAnsweredWritebackAndClosure(t *testing.T) {
	root := setupV2QuestionsProject(t)
	run(t, root, 0, "task", "init", "short-month-points", "--json")

	// 1. Open question linked to task and rule open scenario.
	writeQuestion(t, root, "Q-001", "# Q-001: Short month accrual day\n\nPending PM answer.\n", `{
  "schema_version": 1,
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
  "source_task": "short-month-points",
  "interim_assumption": "Use last calendar day of the month."
}`)
	testgit.Write(t, root, "knowledge/references/points/index.md", "[Rules](rules.md)\n")
	testgit.Write(t, root, "knowledge/references/points/rules.md", "# Points Rules\n\nPending Q-001.\n")
	testgit.Write(t, root, "knowledge/references/points/rules.meta.json", `{
  "schema_version": 1,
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
	editJSON(t, root, "knowledge/iterations/short-month-points/iteration.json", func(rec map[string]any) {
		rec["related_capabilities"] = []string{"points"}
		rec["related_questions"] = []string{"Q-001"}
		rec["knowledge_refs"] = []string{"knowledge/questions/Q-001.md"}
	})

	r, _ := run(t, root, 0, "validate", "--json")
	if got := findCheck(t, r, "questions"); got != "PASS" {
		t.Fatalf("questions = %q, want PASS; diagnostics: %+v", got, r.Diagnostics)
	}
	if got := findCheck(t, r, "question_due_dates"); got != "NOT_RUN" {
		t.Fatalf("question_due_dates = %q, want NOT_RUN without --as-of", got)
	}

	// 2. Question answered orally without trace_ref and without written_back_to -> WARNING + REVIEW_REQUIRED (exit 0).
	// Rule open scenario referencing answered Q-001 is still allowed during pending writeback.
	writeQuestion(t, root, "Q-001", "# Q-001: Short month accrual day\n\nAnswered in standup.\n", `{
  "schema_version": 1,
  "question_id": "Q-001",
  "document": "Q-001.md",
  "capability": "points",
  "status": "answered",
  "raised_by": "@alice",
  "raised_on": "2026-11-20",
  "owner": "@bob",
  "source_task": "short-month-points",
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
	testgit.Write(t, root, "knowledge/references/points/rules.md", "# Points Rules\n\n## short-month-accrual\n\nAccrue on last calendar day.\n")
	testgit.Write(t, root, "knowledge/references/points/rules.meta.json", `{
  "schema_version": 1,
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
	testgit.Write(t, root, "knowledge/decisions/ADR-001.md", "# ADR-001: Short month accrual\n\nRecorded from Q-001.\n")
	testgit.Write(t, root, "knowledge/decisions/ADR-001.meta.json", `{
  "schema_version": 1,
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
  "schema_version": 1,
  "question_id": "Q-001",
  "document": "Q-001.md",
  "capability": "points",
  "status": "answered",
  "raised_by": "@alice",
  "raised_on": "2026-11-20",
  "owner": "@bob",
  "source_task": "short-month-points",
  "answer": {
    "summary": "Accrue on the last calendar day of the month.",
    "answered_by": "@pm-carol",
    "answered_on": "2026-11-25",
    "channel": "oral",
    "recorded_by": "@bob",
    "trace_ref": "standup/2026-11-25"
  },
  "written_back_to": [
    {"path": "knowledge/references/points/rules.md", "anchor": "short-month-accrual"},
    {"path": "knowledge/decisions/ADR-001.md"}
  ]
}`)
	writeQuestion(t, root, "Q-002", "# Q-002: Dropped question\n\nNo longer needed.\n", `{
  "schema_version": 1,
  "question_id": "Q-002",
  "document": "Q-002.md",
  "capability": "points",
  "status": "dropped",
  "raised_by": "@alice",
  "raised_on": "2026-11-20",
  "owner": "@bob",
  "source_task": "short-month-points",
  "dropped_reason": "Out of scope for this release."
}`)
	writebackSHA := commit(t, root, "write back Q-001 to rule and ADR")

	editJSON(t, root, "knowledge/iterations/short-month-points/iteration.json", func(rec map[string]any) {
		rec["related_questions"] = []string{"Q-001", "Q-002"}
		rec["status"] = "closed"
		rec["closure"] = map[string]any{
			"disposition": "updated",
			"summary":     "Recorded short-month accrual decision in rule and ADR-001.",
			"knowledge_refs": []map[string]string{
				{"knowledge_revision": writebackSHA, "path": "knowledge/references/points/rules.md"},
				{"knowledge_revision": writebackSHA, "path": "knowledge/decisions/ADR-001.md"},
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
	errorCases := []struct {
		name  string
		setup func(t *testing.T, root string)
	}{
		{
			name: "missing markdown pair",
			setup: func(t *testing.T, root string) {
				testgit.Write(t, root, "knowledge/questions/Q-001.meta.json", `{
  "schema_version": 1, "question_id": "Q-001", "document": "Q-001.md",
  "capability": "points", "status": "open", "raised_by": "@a", "raised_on": "2026-11-20", "owner": "@b"
}`)
			},
		},
		{
			name: "missing metadata pair",
			setup: func(t *testing.T, root string) {
				testgit.Write(t, root, "knowledge/questions/Q-001.md", "# Orphan question\n")
			},
		},
		{
			name: "question_id filename mismatch",
			setup: func(t *testing.T, root string) {
				writeQuestion(t, root, "Q-001", "# Q-002\n", `{
  "schema_version": 1, "question_id": "Q-002", "document": "Q-001.md",
  "capability": "points", "status": "open", "raised_by": "@a", "raised_on": "2026-11-20", "owner": "@b"
}`)
			},
		},
		{
			name: "duplicate question_id across files",
			setup: func(t *testing.T, root string) {
				writeQuestion(t, root, "Q-001", "# Q-001\n", `{
  "schema_version": 1, "question_id": "Q-001", "document": "Q-001.md",
  "capability": "points", "status": "open", "raised_by": "@a", "raised_on": "2026-11-20", "owner": "@b"
}`)
				testgit.Write(t, root, "knowledge/questions/sub/Q-001.md", "# Duplicate\n")
				testgit.Write(t, root, "knowledge/questions/sub/Q-001.meta.json", `{
  "schema_version": 1, "question_id": "Q-001", "document": "Q-001.md",
  "capability": "points", "status": "open", "raised_by": "@a", "raised_on": "2026-11-20", "owner": "@b"
}`)
			},
		},
		{
			name: "open question with answer forbidden",
			setup: func(t *testing.T, root string) {
				writeQuestion(t, root, "Q-001", "# Q-001\n", `{
  "schema_version": 1, "question_id": "Q-001", "document": "Q-001.md",
  "capability": "points", "status": "open", "raised_by": "@a", "raised_on": "2026-11-20", "owner": "@b",
  "answer": {"summary": "nope", "answered_by": "@pm", "answered_on": "2026-11-21", "channel": "oral", "recorded_by": "@b"}
}`)
			},
		},
		{
			name: "dropped without dropped_reason",
			setup: func(t *testing.T, root string) {
				writeQuestion(t, root, "Q-001", "# Q-001\n", `{
  "schema_version": 1, "question_id": "Q-001", "document": "Q-001.md",
  "capability": "points", "status": "dropped", "raised_by": "@a", "raised_on": "2026-11-20", "owner": "@b"
}`)
			},
		},
		{
			name: "dropped with blank dropped_reason",
			setup: func(t *testing.T, root string) {
				writeQuestion(t, root, "Q-001", "# Q-001\n", `{
  "schema_version": 1, "question_id": "Q-001", "document": "Q-001.md",
  "capability": "points", "status": "dropped", "raised_by": "@a", "raised_on": "2026-11-20", "owner": "@b",
  "dropped_reason": "   "
}`)
			},
		},
		{
			name: "answered without answer object",
			setup: func(t *testing.T, root string) {
				writeQuestion(t, root, "Q-001", "# Q-001\n", `{
  "schema_version": 1, "question_id": "Q-001", "document": "Q-001.md",
  "capability": "points", "status": "answered", "raised_by": "@a", "raised_on": "2026-11-20", "owner": "@b"
}`)
			},
		},
		{
			name: "invalid calendar raised_on",
			setup: func(t *testing.T, root string) {
				writeQuestion(t, root, "Q-001", "# Q-001\n", `{
  "schema_version": 1, "question_id": "Q-001", "document": "Q-001.md",
  "capability": "points", "status": "open", "raised_by": "@a", "raised_on": "2026-02-30", "owner": "@b"
}`)
			},
		},
		{
			name: "invalid calendar due",
			setup: func(t *testing.T, root string) {
				writeQuestion(t, root, "Q-001", "# Q-001\n", `{
  "schema_version": 1, "question_id": "Q-001", "document": "Q-001.md",
  "capability": "points", "status": "open", "raised_by": "@a", "raised_on": "2026-11-20", "owner": "@b",
  "due": "2026-02-30"
}`)
			},
		},
		{
			name: "invalid calendar answered_on",
			setup: func(t *testing.T, root string) {
				writeQuestion(t, root, "Q-001", "# Q-001\n", `{
  "schema_version": 1, "question_id": "Q-001", "document": "Q-001.md",
  "capability": "points", "status": "answered", "raised_by": "@a", "raised_on": "2026-11-20", "owner": "@b",
  "answer": {"summary": "ok", "answered_by": "@pm", "answered_on": "2026-02-30", "channel": "chat", "recorded_by": "@b"}
}`)
			},
		},
		{
			name: "unregistered impact_repositories",
			setup: func(t *testing.T, root string) {
				writeQuestion(t, root, "Q-001", "# Q-001\n", `{
  "schema_version": 1, "question_id": "Q-001", "document": "Q-001.md",
  "capability": "points", "status": "open", "raised_by": "@a", "raised_on": "2026-11-20", "owner": "@b",
  "impact_repositories": ["unknown-repo"]
}`)
			},
		},
		{
			name: "written_back_to nonexistent file",
			setup: func(t *testing.T, root string) {
				writeQuestion(t, root, "Q-001", "# Q-001\n", `{
  "schema_version": 1, "question_id": "Q-001", "document": "Q-001.md",
  "capability": "points", "status": "answered", "raised_by": "@a", "raised_on": "2026-11-20", "owner": "@b",
  "answer": {"summary": "ok", "answered_by": "@pm", "answered_on": "2026-11-21", "channel": "chat", "recorded_by": "@b", "trace_ref": "chat/1"},
  "written_back_to": [{"path": "knowledge/references/points/rules.md"}]
}`)
			},
		},
		{
			name: "written_back_to non-rule non-ADR file",
			setup: func(t *testing.T, root string) {
				testgit.Write(t, root, "knowledge/references/points/index.md", "[Guide](guide.md)\n")
				testgit.Write(t, root, "knowledge/references/points/guide.md", "# Just a guide\n")
				writeQuestion(t, root, "Q-001", "# Q-001\n", `{
  "schema_version": 1, "question_id": "Q-001", "document": "Q-001.md",
  "capability": "points", "status": "answered", "raised_by": "@a", "raised_on": "2026-11-20", "owner": "@b",
  "answer": {"summary": "ok", "answered_by": "@pm", "answered_on": "2026-11-21", "channel": "chat", "recorded_by": "@b", "trace_ref": "chat/1"},
  "written_back_to": [{"path": "knowledge/references/points/guide.md"}]
}`)
			},
		},
		{
			name: "written_back_to historical archive file",
			setup: func(t *testing.T, root string) {
				testgit.Write(t, root, "knowledge/archive/old.md", "# Old\n")
				writeQuestion(t, root, "Q-001", "# Q-001\n", `{
  "schema_version": 1, "question_id": "Q-001", "document": "Q-001.md",
  "capability": "points", "status": "answered", "raised_by": "@a", "raised_on": "2026-11-20", "owner": "@b",
  "answer": {"summary": "ok", "answered_by": "@pm", "answered_on": "2026-11-21", "channel": "chat", "recorded_by": "@b", "trace_ref": "chat/1"},
  "written_back_to": [{"path": "knowledge/archive/old.md"}]
}`)
			},
		},
	}

	for _, tc := range errorCases {
		t.Run("error/"+tc.name, func(t *testing.T) {
			root := setupV2QuestionsProject(t)
			tc.setup(t, root)
			r, _ := run(t, root, 1, "validate", "--json")
			if !slices.ContainsFunc(r.Diagnostics, func(d v1.Diagnostic) bool { return d.Severity == "ERROR" }) {
				t.Fatalf("expected ERROR diagnostic for %s, got %+v", tc.name, r.Diagnostics)
			}
		})
	}

	t.Run("missing explicit source_task and undeclared capability emit REVIEW_REQUIRED", func(t *testing.T) {
		root := setupV2QuestionsProject(t)
		writeQuestion(t, root, "Q-001", "# Q-001\n", `{
  "schema_version": 1, "question_id": "Q-001", "document": "Q-001.md",
  "capability": "undeclared-cap", "status": "open", "raised_by": "@a", "raised_on": "2026-11-20", "owner": "@b",
  "source_task": "ghost-task"
}`)
		r, _ := run(t, root, 0, "validate", "--json")
		if got := findCheck(t, r, "questions"); got != "NEEDS_REVIEW" {
			t.Fatalf("questions = %q, want NEEDS_REVIEW", got)
		}
		if d, ok := diagnosticByCode(r, "KET_QUESTION_SOURCE_TASK_MISSING"); !ok || d.Severity != "REVIEW_REQUIRED" {
			t.Fatalf("expected REVIEW_REQUIRED KET_QUESTION_SOURCE_TASK_MISSING, got %+v", r.Diagnostics)
		}
		if d, ok := diagnosticByCode(r, "KET_CAPABILITY_UNDECLARED"); !ok || d.Severity != "REVIEW_REQUIRED" {
			t.Fatalf("expected REVIEW_REQUIRED KET_CAPABILITY_UNDECLARED, got %+v", r.Diagnostics)
		}
	})
}

func TestADRV2ValidationAndCrossChecks(t *testing.T) {
	t.Run("v1 historical non-numeric ADR remains valid", func(t *testing.T) {
		root := setupV2QuestionsProject(t)
		testgit.Write(t, root, "knowledge/decisions/legacy-auth.md", "# Legacy Auth\n")
		testgit.Write(t, root, "knowledge/decisions/legacy-auth.meta.json", `{
  "schema_version": 1, "decision_id": "legacy-auth", "document": "legacy-auth.md",
  "status": "accepted", "capabilities": ["points"], "contracts": [], "review_evidence": [], "supersedes": []
}`)
		r, _ := run(t, root, 0, "validate", "--json")
		if slices.ContainsFunc(r.Diagnostics, func(d v1.Diagnostic) bool { return d.Severity == "ERROR" }) {
			t.Fatalf("unexpected ERROR on v1 ADR: %+v", r.Diagnostics)
		}
	})

	t.Run("oral product ADR with empty review_evidence and answered source_question is valid", func(t *testing.T) {
		root := setupV2QuestionsProject(t)
		testgit.Write(t, root, "knowledge/decisions/ADR-001.md", "# ADR-001\n")
		testgit.Write(t, root, "knowledge/decisions/ADR-001.meta.json", `{
  "schema_version": 1, "decision_id": "ADR-001", "document": "ADR-001.md",
  "status": "accepted", "decision_kind": "product", "provenance": "oral_recorded",
  "source_questions": ["Q-001"],
  "capabilities": ["points"], "contracts": [], "review_evidence": [], "supersedes": []
}`)
		writeQuestion(t, root, "Q-001", "# Q-001\n", `{
  "schema_version": 1, "question_id": "Q-001", "document": "Q-001.md",
  "capability": "points", "status": "answered", "raised_by": "@a", "raised_on": "2026-11-20", "owner": "@b",
  "answer": {"summary": "confirmed", "answered_by": "@pm", "answered_on": "2026-11-21", "channel": "oral", "recorded_by": "@b", "trace_ref": "note/1"},
  "written_back_to": [{"path": "knowledge/decisions/ADR-001.md"}]
}`)
		r, _ := run(t, root, 0, "validate", "--json")
		if slices.ContainsFunc(r.Diagnostics, func(d v1.Diagnostic) bool { return d.Severity == "ERROR" }) {
			t.Fatalf("unexpected ERROR on oral product ADR: %+v", r.Diagnostics)
		}
	})

	t.Run("oral product ADR with empty review_evidence and no source_questions fails", func(t *testing.T) {
		root := setupV2QuestionsProject(t)
		testgit.Write(t, root, "knowledge/decisions/ADR-001.md", "# ADR-001\n")
		testgit.Write(t, root, "knowledge/decisions/ADR-001.meta.json", `{
  "schema_version": 1, "decision_id": "ADR-001", "document": "ADR-001.md",
  "status": "accepted", "decision_kind": "product", "provenance": "oral_recorded",
  "capabilities": ["points"], "contracts": [], "review_evidence": [], "supersedes": []
}`)
		r, _ := run(t, root, 1, "validate", "--json")
		expectDiagnostic(t, r, "KET_DECISION_EVIDENCE_MISSING")
	})

	t.Run("oral product ADR with empty review_evidence and only open source_question fails", func(t *testing.T) {
		root := setupV2QuestionsProject(t)
		writeQuestion(t, root, "Q-001", "# Q-001\n", `{
  "schema_version": 1, "question_id": "Q-001", "document": "Q-001.md",
  "capability": "points", "status": "open", "raised_by": "@a", "raised_on": "2026-11-20", "owner": "@b"
}`)
		testgit.Write(t, root, "knowledge/decisions/ADR-001.md", "# ADR-001\n")
		testgit.Write(t, root, "knowledge/decisions/ADR-001.meta.json", `{
  "schema_version": 1, "decision_id": "ADR-001", "document": "ADR-001.md",
  "status": "accepted", "decision_kind": "product", "provenance": "oral_recorded",
  "source_questions": ["Q-001"],
  "capabilities": ["points"], "contracts": [], "review_evidence": [], "supersedes": []
}`)
		r, _ := run(t, root, 1, "validate", "--json")
		expectDiagnostic(t, r, "KET_DECISION_EVIDENCE_MISSING")
	})

	t.Run("ADR referencing missing source_question fails", func(t *testing.T) {
		root := setupV2QuestionsProject(t)
		testgit.Write(t, root, "knowledge/decisions/ADR-001.md", "# ADR-001\n")
		testgit.Write(t, root, "knowledge/decisions/ADR-001.meta.json", `{
  "schema_version": 1, "decision_id": "ADR-001", "document": "ADR-001.md",
  "status": "accepted", "decision_kind": "technical", "provenance": "written",
  "source_questions": ["Q-999"],
  "capabilities": ["points"], "contracts": [],
  "review_evidence": [{"system": "git-pr", "reference": "PR-1"}], "supersedes": []
}`)
		r, _ := run(t, root, 1, "validate", "--json")
		expectDiagnostic(t, r, "KET_QUESTION_NOT_FOUND")
	})

	t.Run("accepted product ADR without provenance fails while v1 technical ADR passes", func(t *testing.T) {
		root := setupV2QuestionsProject(t)
		testgit.Write(t, root, "knowledge/decisions/ADR-001.md", "# ADR-001\n")
		testgit.Write(t, root, "knowledge/decisions/ADR-001.meta.json", `{
  "schema_version": 1, "decision_id": "ADR-001", "document": "ADR-001.md",
  "status": "accepted", "decision_kind": "product",
  "capabilities": ["points"], "contracts": [],
  "review_evidence": [{"system": "git-pr", "reference": "PR-1"}], "supersedes": []
}`)
		r, _ := run(t, root, 1, "validate", "--json")
		expectDiagnostic(t, r, "KET_DECISION_EVIDENCE_MISSING")

		// v1 technical ADR without provenance remains valid.
		testgit.Write(t, root, "knowledge/decisions/ADR-001.meta.json", `{
  "schema_version": 1, "decision_id": "ADR-001", "document": "ADR-001.md",
  "status": "accepted",
  "capabilities": ["points"], "contracts": [],
  "review_evidence": [{"system": "git-pr", "reference": "PR-1"}], "supersedes": []
}`)
		r2, _ := run(t, root, 0, "validate", "--json")
		if slices.ContainsFunc(r2.Diagnostics, func(d v1.Diagnostic) bool { return d.Severity == "ERROR" }) {
			t.Fatalf("unexpected ERROR on v1 technical ADR without provenance: %+v", r2.Diagnostics)
		}
	})
}

func TestRuleScenarioQuestionCrossChecks(t *testing.T) {
	t.Run("open scenario missing Q-ID fails", func(t *testing.T) {
		root := setupV2QuestionsProject(t)
		testgit.Write(t, root, "knowledge/references/points/index.md", "[Rules](rules.md)\n")
		testgit.Write(t, root, "knowledge/references/points/rules.md", "# Rules\n")
		testgit.Write(t, root, "knowledge/references/points/rules.meta.json", `{
  "schema_version": 1, "document": "rules.md", "capability": "points",
  "owners": ["@alice"], "status": "draft", "provenance": "written",
  "dimensions": {"d": ["a"]},
  "scenarios": [{"id": "s1", "status": "open", "when": {"d": "a"}, "question_id": "Q-404"}]
}`)
		r, _ := run(t, root, 1, "validate", "--json")
		expectDiagnostic(t, r, "KET_QUESTION_NOT_FOUND")
	})

	t.Run("open scenario referencing dropped Q-ID fails", func(t *testing.T) {
		root := setupV2QuestionsProject(t)
		writeQuestion(t, root, "Q-001", "# Q-001\n", `{
  "schema_version": 1, "question_id": "Q-001", "document": "Q-001.md",
  "capability": "points", "status": "dropped", "raised_by": "@a", "raised_on": "2026-11-20", "owner": "@b",
  "dropped_reason": "No longer relevant."
}`)
		testgit.Write(t, root, "knowledge/references/points/index.md", "[Rules](rules.md)\n")
		testgit.Write(t, root, "knowledge/references/points/rules.md", "# Rules\n")
		testgit.Write(t, root, "knowledge/references/points/rules.meta.json", `{
  "schema_version": 1, "document": "rules.md", "capability": "points",
  "owners": ["@alice"], "status": "draft", "provenance": "written",
  "dimensions": {"d": ["a"]},
  "scenarios": [{"id": "s1", "status": "open", "when": {"d": "a"}, "question_id": "Q-001"}]
}`)
		r, _ := run(t, root, 1, "validate", "--json")
		expectDiagnostic(t, r, "KET_RULE_INVALID")
	})

	t.Run("defined scenario question source missing Q-ID fails", func(t *testing.T) {
		root := setupV2QuestionsProject(t)
		testgit.Write(t, root, "knowledge/references/points/index.md", "[Rules](rules.md)\n")
		testgit.Write(t, root, "knowledge/references/points/rules.md", "# Rules\n")
		testgit.Write(t, root, "knowledge/references/points/rules.meta.json", `{
  "schema_version": 1, "document": "rules.md", "capability": "points",
  "owners": ["@alice"], "status": "recorded", "provenance": "written",
  "sources": [{"type": "doc", "ref": "docs/prd.md"}],
  "dimensions": {"d": ["a"]},
  "scenarios": [{"id": "s1", "status": "defined", "when": {"d": "a"}, "sources": [{"type": "question", "ref": "Q-404"}]}]
}`)
		r, _ := run(t, root, 1, "validate", "--json")
		expectDiagnostic(t, r, "KET_QUESTION_NOT_FOUND")
	})

	t.Run("rule-level question source missing Q-ID fails", func(t *testing.T) {
		root := setupV2QuestionsProject(t)
		testgit.Write(t, root, "knowledge/references/points/index.md", "[Rules](rules.md)\n")
		testgit.Write(t, root, "knowledge/references/points/rules.md", "# Rules\n")
		testgit.Write(t, root, "knowledge/references/points/rules.meta.json", `{
  "schema_version": 1, "document": "rules.md", "capability": "points",
  "owners": ["@alice"], "status": "recorded", "provenance": "oral_recorded",
  "sources": [{"type": "question", "ref": "Q-404"}]
}`)
		r, _ := run(t, root, 1, "validate", "--json")
		expectDiagnostic(t, r, "KET_QUESTION_NOT_FOUND")
	})
}

func TestTaskRelatedQuestionsAndClosureRules(t *testing.T) {
	t.Run("missing related_questions Q-ID fails", func(t *testing.T) {
		root := setupV2QuestionsProject(t)
		run(t, root, 0, "task", "init", "t1", "--json")
		editJSON(t, root, "knowledge/iterations/t1/iteration.json", func(rec map[string]any) {
			rec["related_questions"] = []string{"Q-999"}
		})
		r, _ := run(t, root, 1, "validate", "--task", "t1", "--json")
		expectDiagnostic(t, r, "KET_QUESTION_NOT_FOUND")
	})

	t.Run("updated closure rejects still-open related question", func(t *testing.T) {
		root := setupV2QuestionsProject(t)
		run(t, root, 0, "task", "init", "t1", "--json")
		writeQuestion(t, root, "Q-001", "# Q-001\n", `{
  "schema_version": 1, "question_id": "Q-001", "document": "Q-001.md",
  "capability": "points", "status": "open", "raised_by": "@a", "raised_on": "2026-11-20", "owner": "@b"
}`)
		testgit.Write(t, root, "knowledge/references/points/index.md", "[Rules](rules.md)\n")
		testgit.Write(t, root, "knowledge/references/points/rules.md", "# Rules\n")
		testgit.Write(t, root, "knowledge/references/points/rules.meta.json", `{
  "schema_version": 1, "document": "rules.md", "capability": "points",
  "owners": ["@alice"], "status": "recorded", "provenance": "written",
  "sources": [{"type": "doc", "ref": "docs/prd.md"}]
}`)
		sha := commit(t, root, "add rule")
		editJSON(t, root, "knowledge/iterations/t1/iteration.json", func(rec map[string]any) {
			rec["related_questions"] = []string{"Q-001"}
			rec["status"] = "closed"
			rec["closure"] = map[string]any{
				"disposition": "updated",
				"summary":     "Updated rules.",
				"knowledge_refs": []map[string]string{
					{"knowledge_revision": sha, "path": "knowledge/references/points/rules.md"},
				},
			}
		})
		r, _ := run(t, root, 1, "validate", "--task", "t1", "--json")
		expectDiagnostic(t, r, "KET_TASK_CLOSURE_INVALID")
	})

	t.Run("updated closure rejects answered related question without written_back_to", func(t *testing.T) {
		root := setupV2QuestionsProject(t)
		run(t, root, 0, "task", "init", "t1", "--json")
		writeQuestion(t, root, "Q-001", "# Q-001\n", `{
  "schema_version": 1, "question_id": "Q-001", "document": "Q-001.md",
  "capability": "points", "status": "answered", "raised_by": "@a", "raised_on": "2026-11-20", "owner": "@b",
  "answer": {"summary": "yes", "answered_by": "@pm", "answered_on": "2026-11-21", "channel": "chat", "recorded_by": "@b", "trace_ref": "c/1"}
}`)
		testgit.Write(t, root, "knowledge/references/points/index.md", "[Rules](rules.md)\n")
		testgit.Write(t, root, "knowledge/references/points/rules.md", "# Rules\n")
		testgit.Write(t, root, "knowledge/references/points/rules.meta.json", `{
  "schema_version": 1, "document": "rules.md", "capability": "points",
  "owners": ["@alice"], "status": "recorded", "provenance": "written",
  "sources": [{"type": "doc", "ref": "docs/prd.md"}]
}`)
		sha := commit(t, root, "add rule")
		editJSON(t, root, "knowledge/iterations/t1/iteration.json", func(rec map[string]any) {
			rec["related_questions"] = []string{"Q-001"}
			rec["status"] = "closed"
			rec["closure"] = map[string]any{
				"disposition": "updated",
				"summary":     "Updated rules.",
				"knowledge_refs": []map[string]string{
					{"knowledge_revision": sha, "path": "knowledge/references/points/rules.md"},
				},
			}
		})
		r, _ := run(t, root, 1, "validate", "--task", "t1", "--json")
		expectDiagnostic(t, r, "KET_TASK_CLOSURE_INVALID")
	})

	t.Run("updated closure rejects writeback target not covered by closure knowledge_refs", func(t *testing.T) {
		root := setupV2QuestionsProject(t)
		run(t, root, 0, "task", "init", "t1", "--json")
		testgit.Write(t, root, "knowledge/references/points/index.md", "[Rules](rules.md)\n")
		testgit.Write(t, root, "knowledge/references/points/rules.md", "# Rules\n")
		testgit.Write(t, root, "knowledge/references/points/rules.meta.json", `{
  "schema_version": 1, "document": "rules.md", "capability": "points",
  "owners": ["@alice"], "status": "recorded", "provenance": "written",
  "sources": [{"type": "doc", "ref": "docs/prd.md"}]
}`)
		testgit.Write(t, root, "knowledge/decisions/ADR-001.md", "# ADR-001\n")
		testgit.Write(t, root, "knowledge/decisions/ADR-001.meta.json", `{
  "schema_version": 1, "decision_id": "ADR-001", "document": "ADR-001.md",
  "status": "accepted", "capabilities": ["points"], "contracts": [], "review_evidence": [], "supersedes": []
}`)
		writeQuestion(t, root, "Q-001", "# Q-001\n", `{
  "schema_version": 1, "question_id": "Q-001", "document": "Q-001.md",
  "capability": "points", "status": "answered", "raised_by": "@a", "raised_on": "2026-11-20", "owner": "@b",
  "answer": {"summary": "yes", "answered_by": "@pm", "answered_on": "2026-11-21", "channel": "chat", "recorded_by": "@b", "trace_ref": "c/1"},
  "written_back_to": [{"path": "knowledge/references/points/rules.md"}]
}`)
		sha := commit(t, root, "add rule and ADR")
		// closure.knowledge_refs only references ADR-001, NOT rules.md!
		editJSON(t, root, "knowledge/iterations/t1/iteration.json", func(rec map[string]any) {
			rec["related_questions"] = []string{"Q-001"}
			rec["status"] = "closed"
			rec["closure"] = map[string]any{
				"disposition": "updated",
				"summary":     "Closed without referencing the actual writeback target.",
				"knowledge_refs": []map[string]string{
					{"knowledge_revision": sha, "path": "knowledge/decisions/ADR-001.md"},
				},
			}
		})
		r, _ := run(t, root, 1, "validate", "--task", "t1", "--json")
		expectDiagnostic(t, r, "KET_TASK_CLOSURE_INVALID")
	})

	t.Run("updated closure rejects writeback target unreadable at closure commit", func(t *testing.T) {
		root := setupV2QuestionsProject(t)
		run(t, root, 0, "task", "init", "t1", "--json")
		oldSHA := commit(t, root, "before rules existed")
		testgit.Write(t, root, "knowledge/references/points/index.md", "[Rules](rules.md)\n")
		testgit.Write(t, root, "knowledge/references/points/rules.md", "# Rules\n")
		testgit.Write(t, root, "knowledge/references/points/rules.meta.json", `{
  "schema_version": 1, "document": "rules.md", "capability": "points",
  "owners": ["@alice"], "status": "recorded", "provenance": "written",
  "sources": [{"type": "doc", "ref": "docs/prd.md"}]
}`)
		writeQuestion(t, root, "Q-001", "# Q-001\n", `{
  "schema_version": 1, "question_id": "Q-001", "document": "Q-001.md",
  "capability": "points", "status": "answered", "raised_by": "@a", "raised_on": "2026-11-20", "owner": "@b",
  "answer": {"summary": "yes", "answered_by": "@pm", "answered_on": "2026-11-21", "channel": "chat", "recorded_by": "@b", "trace_ref": "c/1"},
  "written_back_to": [{"path": "knowledge/references/points/rules.md"}]
}`)
		// Point closure ref at oldSHA where rules.md does not exist.
		editJSON(t, root, "knowledge/iterations/t1/iteration.json", func(rec map[string]any) {
			rec["related_questions"] = []string{"Q-001"}
			rec["status"] = "closed"
			rec["closure"] = map[string]any{
				"disposition": "updated",
				"summary":     "Points at old commit.",
				"knowledge_refs": []map[string]string{
					{"knowledge_revision": oldSHA, "path": "knowledge/references/points/rules.md"},
				},
			}
		})
		r, _ := run(t, root, 1, "validate", "--task", "t1", "--json")
		expectDiagnostic(t, r, "KET_TASK_CLOSURE_INVALID")
	})

	t.Run("deferred closure supports question_ids and validates existence", func(t *testing.T) {
		root := setupV2QuestionsProject(t)
		run(t, root, 0, "task", "init", "t1", "--json")
		writeQuestion(t, root, "Q-001", "# Q-001\n", `{
  "schema_version": 1, "question_id": "Q-001", "document": "Q-001.md",
  "capability": "points", "status": "open", "raised_by": "@a", "raised_on": "2026-11-20", "owner": "@b"
}`)
		editJSON(t, root, "knowledge/iterations/t1/iteration.json", func(rec map[string]any) {
			rec["related_questions"] = []string{"Q-001"}
			rec["status"] = "closed"
			rec["closure"] = map[string]any{
				"disposition":    "deferred",
				"summary":        "Deferring remaining open question to next milestone.",
				"knowledge_refs": []any{},
				"deferred": map[string]any{
					"issue_ref":    "ISSUE-123",
					"owner":        "@bob",
					"target":       map[string]string{"type": "milestone", "value": "M2"},
					"question_ids": []string{"Q-001"},
				},
			}
		})
		r, _ := run(t, root, 0, "validate", "--task", "t1", "--json")
		if got := findCheck(t, r, "tasks"); got != "PASS" {
			t.Fatalf("tasks = %q, want PASS; diagnostics: %+v", got, r.Diagnostics)
		}

		// Missing question ID in deferred.question_ids fails.
		editJSON(t, root, "knowledge/iterations/t1/iteration.json", func(rec map[string]any) {
			rec["closure"].(map[string]any)["deferred"].(map[string]any)["question_ids"] = []string{"Q-999"}
		})
		r, _ = run(t, root, 1, "validate", "--task", "t1", "--json")
		expectDiagnostic(t, r, "KET_QUESTION_NOT_FOUND")
	})

	t.Run("no_update_needed requires summary and all answered related questions written back", func(t *testing.T) {
		root := setupV2QuestionsProject(t)
		run(t, root, 0, "task", "init", "t1", "--json")
		testgit.Write(t, root, "knowledge/references/points/index.md", "[Rules](rules.md)\n")
		testgit.Write(t, root, "knowledge/references/points/rules.md", "# Rules\n")
		testgit.Write(t, root, "knowledge/references/points/rules.meta.json", `{
  "schema_version": 1, "document": "rules.md", "capability": "points",
  "owners": ["@alice"], "status": "recorded", "provenance": "written",
  "sources": [{"type": "doc", "ref": "docs/prd.md"}]
}`)
		// Answered without written_back_to -> ERROR on no_update_needed.
		writeQuestion(t, root, "Q-001", "# Q-001\n", `{
  "schema_version": 1, "question_id": "Q-001", "document": "Q-001.md",
  "capability": "points", "status": "answered", "raised_by": "@a", "raised_on": "2026-11-20", "owner": "@b",
  "answer": {"summary": "already covered", "answered_by": "@pm", "answered_on": "2026-11-21", "channel": "chat", "recorded_by": "@b", "trace_ref": "c/1"}
}`)
		editJSON(t, root, "knowledge/iterations/t1/iteration.json", func(rec map[string]any) {
			rec["related_questions"] = []string{"Q-001"}
			rec["status"] = "closed"
			rec["closure"] = map[string]any{
				"disposition": "no_update_needed",
				"summary":     "Existing rules already cover this behavior.",
			}
		})
		r, _ := run(t, root, 1, "validate", "--task", "t1", "--json")
		expectDiagnostic(t, r, "KET_TASK_CLOSURE_INVALID")

		// Add valid written_back_to -> PASS.
		writeQuestion(t, root, "Q-001", "# Q-001\n", `{
  "schema_version": 1, "question_id": "Q-001", "document": "Q-001.md",
  "capability": "points", "status": "answered", "raised_by": "@a", "raised_on": "2026-11-20", "owner": "@b",
  "answer": {"summary": "already covered", "answered_by": "@pm", "answered_on": "2026-11-21", "channel": "chat", "recorded_by": "@b", "trace_ref": "c/1"},
  "written_back_to": [{"path": "knowledge/references/points/rules.md"}]
}`)
		r, _ = run(t, root, 0, "validate", "--task", "t1", "--json")
		if got := findCheck(t, r, "tasks"); got != "PASS" {
			t.Fatalf("tasks = %q, want PASS; diagnostics: %+v", got, r.Diagnostics)
		}

		// Blank summary reason -> ERROR.
		editJSON(t, root, "knowledge/iterations/t1/iteration.json", func(rec map[string]any) {
			rec["closure"].(map[string]any)["summary"] = "   "
		})
		r, _ = run(t, root, 1, "validate", "--task", "t1", "--json")
		expectDiagnostic(t, r, "KET_TASK_CLOSURE_INVALID")
	})
}

func TestValidateAsOfDueDateBoundariesAndScopes(t *testing.T) {
	root := setupV2QuestionsProject(t)
	run(t, root, 0, "task", "init", "t1", "--json")

	// Q-001: open, due 2026-11-28.
	writeQuestion(t, root, "Q-001", "# Q-001\n", `{
  "schema_version": 1, "question_id": "Q-001", "document": "Q-001.md",
  "capability": "points", "status": "open", "raised_by": "@a", "raised_on": "2026-11-20", "owner": "@b",
  "due": "2026-11-28", "source_task": "t1"
}`)
	// Q-002: answered, due 2026-11-25 (must NOT be flagged overdue even when as-of > due).
	testgit.Write(t, root, "knowledge/references/points/index.md", "[Rules](rules.md)\n")
	testgit.Write(t, root, "knowledge/references/points/rules.md", "# Rules\n")
	testgit.Write(t, root, "knowledge/references/points/rules.meta.json", `{
  "schema_version": 1, "document": "rules.md", "capability": "points",
  "owners": ["@alice"], "status": "recorded", "provenance": "written",
  "sources": [{"type": "doc", "ref": "docs/prd.md"}]
}`)
	writeQuestion(t, root, "Q-002", "# Q-002\n", `{
  "schema_version": 1, "question_id": "Q-002", "document": "Q-002.md",
  "capability": "points", "status": "answered", "raised_by": "@a", "raised_on": "2026-11-20", "owner": "@b",
  "due": "2026-11-25",
  "answer": {"summary": "done", "answered_by": "@pm", "answered_on": "2026-11-22", "channel": "chat", "recorded_by": "@b", "trace_ref": "c/1"},
  "written_back_to": [{"path": "knowledge/references/points/rules.md"}]
}`)
	// Q-003: dropped, due 2026-11-25 (must NOT be flagged overdue).
	writeQuestion(t, root, "Q-003", "# Q-003\n", `{
  "schema_version": 1, "question_id": "Q-003", "document": "Q-003.md",
  "capability": "points", "status": "dropped", "raised_by": "@a", "raised_on": "2026-11-20", "owner": "@b",
  "due": "2026-11-25", "dropped_reason": "Cancelled."
}`)
	sha := commit(t, root, "questions with due dates")

	// 1. Omitting --as-of -> NOT_RUN.
	r, _ := run(t, root, 0, "validate", "--json")
	if got := findCheck(t, r, "question_due_dates"); got != "NOT_RUN" {
		t.Fatalf("without --as-of: question_due_dates = %q, want NOT_RUN", got)
	}
	if hasDiagnostic(r, "KET_QUESTION_OVERDUE") {
		t.Fatalf("unexpected overdue diagnostic without --as-of: %+v", r.Diagnostics)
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
		{"validate", "--task", "t1", "--as-of", "2026-11-29", "--json"},
	} {
		r, _ = run(t, root, 0, scopeArgs...)
		if got := findCheck(t, r, "question_due_dates"); got != "NEEDS_REVIEW" {
			t.Fatalf("%v: question_due_dates = %q, want NEEDS_REVIEW", scopeArgs, got)
		}
		var overdue []v1.Diagnostic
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
  "schema_version": 1, "question_id": "Q-001", "document": "Q-001.md",
  "capability": "points", "status": "dropped", "raised_by": "@a", "raised_on": "2026-11-20", "owner": "@b",
  "due": "2026-11-28", "source_task": "t1", "dropped_reason": "Dropped in worktree."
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
