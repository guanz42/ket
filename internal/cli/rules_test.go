package cli

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"ket/internal/testgit"
	"ket/schemas/v1"
)

func setupV2RulesProject(t *testing.T, capabilities []map[string]any) string {
	t.Helper()
	root := testgit.Init(t, "sha1")
	run(t, root, 0, "setup", "--yes", "--project-id", "rules-demo", "--json")
	if capabilities != nil {
		editJSON(t, root, configFile, func(c map[string]any) {
			c["capabilities"] = capabilities
		})
	}
	return root
}

func findCheck(t *testing.T, r v1.Response, id string) string {
	t.Helper()
	checks, ok := r.Result["checks"].([]any)
	if !ok {
		t.Fatalf("missing checks in response: %+v", r.Result)
	}
	for _, raw := range checks {
		item := raw.(map[string]any)
		if item["id"] == id {
			return item["status"].(string)
		}
	}
	t.Fatalf("check %q not found in %+v", id, checks)
	return ""
}

func hasDiagnostic(r v1.Response, code string) bool {
	return slices.ContainsFunc(r.Diagnostics, func(d v1.Diagnostic) bool { return d.Code == code })
}

func TestCapabilityRulesPairingAndMetadataValidation(t *testing.T) {
	caps := []map[string]any{
		{"id": "points", "owners": []string{"@alice"}},
		{"id": "billing", "owners": []string{"@bob"}},
	}
	root := setupV2RulesProject(t, caps)
	const sha40 = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	const sha64 = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"

	testgit.Write(t, root, "knowledge/references/points/index.md", "[Rules](rules.md)\n[Short Month](rules-short-month.md)\n[Guide](guide.md)\n")
	testgit.Write(t, root, "knowledge/references/points/guide.md", "# Regular Reference Guide\n\nNo meta required.\n")
	testgit.Write(t, root, "knowledge/references/points/rules.md", "# Points Rules\n\nAccrual rules.\n")
	testgit.Write(t, root, "knowledge/references/points/rules.meta.json", `{
  "schema_version": 1,
  "document": "rules.md",
  "capability": "points",
  "owners": ["@alice"],
  "status": "recorded",
  "provenance": "written",
  "sources": [{"type": "doc", "ref": "docs/prd-points.md"}],
  "interacting_capabilities": ["billing"],
  "contracts": ["points-ledger"],
  "verified_against": [
    {"repository_id": "main", "revision": "`+sha40+`", "verified_on": "2026-11-30"}
  ]
}`)
	testgit.Write(t, root, "knowledge/references/points/rules-short-month.md", "# Short Month Rules\n\nOral confirmed.\n")
	writeQuestion(t, root, "Q-001", "# Q-001\n\nShort month accrual.\n", `{
  "schema_version": 1,
  "question_id": "Q-001",
  "document": "Q-001.md",
  "capability": "points",
  "status": "answered",
  "raised_by": "@alice",
  "raised_on": "2026-11-20",
  "owner": "@alice",
  "answer": {
    "summary": "Confirmed orally.",
    "answered_by": "@pm",
    "answered_on": "2026-11-25",
    "channel": "oral",
    "recorded_by": "@alice",
    "trace_ref": "meeting/1"
  },
  "written_back_to": [{"path": "knowledge/references/points/rules-short-month.md"}]
}`)
	testgit.Write(t, root, "knowledge/references/points/rules-short-month.meta.json", `{
  "schema_version": 1,
  "document": "rules-short-month.md",
  "capability": "points",
  "owners": ["@alice"],
  "status": "recorded",
  "provenance": "oral_recorded",
  "sources": [{"type": "question", "ref": "Q-001"}],
  "verified_against": [
    {"repository_id": "main", "revision": "`+sha64+`", "verified_on": "2026-11-30"}
  ]
}`)
	// Draft rules with code_derived and ai_draft are valid.
	testgit.Write(t, root, "knowledge/references/billing/index.md", "[Draft](rules-draft.md)\n[AI](rules-ai.md)\n")
	testgit.Write(t, root, "knowledge/references/billing/rules-draft.md", "# Draft Billing\n")
	testgit.Write(t, root, "knowledge/references/billing/rules-draft.meta.json", `{
  "schema_version": 1,
  "document": "rules-draft.md",
  "capability": "billing",
  "owners": [],
  "status": "draft",
  "provenance": "code_derived"
}`)
	testgit.Write(t, root, "knowledge/references/billing/rules-ai.md", "# AI Draft Billing\n")
	testgit.Write(t, root, "knowledge/references/billing/rules-ai.meta.json", `{
  "schema_version": 1,
  "document": "rules-ai.md",
  "capability": "billing",
  "owners": [],
  "status": "draft",
  "provenance": "ai_draft"
}`)

	sha := commit(t, root, "valid capability rules")

	r, _ := run(t, root, 0, "validate", "--json")
	if got := findCheck(t, r, "capability_rules"); got != "PASS" {
		t.Fatalf("capability_rules = %q, want PASS; diagnostics: %+v", got, r.Diagnostics)
	}
	if hasDiagnostic(r, "KET_CAPABILITY_UNDECLARED") {
		t.Fatalf("unexpected undeclared capability diagnostic: %+v", r.Diagnostics)
	}
	r, _ = run(t, root, 0, "validate", "--scope", "baseline", "--knowledge-rev", sha, "--json")
	if got := findCheck(t, r, "capability_rules"); got != "PASS" {
		t.Fatalf("baseline capability_rules = %q, want PASS", got)
	}
}

func TestCapabilityRulesErrorCases(t *testing.T) {
	caps := []map[string]any{
		{"id": "points", "owners": []string{"@alice"}},
	}

	cases := []struct {
		name     string
		setup    func(t *testing.T, root string)
		wantCode string
	}{
		{
			name: "rules.md missing rules.meta.json",
			setup: func(t *testing.T, root string) {
				testgit.Write(t, root, "knowledge/references/points/index.md", "[Rules](rules.md)\n")
				testgit.Write(t, root, "knowledge/references/points/rules.md", "# Orphan rules\n")
			},
			wantCode: "KET_RULE_PAIR_MISSING",
		},
		{
			name: "rules-topic.md missing meta",
			setup: func(t *testing.T, root string) {
				testgit.Write(t, root, "knowledge/references/points/index.md", "[Short](rules-short.md)\n")
				testgit.Write(t, root, "knowledge/references/points/rules-short.md", "# Orphan topic\n")
			},
			wantCode: "KET_RULE_PAIR_MISSING",
		},
		{
			name: "rules.meta.json missing rules.md",
			setup: func(t *testing.T, root string) {
				testgit.Write(t, root, "knowledge/references/points/index.md", "# Index\n")
				testgit.Write(t, root, "knowledge/references/points/rules.meta.json", `{
  "schema_version": 1, "document": "rules.md", "capability": "points",
  "owners": [], "status": "draft", "provenance": "written"
}`)
			},
			wantCode: "KET_RULE_PAIR_MISSING",
		},
		{
			name: "document field mismatches filename",
			setup: func(t *testing.T, root string) {
				testgit.Write(t, root, "knowledge/references/points/index.md", "# Index\n")
				testgit.Write(t, root, "knowledge/references/points/rules-a.md", "# A\n")
				testgit.Write(t, root, "knowledge/references/points/rules-a.meta.json", `{
  "schema_version": 1, "document": "rules-b.md", "capability": "points",
  "owners": [], "status": "draft", "provenance": "written"
}`)
			},
			wantCode: "KET_RULE_INVALID",
		},
		{
			name: "capability mismatches enclosing directory",
			setup: func(t *testing.T, root string) {
				testgit.Write(t, root, "knowledge/references/points/index.md", "# Index\n")
				testgit.Write(t, root, "knowledge/references/points/rules.md", "# Points\n")
				testgit.Write(t, root, "knowledge/references/points/rules.meta.json", `{
  "schema_version": 1, "document": "rules.md", "capability": "billing",
  "owners": [], "status": "draft", "provenance": "written"
}`)
			},
			wantCode: "KET_RULE_INVALID",
		},
		{
			name: "recorded with code_derived rejected",
			setup: func(t *testing.T, root string) {
				testgit.Write(t, root, "knowledge/references/points/index.md", "# Index\n")
				testgit.Write(t, root, "knowledge/references/points/rules.md", "# Points\n")
				testgit.Write(t, root, "knowledge/references/points/rules.meta.json", `{
  "schema_version": 1, "document": "rules.md", "capability": "points",
  "owners": ["@alice"], "status": "recorded", "provenance": "code_derived",
  "sources": [{"type": "code", "ref": "pkg/points.go"}]
}`)
			},
			wantCode: "KET_SCHEMA_INVALID",
		},
		{
			name: "recorded with ai_draft rejected",
			setup: func(t *testing.T, root string) {
				testgit.Write(t, root, "knowledge/references/points/index.md", "# Index\n")
				testgit.Write(t, root, "knowledge/references/points/rules.md", "# Points\n")
				testgit.Write(t, root, "knowledge/references/points/rules.meta.json", `{
  "schema_version": 1, "document": "rules.md", "capability": "points",
  "owners": ["@alice"], "status": "recorded", "provenance": "ai_draft",
  "sources": [{"type": "doc", "ref": "docs/spec.md"}]
}`)
			},
			wantCode: "KET_SCHEMA_INVALID",
		},
		{
			name: "verified_against unknown repository",
			setup: func(t *testing.T, root string) {
				testgit.Write(t, root, "knowledge/references/points/index.md", "# Index\n")
				testgit.Write(t, root, "knowledge/references/points/rules.md", "# Points\n")
				testgit.Write(t, root, "knowledge/references/points/rules.meta.json", `{
  "schema_version": 1, "document": "rules.md", "capability": "points",
  "owners": ["@alice"], "status": "recorded", "provenance": "written",
  "sources": [{"type": "doc", "ref": "docs/spec.md"}],
  "verified_against": [{"repository_id": "ghost", "revision": "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", "verified_on": "2026-11-30"}]
}`)
			},
			wantCode: "KET_REPOSITORY_UNKNOWN",
		},
		{
			name: "verified_against invalid calendar date",
			setup: func(t *testing.T, root string) {
				testgit.Write(t, root, "knowledge/references/points/index.md", "# Index\n")
				testgit.Write(t, root, "knowledge/references/points/rules.md", "# Points\n")
				testgit.Write(t, root, "knowledge/references/points/rules.meta.json", `{
  "schema_version": 1, "document": "rules.md", "capability": "points",
  "owners": ["@alice"], "status": "recorded", "provenance": "written",
  "sources": [{"type": "doc", "ref": "docs/spec.md"}],
  "verified_against": [{"repository_id": "main", "revision": "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", "verified_on": "2026-02-30"}]
}`)
			},
			wantCode: "KET_RULE_INVALID",
		},
		{
			name: "duplicate scenario ID",
			setup: func(t *testing.T, root string) {
				testgit.Write(t, root, "knowledge/references/points/index.md", "# Index\n")
				testgit.Write(t, root, "knowledge/references/points/rules.md", "# Points\n")
				testgit.Write(t, root, "knowledge/references/points/rules.meta.json", `{
  "schema_version": 1, "document": "rules.md", "capability": "points",
  "owners": [], "status": "draft", "provenance": "written",
  "dimensions": {"channel": ["app", "web"]},
  "scenarios": [
    {"id": "dup", "status": "undefined", "when": {"channel": "app"}},
    {"id": "dup", "status": "undefined", "when": {"channel": "web"}}
  ]
}`)
			},
			wantCode: "KET_RULE_INVALID",
		},
		{
			name: "scenario when references undeclared dimension",
			setup: func(t *testing.T, root string) {
				testgit.Write(t, root, "knowledge/references/points/index.md", "# Index\n")
				testgit.Write(t, root, "knowledge/references/points/rules.md", "# Points\n")
				testgit.Write(t, root, "knowledge/references/points/rules.meta.json", `{
  "schema_version": 1, "document": "rules.md", "capability": "points",
  "owners": [], "status": "draft", "provenance": "written",
  "dimensions": {"channel": ["app", "web"]},
  "scenarios": [
    {"id": "s1", "status": "undefined", "when": {"region": "us"}}
  ]
}`)
			},
			wantCode: "KET_RULE_INVALID",
		},
		{
			name: "scenario when value not in dimension",
			setup: func(t *testing.T, root string) {
				testgit.Write(t, root, "knowledge/references/points/index.md", "# Index\n")
				testgit.Write(t, root, "knowledge/references/points/rules.md", "# Points\n")
				testgit.Write(t, root, "knowledge/references/points/rules.meta.json", `{
  "schema_version": 1, "document": "rules.md", "capability": "points",
  "owners": [], "status": "draft", "provenance": "written",
  "dimensions": {"channel": ["app", "web"]},
  "scenarios": [
    {"id": "s1", "status": "undefined", "when": {"channel": "kiosk"}}
  ]
}`)
			},
			wantCode: "KET_RULE_INVALID",
		},
		{
			name: "defined scenario missing sources",
			setup: func(t *testing.T, root string) {
				testgit.Write(t, root, "knowledge/references/points/index.md", "# Index\n")
				testgit.Write(t, root, "knowledge/references/points/rules.md", "# Points\n")
				testgit.Write(t, root, "knowledge/references/points/rules.meta.json", `{
  "schema_version": 1, "document": "rules.md", "capability": "points",
  "owners": [], "status": "draft", "provenance": "written",
  "dimensions": {"channel": ["app"]},
  "scenarios": [
    {"id": "s1", "status": "defined", "when": {"channel": "app"}}
  ]
}`)
			},
			wantCode: "KET_SCHEMA_INVALID",
		},
		{
			name: "misplaced meta.json outside capability directory",
			setup: func(t *testing.T, root string) {
				testgit.Write(t, root, "knowledge/references/rules.meta.json", `{
  "schema_version": 1, "document": "rules.md", "capability": "points",
  "owners": [], "status": "draft", "provenance": "written"
}`)
			},
			wantCode: "KET_RULE_INVALID",
		},
		{
			name: "non-rules meta.json inside capability directory",
			setup: func(t *testing.T, root string) {
				testgit.Write(t, root, "knowledge/references/points/index.md", "# Index\n")
				testgit.Write(t, root, "knowledge/references/points/guide.meta.json", `{
  "schema_version": 1, "document": "rules.md", "capability": "points",
  "owners": [], "status": "draft", "provenance": "written"
}`)
			},
			wantCode: "KET_RULE_INVALID",
		},
		{
			name: "question source ref must be valid Q-xxx",
			setup: func(t *testing.T, root string) {
				testgit.Write(t, root, "knowledge/references/points/index.md", "# Index\n")
				testgit.Write(t, root, "knowledge/references/points/rules.md", "# Points\n")
				testgit.Write(t, root, "knowledge/references/points/rules.meta.json", `{
  "schema_version": 1, "document": "rules.md", "capability": "points",
  "owners": ["@alice"], "status": "recorded", "provenance": "oral_recorded",
  "sources": [{"type": "question", "ref": "Q-1"}]
}`)
			},
			wantCode: "KET_RULE_INVALID",
		},
		{
			name: "open scenario missing question_id",
			setup: func(t *testing.T, root string) {
				testgit.Write(t, root, "knowledge/references/points/index.md", "# Index\n")
				testgit.Write(t, root, "knowledge/references/points/rules.md", "# Points\n")
				testgit.Write(t, root, "knowledge/references/points/rules.meta.json", `{
  "schema_version": 1, "document": "rules.md", "capability": "points",
  "owners": [], "status": "draft", "provenance": "written",
  "dimensions": {"channel": ["app"]},
  "scenarios": [
    {"id": "s1", "status": "open", "when": {"channel": "app"}}
  ]
}`)
			},
			wantCode: "KET_SCHEMA_INVALID",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root := setupV2RulesProject(t, caps)
			tc.setup(t, root)
			r, _ := run(t, root, 1, "validate", "--json")
			expectDiagnostic(t, r, tc.wantCode)
		})
	}
}

func TestCapabilityRuleCoverageCheck(t *testing.T) {
	caps := []map[string]any{
		{"id": "points", "owners": []string{"@alice"}},
	}

	t.Run("complete coverage with wildcards passes", func(t *testing.T) {
		root := setupV2RulesProject(t, caps)
		writeQuestion(t, root, "Q-001", "# Q-001\n", `{
  "schema_version": 1, "question_id": "Q-001", "document": "Q-001.md",
  "capability": "points", "status": "open", "raised_by": "@alice", "raised_on": "2026-11-20", "owner": "@alice"
}`)
		testgit.Write(t, root, "knowledge/references/points/index.md", "# Points\n")
		testgit.Write(t, root, "knowledge/references/points/rules.md", "# Points Rules\n")
		testgit.Write(t, root, "knowledge/references/points/rules.meta.json", `{
  "schema_version": 1,
  "document": "rules.md",
  "capability": "points",
  "owners": ["@alice"],
  "status": "recorded",
  "provenance": "written",
  "sources": [{"type": "doc", "ref": "docs/prd.md"}],
  "coverage_check": true,
  "dimensions": {
    "channel": ["app", "web"],
    "month_type": ["normal", "short"]
  },
  "scenarios": [
    {"id": "s1", "status": "defined", "when": {"channel": "*", "month_type": "normal"}, "sources": [{"type": "doc", "ref": "docs/prd.md"}]},
    {"id": "s2", "status": "open", "when": {"channel": "app", "month_type": "short"}, "question_id": "Q-001"},
    {"id": "s3", "status": "undefined", "when": {"channel": "web", "month_type": "short"}}
  ]
}`)
		r, _ := run(t, root, 0, "validate", "--json")
		if got := findCheck(t, r, "rule_coverage"); got != "PASS" {
			t.Fatalf("rule_coverage = %q, want PASS; diagnostics: %+v", got, r.Diagnostics)
		}
		if hasDiagnostic(r, "KET_RULE_COVERAGE_GAP") {
			t.Fatalf("unexpected coverage gap: %+v", r.Diagnostics)
		}
	})

	t.Run("missing combination emits REVIEW_REQUIRED", func(t *testing.T) {
		root := setupV2RulesProject(t, caps)
		writeQuestion(t, root, "Q-001", "# Q-001\n", `{
  "schema_version": 1, "question_id": "Q-001", "document": "Q-001.md",
  "capability": "points", "status": "open", "raised_by": "@alice", "raised_on": "2026-11-20", "owner": "@alice"
}`)
		testgit.Write(t, root, "knowledge/references/points/index.md", "# Points\n")
		testgit.Write(t, root, "knowledge/references/points/rules.md", "# Points Rules\n")
		testgit.Write(t, root, "knowledge/references/points/rules.meta.json", `{
  "schema_version": 1,
  "document": "rules.md",
  "capability": "points",
  "owners": ["@alice"],
  "status": "recorded",
  "provenance": "written",
  "sources": [{"type": "doc", "ref": "docs/prd.md"}],
  "coverage_check": true,
  "dimensions": {
    "channel": ["app", "web"],
    "month_type": ["normal", "short"]
  },
  "scenarios": [
    {"id": "s1", "status": "defined", "when": {"channel": "*", "month_type": "normal"}, "sources": [{"type": "doc", "ref": "docs/prd.md"}]},
    {"id": "s2", "status": "open", "when": {"channel": "app", "month_type": "short"}, "question_id": "Q-001"}
  ]
}`)
		r, _ := run(t, root, 0, "validate", "--json")
		if got := findCheck(t, r, "rule_coverage"); got != "NEEDS_REVIEW" {
			t.Fatalf("rule_coverage = %q, want NEEDS_REVIEW", got)
		}
		expectDiagnostic(t, r, "KET_RULE_COVERAGE_GAP")
		var gap v1.Diagnostic
		for _, d := range r.Diagnostics {
			if d.Code == "KET_RULE_COVERAGE_GAP" {
				gap = d
			}
		}
		if gap.Severity != "REVIEW_REQUIRED" {
			t.Fatalf("gap severity = %q, want REVIEW_REQUIRED", gap.Severity)
		}
		if !strings.Contains(gap.Message, "channel=web") || !strings.Contains(gap.Message, "month_type=short") {
			t.Fatalf("gap message did not identify missing combination: %q", gap.Message)
		}
	})

	t.Run("exact 10000 combinations still runs", func(t *testing.T) {
		root := setupV2RulesProject(t, caps)
		vals := make([]string, 100)
		for i := range vals {
			vals[i] = fmt.Sprintf("%q", fmt.Sprintf("v%03d", i))
		}
		arr := "[" + strings.Join(vals, ",") + "]"
		testgit.Write(t, root, "knowledge/references/points/index.md", "# Points\n")
		testgit.Write(t, root, "knowledge/references/points/rules.md", "# Points Rules\n")
		testgit.Write(t, root, "knowledge/references/points/rules.meta.json", `{
  "schema_version": 1,
  "document": "rules.md",
  "capability": "points",
  "owners": [],
  "status": "draft",
  "provenance": "written",
  "coverage_check": true,
  "dimensions": {"d1": `+arr+`, "d2": `+arr+`},
  "scenarios": [{"id": "all", "status": "undefined", "when": {"d1": "*", "d2": "*"}}]
}`)
		r, _ := run(t, root, 0, "validate", "--json")
		if got := findCheck(t, r, "rule_coverage"); got != "PASS" {
			t.Fatalf("10000 combinations rule_coverage = %q, want PASS", got)
		}
	})

	t.Run("exceeding 10000 combinations marks coverage check NOT_RUN", func(t *testing.T) {
		root := setupV2RulesProject(t, caps)
		vals100 := make([]string, 100)
		for i := range vals100 {
			vals100[i] = fmt.Sprintf("%q", fmt.Sprintf("a%03d", i))
		}
		vals101 := make([]string, 101)
		for i := range vals101 {
			vals101[i] = fmt.Sprintf("%q", fmt.Sprintf("b%03d", i))
		}
		testgit.Write(t, root, "knowledge/references/points/index.md", "# Points\n")
		testgit.Write(t, root, "knowledge/references/points/rules.md", "# Points Rules\n")
		testgit.Write(t, root, "knowledge/references/points/rules.meta.json", `{
  "schema_version": 1,
  "document": "rules.md",
  "capability": "points",
  "owners": [],
  "status": "draft",
  "provenance": "written",
  "coverage_check": true,
  "dimensions": {
    "d1": [`+strings.Join(vals100, ",")+`],
    "d2": [`+strings.Join(vals101, ",")+`]
  },
  "scenarios": []
}`)
		r, _ := run(t, root, 0, "validate", "--json")
		if got := findCheck(t, r, "rule_coverage"); got != "NOT_RUN" {
			t.Fatalf("10100 combinations rule_coverage = %q, want NOT_RUN", got)
		}
		if hasDiagnostic(r, "KET_RULE_COVERAGE_GAP") {
			t.Fatalf("should not emit coverage gap when NOT_RUN: %+v", r.Diagnostics)
		}
	})

	t.Run("huge Cartesian product does not overflow and reports NOT_RUN", func(t *testing.T) {
		root := setupV2RulesProject(t, caps)
		vals := make([]string, 100)
		for i := range vals {
			vals[i] = fmt.Sprintf("%q", fmt.Sprintf("v%03d", i))
		}
		arr := "[" + strings.Join(vals, ",") + "]"
		var dims []string
		for i := range 20 {
			dims = append(dims, fmt.Sprintf(`"d%02d": %s`, i, arr))
		}
		testgit.Write(t, root, "knowledge/references/points/index.md", "# Points\n")
		testgit.Write(t, root, "knowledge/references/points/rules.md", "# Points Rules\n")
		testgit.Write(t, root, "knowledge/references/points/rules.meta.json", `{
  "schema_version": 1,
  "document": "rules.md",
  "capability": "points",
  "owners": [],
  "status": "draft",
  "provenance": "written",
  "coverage_check": true,
  "dimensions": {`+strings.Join(dims, ",")+`},
  "scenarios": []
}`)
		r, _ := run(t, root, 0, "validate", "--json")
		if got := findCheck(t, r, "rule_coverage"); got != "NOT_RUN" {
			t.Fatalf("overflow combinations rule_coverage = %q, want NOT_RUN", got)
		}
		if hasDiagnostic(r, "KET_RULE_COVERAGE_GAP") {
			t.Fatalf("should not emit coverage gap on overflow: %+v", r.Diagnostics)
		}
	})
}

func TestUndeclaredCapabilitiesProduceReviewRequired(t *testing.T) {
	root := setupV2RulesProject(t, []map[string]any{
		{"id": "points", "owners": []string{"@alice"}},
	})
	run(t, root, 0, "task", "init", "check-caps", "--json")
	editJSON(t, root, "knowledge/iterations/check-caps/iteration.json", func(rec map[string]any) {
		rec["related_capabilities"] = []string{"points", "undeclared-task-cap"}
	})
	testgit.Write(t, root, "knowledge/references/undeclared-rule-cap/index.md", "# Undeclared\n")
	testgit.Write(t, root, "knowledge/references/undeclared-rule-cap/rules.md", "# Rules\n")
	testgit.Write(t, root, "knowledge/references/undeclared-rule-cap/rules.meta.json", `{
  "schema_version": 1,
  "document": "rules.md",
  "capability": "undeclared-rule-cap",
  "owners": [],
  "status": "draft",
  "provenance": "written",
  "interacting_capabilities": ["undeclared-inter-cap"]
}`)

	r, _ := run(t, root, 0, "validate", "--json")
	var undeclared []string
	for _, d := range r.Diagnostics {
		if d.Code == "KET_CAPABILITY_UNDECLARED" {
			if d.Severity != "REVIEW_REQUIRED" {
				t.Fatalf("KET_CAPABILITY_UNDECLARED severity = %q, want REVIEW_REQUIRED", d.Severity)
			}
			undeclared = append(undeclared, d.Message)
		}
	}
	joined := strings.Join(undeclared, "\n")
	for _, want := range []string{"undeclared-rule-cap", "undeclared-inter-cap", "undeclared-task-cap"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("expected KET_CAPABILITY_UNDECLARED mentioning %q, got: %v", want, undeclared)
		}
	}
	if strings.Contains(joined, `"points"`) {
		t.Fatalf("declared capability points should not be flagged: %v", undeclared)
	}
}

func TestDoctorV2KnowledgeReadinessWithoutPublicRef(t *testing.T) {
	root := setupV2RulesProject(t, []map[string]any{
		{"id": "points", "owners": []string{"@alice"}},
	})
	commit(t, root, "initial v2 setup")

	// 1. Committed setup with no knowledge -> EMPTY, no public anchor diagnostic.
	r, _ := run(t, root, 0, "doctor", "--json")
	resultField(t, r, "environment_state", "READY")
	resultField(t, r, "knowledge_readiness", "EMPTY")
	resultField(t, r, "public_revision", nil)
	if hasDiagnostic(r, "KET_PUBLIC_ANCHOR_UNAVAILABLE") {
		t.Fatalf("v2 doctor should not require public anchor: %+v", r.Diagnostics)
	}

	// 2. Uncommitted recorded rule ONLY in worktree must not change HEAD-based readiness.
	testgit.Write(t, root, "knowledge/references/points/index.md", "[Rules](rules.md)\n")
	testgit.Write(t, root, "knowledge/references/points/rules.md", "# Points Rules\n\nWorktree only.\n")
	testgit.Write(t, root, "knowledge/references/points/rules.meta.json", `{
  "schema_version": 1,
  "document": "rules.md",
  "capability": "points",
  "owners": ["@alice"],
  "status": "recorded",
  "provenance": "written",
  "sources": [{"type": "doc", "ref": "docs/prd.md"}]
}`)
	r, _ = run(t, root, 0, "doctor", "--json")
	resultField(t, r, "knowledge_readiness", "EMPTY")

	// 3. Committed draft rule (code_derived / ai_draft / draft) -> CANDIDATE.
	testgit.Write(t, root, "knowledge/references/points/rules.meta.json", `{
  "schema_version": 1,
  "document": "rules.md",
  "capability": "points",
  "owners": [],
  "status": "draft",
  "provenance": "ai_draft"
}`)
	commit(t, root, "commit draft rule")
	r, _ = run(t, root, 0, "doctor", "--json")
	resultField(t, r, "knowledge_readiness", "CANDIDATE")
	resultField(t, r, "public_revision", nil)
	if hasDiagnostic(r, "KET_PUBLIC_ANCHOR_UNAVAILABLE") {
		t.Fatalf("v2 CANDIDATE should not emit KET_PUBLIC_ANCHOR_UNAVAILABLE: %+v", r.Diagnostics)
	}

	// 4. Uncommitted promotion to recorded in worktree still reads HEAD -> CANDIDATE.
	testgit.Write(t, root, "knowledge/references/points/rules.meta.json", `{
  "schema_version": 1,
  "document": "rules.md",
  "capability": "points",
  "owners": ["@alice"],
  "status": "recorded",
  "provenance": "oral_recorded",
  "sources": [{"type": "question", "ref": "Q-001"}]
}`)
	r, _ = run(t, root, 0, "doctor", "--json")
	resultField(t, r, "knowledge_readiness", "CANDIDATE")

	// 5. Commit recorded rule with empty markdown body -> still CANDIDATE.
	testgit.Write(t, root, "knowledge/references/points/rules.md", "   \n")
	commit(t, root, "recorded rule with blank body")
	r, _ = run(t, root, 0, "doctor", "--json")
	resultField(t, r, "knowledge_readiness", "CANDIDATE")

	// 6. Commit readable recorded rule with oral_recorded -> USABLE, no KET_PUBLIC_ANCHOR_UNAVAILABLE.
	testgit.Write(t, root, "knowledge/references/points/rules.md", "# Points Rules\n\nConfirmed accrual behavior.\n")
	commit(t, root, "commit oral_recorded rule")
	r, _ = run(t, root, 0, "doctor", "--json")
	resultField(t, r, "environment_state", "READY")
	resultField(t, r, "knowledge_readiness", "USABLE")
	resultField(t, r, "public_revision", nil)
	if hasDiagnostic(r, "KET_PUBLIC_ANCHOR_UNAVAILABLE") {
		t.Fatalf("v2 USABLE should not emit KET_PUBLIC_ANCHOR_UNAVAILABLE: %+v", r.Diagnostics)
	}

	// 7. Topic rule with written provenance also satisfies USABLE.
	testgit.Write(t, root, "knowledge/references/points/rules.meta.json", `{
  "schema_version": 1, "document": "rules.md", "capability": "points",
  "owners": [], "status": "draft", "provenance": "code_derived"
}`)
	testgit.Write(t, root, "knowledge/references/points/rules-expiry.md", "# Expiry Rules\n\nExpire after 12 months.\n")
	testgit.Write(t, root, "knowledge/references/points/rules-expiry.meta.json", `{
  "schema_version": 1,
  "document": "rules-expiry.md",
  "capability": "points",
  "owners": ["@alice"],
  "status": "recorded",
  "provenance": "written",
  "sources": [{"type": "doc", "ref": "docs/expiry.md"}]
}`)
	commit(t, root, "commit written topic rule")
	r, _ = run(t, root, 0, "doctor", "--json")
	resultField(t, r, "knowledge_readiness", "USABLE")
	resultField(t, r, "public_revision", nil)
	if hasDiagnostic(r, "KET_PUBLIC_ANCHOR_UNAVAILABLE") {
		t.Fatalf("v2 USABLE topic rule should not emit KET_PUBLIC_ANCHOR_UNAVAILABLE: %+v", r.Diagnostics)
	}
}
