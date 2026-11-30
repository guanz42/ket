package v1

import (
	"bytes"
	"errors"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

func TestQuestionSchemaValidation(t *testing.T) {
	contracts := mustCompile(t)
	base := fixture(t, Question)
	if err := contracts.Validate(Question, base); err != nil {
		t.Fatalf("valid question fixture rejected: %v", err)
	}

	validDocs := []struct {
		name string
		data string
	}{
		{
			name: "minimal open question",
			data: `{
				"schema_version": 1,
				"question_id": "Q-001",
				"document": "Q-001.md",
				"capability": "points",
				"status": "open",
				"raised_by": "@alice",
				"raised_on": "2026-11-20",
				"owner": "@bob"
			}`,
		},
		{
			name: "open question with optional fields",
			data: `{
				"schema_version": 1,
				"question_id": "Q-1234",
				"document": "Q-1234.md",
				"capability": "points",
				"status": "open",
				"raised_by": "@alice",
				"raised_on": "2026-11-20",
				"owner": "@bob",
				"asked_to": "@pm",
				"due": "2026-12-01",
				"impact_repositories": ["main", "reporting"],
				"source_task": "short-month-fix",
				"interim_assumption": "Default to last day of month"
			}`,
		},
		{
			name: "answered question without trace_ref and without written_back_to",
			data: `{
				"schema_version": 1,
				"question_id": "Q-002",
				"document": "Q-002.md",
				"capability": "points",
				"status": "answered",
				"raised_by": "@alice",
				"raised_on": "2026-11-20",
				"owner": "@bob",
				"answer": {
					"summary": "Confirmed orally.",
					"answered_by": "@pm",
					"answered_on": "2026-11-22",
					"channel": "oral",
					"recorded_by": "@bob"
				}
			}`,
		},
		{
			name: "answered question chat channel with writeback without anchor",
			data: `{
				"schema_version": 1,
				"question_id": "Q-003",
				"document": "Q-003.md",
				"capability": "points",
				"status": "answered",
				"raised_by": "@alice",
				"raised_on": "2026-11-20",
				"owner": "@bob",
				"answer": {
					"summary": "Confirmed in chat.",
					"answered_by": "@pm",
					"answered_on": "2026-11-22",
					"channel": "chat",
					"recorded_by": "@bob",
					"trace_ref": "slack://C123/p456"
				},
				"written_back_to": [
					{"path": "knowledge/decisions/ADR-001.md"}
				]
			}`,
		},
		{
			name: "answered question other channel",
			data: `{
				"schema_version": 1,
				"question_id": "Q-004",
				"document": "Q-004.md",
				"capability": "points",
				"status": "answered",
				"raised_by": "@alice",
				"raised_on": "2026-11-20",
				"owner": "@bob",
				"answer": {
					"summary": "Confirmed via email.",
					"answered_by": "@pm",
					"answered_on": "2026-11-22",
					"channel": "other",
					"recorded_by": "@bob"
				}
			}`,
		},
		{
			name: "dropped question with reason",
			data: `{
				"schema_version": 1,
				"question_id": "Q-005",
				"document": "Q-005.md",
				"capability": "points",
				"status": "dropped",
				"raised_by": "@alice",
				"raised_on": "2026-11-20",
				"owner": "@bob",
				"dropped_reason": "Superseded by feature cancellation."
			}`,
		},
	}

	for _, tc := range validDocs {
		t.Run("valid/"+tc.name, func(t *testing.T) {
			if err := contracts.Validate(Question, []byte(tc.data)); err != nil {
				t.Fatalf("expected valid question for %s, got: %v", tc.name, err)
			}
		})
	}

	invalidDocs := []struct {
		name string
		data string
	}{
		{
			name: "unknown schema_version",
			data: string(change(t, Question, `"schema_version": 1`, `"schema_version": 2`)),
		},
		{
			name: "unknown top-level field",
			data: string(change(t, Question, `"owner": "@bob"`, `"owner": "@bob", "extra": true`)),
		},
		{
			name: "invalid question_id too short",
			data: string(change(t, Question, `"question_id": "Q-001"`, `"question_id": "Q-01"`)),
		},
		{
			name: "invalid question_id prefix",
			data: string(change(t, Question, `"question_id": "Q-001"`, `"question_id": "q-001"`)),
		},
		{
			name: "document with slash",
			data: string(change(t, Question, `"document": "Q-001.md"`, `"document": "sub/Q-001.md"`)),
		},
		{
			name: "document not markdown",
			data: string(change(t, Question, `"document": "Q-001.md"`, `"document": "Q-001.txt"`)),
		},
		{
			name: "invalid status",
			data: string(change(t, Question, `"status": "answered"`, `"status": "closed"`)),
		},
		{
			name: "bad raised_on format",
			data: string(change(t, Question, `"raised_on": "2026-11-20"`, `"raised_on": "2026/11/20"`)),
		},
		{
			name: "bad due format",
			data: string(change(t, Question, `"due": "2026-11-28"`, `"due": "2026-11-8"`)),
		},
		{
			name: "bad source_task slug",
			data: string(change(t, Question, `"source_task": "short-month-points"`, `"source_task": "bad--slug"`)),
		},
		{
			name: "reserved source_task slug",
			data: string(change(t, Question, `"source_task": "short-month-points"`, `"source_task": "con"`)),
		},
		{
			name: "duplicate impact_repositories",
			data: string(change(t, Question, `"impact_repositories": ["main"]`, `"impact_repositories": ["main", "main"]`)),
		},
		{
			name: "open with answer forbidden",
			data: `{
				"schema_version": 1,
				"question_id": "Q-001",
				"document": "Q-001.md",
				"capability": "points",
				"status": "open",
				"raised_by": "@alice",
				"raised_on": "2026-11-20",
				"owner": "@bob",
				"answer": {
					"summary": "Should not exist.",
					"answered_by": "@pm",
					"answered_on": "2026-11-22",
					"channel": "oral",
					"recorded_by": "@bob"
				}
			}`,
		},
		{
			name: "answered without answer",
			data: `{
				"schema_version": 1,
				"question_id": "Q-001",
				"document": "Q-001.md",
				"capability": "points",
				"status": "answered",
				"raised_by": "@alice",
				"raised_on": "2026-11-20",
				"owner": "@bob"
			}`,
		},
		{
			name: "dropped without dropped_reason",
			data: `{
				"schema_version": 1,
				"question_id": "Q-001",
				"document": "Q-001.md",
				"capability": "points",
				"status": "dropped",
				"raised_by": "@alice",
				"raised_on": "2026-11-20",
				"owner": "@bob"
			}`,
		},
		{
			name: "invalid answer channel",
			data: string(change(t, Question, `"channel": "meeting"`, `"channel": "telepathy"`)),
		},
		{
			name: "unknown answer field",
			data: string(change(t, Question, `"recorded_by": "@bob"`, `"recorded_by": "@bob", "extra": 1`)),
		},
		{
			name: "missing answer recorded_by",
			data: `{
				"schema_version": 1,
				"question_id": "Q-001",
				"document": "Q-001.md",
				"capability": "points",
				"status": "answered",
				"raised_by": "@alice",
				"raised_on": "2026-11-20",
				"owner": "@bob",
				"answer": {
					"summary": "Confirmed.",
					"answered_by": "@pm",
					"answered_on": "2026-11-22",
					"channel": "oral"
				}
			}`,
		},
		{
			name: "unsafe absolute written_back_to path",
			data: string(change(t, Question, `"path": "knowledge/references/points/rules.md"`, `"path": "/etc/passwd"`)),
		},
		{
			name: "traversal written_back_to path",
			data: string(change(t, Question, `"path": "knowledge/references/points/rules.md"`, `"path": "../escape.md"`)),
		},
		{
			name: "unknown written_back_to field",
			data: string(change(t, Question, `"anchor": "short-month-accrual"`, `"anchor": "short-month-accrual", "extra": 1`)),
		},
		{
			name: "duplicate written_back_to entry",
			data: `{
				"schema_version": 1,
				"question_id": "Q-001",
				"document": "Q-001.md",
				"capability": "points",
				"status": "answered",
				"raised_by": "@alice",
				"raised_on": "2026-11-20",
				"owner": "@bob",
				"answer": {
					"summary": "Confirmed.",
					"answered_by": "@pm",
					"answered_on": "2026-11-22",
					"channel": "oral",
					"recorded_by": "@bob"
				},
				"written_back_to": [
					{"path": "knowledge/references/points/rules.md"},
					{"path": "knowledge/references/points/rules.md"}
				]
			}`,
		},
	}

	for _, tc := range invalidDocs {
		t.Run("invalid/"+tc.name, func(t *testing.T) {
			var invalid *jsonschema.ValidationError
			if err := contracts.Validate(Question, []byte(tc.data)); !errors.As(err, &invalid) {
				t.Fatalf("expected schema error for %s, got %v", tc.name, err)
			}
		})
	}

	// Strict JSON checks.
	dupKey := change(t, Question, `"status": "answered"`, `"status": "answered", "status": "answered"`)
	var parseErr *ParseError
	if err := contracts.Validate(Question, dupKey); !errors.As(err, &parseErr) || parseErr.Location != "/status" {
		t.Fatalf("expected duplicate key error at /status, got %v", err)
	}
	trailing := append(bytes.Clone(base), []byte("{}")...)
	if err := contracts.Validate(Question, trailing); !errors.As(err, &parseErr) {
		t.Fatalf("expected trailing data error, got %v", err)
	}
	badUTF8 := append(bytes.Clone(base[:10]), 0xff)
	if err := contracts.Validate(Question, badUTF8); !errors.As(err, &parseErr) {
		t.Fatalf("expected invalid UTF-8 error, got %v", err)
	}
}

func TestADRV2SchemaValidation(t *testing.T) {
	contracts := mustCompile(t)

	validDocs := []struct {
		name string
		data string
	}{
		{
			name: "v1 compatibility with non-numeric historical ID",
			data: `{
				"schema_version": 1,
				"decision_id": "legacy-auth-flow",
				"document": "legacy-auth-flow.md",
				"status": "accepted",
				"capabilities": ["auth"],
				"contracts": [],
				"review_evidence": [],
				"supersedes": []
			}`,
		},
		{
			name: "v2 technical decision",
			data: `{
				"schema_version": 1,
				"decision_id": "ADR-001",
				"document": "ADR-001.md",
				"status": "accepted",
				"decision_kind": "technical",
				"provenance": "written",
				"capabilities": ["points"],
				"contracts": [],
				"review_evidence": [{"system": "git-pr", "reference": "PR-42"}],
				"supersedes": []
			}`,
		},
		{
			name: "v2 oral product decision with source_questions",
			data: `{
				"schema_version": 1,
				"decision_id": "ADR-002",
				"document": "ADR-002.md",
				"status": "accepted",
				"decision_kind": "product",
				"provenance": "oral_recorded",
				"source_questions": ["Q-001", "Q-002"],
				"capabilities": ["points"],
				"contracts": [],
				"review_evidence": [],
				"supersedes": []
			}`,
		},
	}

	for _, tc := range validDocs {
		t.Run("valid/"+tc.name, func(t *testing.T) {
			if err := contracts.Validate(ADR, []byte(tc.data)); err != nil {
				t.Fatalf("expected valid ADR for %s, got: %v", tc.name, err)
			}
		})
	}

	invalidDocs := []struct {
		name string
		data string
	}{
		{
			name: "invalid decision_kind",
			data: `{
				"schema_version": 1, "decision_id": "ADR-001", "document": "ADR-001.md",
				"status": "accepted", "decision_kind": "business",
				"capabilities": [], "contracts": [], "review_evidence": [], "supersedes": []
			}`,
		},
		{
			name: "invalid provenance",
			data: `{
				"schema_version": 1, "decision_id": "ADR-001", "document": "ADR-001.md",
				"status": "accepted", "provenance": "rumor",
				"capabilities": [], "contracts": [], "review_evidence": [], "supersedes": []
			}`,
		},
		{
			name: "bad question ID in source_questions",
			data: `{
				"schema_version": 1, "decision_id": "ADR-001", "document": "ADR-001.md",
				"status": "accepted", "source_questions": ["Q-12"],
				"capabilities": [], "contracts": [], "review_evidence": [], "supersedes": []
			}`,
		},
		{
			name: "duplicate source_questions",
			data: `{
				"schema_version": 1, "decision_id": "ADR-001", "document": "ADR-001.md",
				"status": "accepted", "source_questions": ["Q-001", "Q-001"],
				"capabilities": [], "contracts": [], "review_evidence": [], "supersedes": []
			}`,
		},
		{
			name: "unknown ADR field",
			data: `{
				"schema_version": 1, "decision_id": "ADR-001", "document": "ADR-001.md",
				"status": "accepted", "extra": true,
				"capabilities": [], "contracts": [], "review_evidence": [], "supersedes": []
			}`,
		},
	}

	for _, tc := range invalidDocs {
		t.Run("invalid/"+tc.name, func(t *testing.T) {
			var invalid *jsonschema.ValidationError
			if err := contracts.Validate(ADR, []byte(tc.data)); !errors.As(err, &invalid) {
				t.Fatalf("expected schema error for %s, got %v", tc.name, err)
			}
		})
	}
}

func TestIterationV2QuestionsSchemaValidation(t *testing.T) {
	contracts := mustCompile(t)

	withRelated := change(t, Iteration, `"status": "in_progress"`, `"status": "in_progress", "related_questions": ["Q-001", "Q-002"]`)
	if err := contracts.Validate(Iteration, withRelated); err != nil {
		t.Fatalf("valid related_questions rejected: %v", err)
	}

	deferredWithQs := change(t, Iteration, `"status": "in_progress"`,
		`"status": "closed", "closure": {"disposition": "deferred", "summary": "Carry open questions", "knowledge_refs": [], "deferred": {"issue_ref": "ISSUE-42", "owner": "@bob", "target": {"type": "date", "value": "2026-12-15"}, "question_ids": ["Q-001", "Q-002"]}}`)
	if err := contracts.Validate(Iteration, deferredWithQs); err != nil {
		t.Fatalf("valid deferred.question_ids rejected: %v", err)
	}

	invalidCases := []struct {
		name string
		data []byte
	}{
		{
			name: "duplicate related_questions",
			data: change(t, Iteration, `"status": "in_progress"`, `"status": "in_progress", "related_questions": ["Q-001", "Q-001"]`),
		},
		{
			name: "invalid Q-ID in related_questions",
			data: change(t, Iteration, `"status": "in_progress"`, `"status": "in_progress", "related_questions": ["Q-1"]`),
		},
		{
			name: "duplicate deferred question_ids",
			data: change(t, Iteration, `"status": "in_progress"`,
				`"status": "closed", "closure": {"disposition": "deferred", "summary": "Carry", "knowledge_refs": [], "deferred": {"issue_ref": "ISSUE-42", "owner": "@bob", "target": {"type": "milestone", "value": "M2"}, "question_ids": ["Q-001", "Q-001"]}}`),
		},
		{
			name: "invalid Q-ID in deferred question_ids",
			data: change(t, Iteration, `"status": "in_progress"`,
				`"status": "closed", "closure": {"disposition": "deferred", "summary": "Carry", "knowledge_refs": [], "deferred": {"issue_ref": "ISSUE-42", "owner": "@bob", "target": {"type": "milestone", "value": "M2"}, "question_ids": ["BAD"]}}`),
		},
	}

	for _, tc := range invalidCases {
		t.Run("invalid/"+tc.name, func(t *testing.T) {
			var invalid *jsonschema.ValidationError
			if err := contracts.Validate(Iteration, tc.data); !errors.As(err, &invalid) {
				t.Fatalf("expected schema error for %s, got %v", tc.name, err)
			}
		})
	}
}
