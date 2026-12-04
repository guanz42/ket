package cli

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"ket/internal/testgit"
	"ket/schemas/v2"
)

func TestValidateEliminatesSilentGreenReadinessSignals(t *testing.T) {
	t.Run("recorded rule with coverage_check disabled warns", func(t *testing.T) {
		root := setupV2RulesProject(t, []map[string]any{
			{"id": "entitlements", "owners": []string{"@owner"}},
		})
		testgit.Write(t, root, ".ket/references/entitlements/index.md", "[Rules](rules.md)\n")
		testgit.Write(t, root, ".ket/references/entitlements/rules.md", "# Rules\n\nSummary.\n")
		testgit.Write(t, root, ".ket/references/entitlements/rules.meta.json", `{
  "schema_version": 2,
  "document": "rules.md",
  "capability": "entitlements",
  "owners": ["@owner"],
  "status": "recorded",
  "provenance": "written",
  "sources": [{"type": "doc", "ref": "docs/spec.md"}],
  "coverage_check": false
}`)
		r, _ := run(t, root, 0, "validate", "--json")
		if got := findCheck(t, r, "capability_rules"); got != "PASS" {
			t.Fatalf("capability_rules = %q, want PASS", got)
		}
		if got := findCheck(t, r, "rule_coverage"); got != "NOT_RUN" {
			t.Fatalf("rule_coverage = %q, want NOT_RUN", got)
		}
		expectDiagnosticSeverity(t, r, "KET_RULE_COVERAGE_DISABLED", "WARNING")
	})

	t.Run("recorded rule with single-dimension coverage warns", func(t *testing.T) {
		root := setupV2RulesProject(t, []map[string]any{
			{"id": "entitlements", "owners": []string{"@owner"}},
		})
		testgit.Write(t, root, ".ket/references/entitlements/index.md", "[Rules](rules.md)\n")
		testgit.Write(t, root, ".ket/references/entitlements/rules.md", "# Rules\n")
		testgit.Write(t, root, ".ket/references/entitlements/rules.meta.json", `{
  "schema_version": 2,
  "document": "rules.md",
  "capability": "entitlements",
  "owners": ["@owner"],
  "status": "recorded",
  "provenance": "written",
  "sources": [{"type": "doc", "ref": "docs/spec.md"}],
  "coverage_check": true,
  "dimensions": {
    "scenario": ["rebind", "cross-cycle"]
  },
  "scenarios": [
    {"id": "rebind", "status": "defined", "when": {"scenario": "rebind"}, "sources": [{"type": "doc", "ref": "docs/spec.md"}]},
    {"id": "cross-cycle", "status": "defined", "when": {"scenario": "cross-cycle"}, "sources": [{"type": "doc", "ref": "docs/spec.md"}]}
  ]
}`)
		r, _ := run(t, root, 0, "validate", "--json")
		if got := findCheck(t, r, "rule_coverage"); got != "WARN" {
			t.Fatalf("rule_coverage = %q, want WARN; diagnostics: %+v", got, r.Diagnostics)
		}
		expectDiagnosticSeverity(t, r, "KET_RULE_COVERAGE_SINGLE_DIMENSION", "WARNING")
	})

	t.Run("recorded rule with full-wildcard only coverage warns", func(t *testing.T) {
		root := setupV2RulesProject(t, []map[string]any{
			{"id": "entitlements", "owners": []string{"@owner"}},
		})
		testgit.Write(t, root, ".ket/references/entitlements/index.md", "[Rules](rules.md)\n")
		testgit.Write(t, root, ".ket/references/entitlements/rules.md", "# Rules\n")
		testgit.Write(t, root, ".ket/references/entitlements/rules.meta.json", `{
  "schema_version": 2,
  "document": "rules.md",
  "capability": "entitlements",
  "owners": ["@owner"],
  "status": "recorded",
  "provenance": "written",
  "sources": [{"type": "doc", "ref": "docs/spec.md"}],
  "coverage_check": true,
  "dimensions": {
    "cancel_mode": ["immediate", "delayed"],
    "member_state": ["active", "soft_deleted"]
  },
  "scenarios": [
    {"id": "catch-all", "status": "defined", "when": {"cancel_mode": "*", "member_state": "*"}, "sources": [{"type": "doc", "ref": "docs/spec.md"}]}
  ]
}`)
		r, _ := run(t, root, 0, "validate", "--json")
		if got := findCheck(t, r, "rule_coverage"); got != "WARN" {
			t.Fatalf("rule_coverage = %q, want WARN; diagnostics: %+v", got, r.Diagnostics)
		}
		expectDiagnosticSeverity(t, r, "KET_RULE_COVERAGE_TRIVIAL", "WARNING")
	})

	t.Run("orthogonal dimensions catch missing soft_deleted and future states", func(t *testing.T) {
		root := setupV2RulesProject(t, []map[string]any{
			{"id": "entitlements", "owners": []string{"@owner"}},
		})
		testgit.Write(t, root, ".ket/references/entitlements/index.md", "[Rules](rules.md)\n")
		testgit.Write(t, root, ".ket/references/entitlements/rules.md", "# Rules\n")
		testgit.Write(t, root, ".ket/references/entitlements/rules.meta.json", `{
  "schema_version": 2,
  "document": "rules.md",
  "capability": "entitlements",
  "owners": ["@owner"],
  "status": "recorded",
  "provenance": "written",
  "sources": [{"type": "doc", "ref": "docs/spec.md"}],
  "coverage_check": true,
  "dimensions": {
    "cancel_mode": ["immediate", "delayed"],
    "member_state": ["active", "future", "soft_deleted"]
  },
  "scenarios": [
    {"id": "imm-active", "status": "defined", "when": {"cancel_mode": "immediate", "member_state": "active"}, "sources": [{"type": "doc", "ref": "docs/spec.md"}]},
    {"id": "imm-deleted", "status": "defined", "when": {"cancel_mode": "immediate", "member_state": "soft_deleted"}, "sources": [{"type": "doc", "ref": "docs/spec.md"}]},
    {"id": "del-active", "status": "defined", "when": {"cancel_mode": "delayed", "member_state": "active"}, "sources": [{"type": "doc", "ref": "docs/spec.md"}]}
  ]
}`)
		r, _ := run(t, root, 0, "validate", "--json")
		if got := findCheck(t, r, "rule_coverage"); got != "NEEDS_REVIEW" {
			t.Fatalf("rule_coverage = %q, want NEEDS_REVIEW; diagnostics: %+v", got, r.Diagnostics)
		}
		expectDiagnosticSeverity(t, r, "KET_RULE_COVERAGE_GAP", "REVIEW_REQUIRED")
		if hasDiagnostic(r, "KET_RULE_COVERAGE_SINGLE_DIMENSION") || hasDiagnostic(r, "KET_RULE_COVERAGE_TRIVIAL") {
			t.Fatalf("unexpected trivial/single-dimension warning: %+v", r.Diagnostics)
		}
	})

	t.Run("external repo without data contracts emits KET_CONTRACTS_UNDECLARED", func(t *testing.T) {
		root := setupV2RulesProject(t, []map[string]any{
			{"id": "entitlements", "owners": []string{"@owner"}},
		})
		editJSON(t, filepath.Join(root, defaultKnowledgeDir), configFile, func(c map[string]any) {
			c["repositories"] = []map[string]any{
				{"id": "biz-app", "role": "service", "location": "external"},
			}
		})
		r, _ := run(t, root, 0, "validate", "--json")
		if got := findCheck(t, r, "contracts"); got != "WARN" {
			t.Fatalf("contracts check = %q, want WARN; diagnostics: %+v", got, r.Diagnostics)
		}
		expectDiagnosticSeverity(t, r, "KET_CONTRACTS_UNDECLARED", "WARNING")

		// Declaring a contract clears KET_CONTRACTS_UNDECLARED.
		testgit.Write(t, root, ".ket/contracts/data/seat_table.md", "# Seat Table\n")
		testgit.Write(t, root, ".ket/contracts/data/seat_table.meta.json", `{
  "schema_version": 2,
  "contract_id": "seat_table",
  "document": "seat_table.md",
  "kind": "data_table",
  "status": "recorded",
  "provenance": "written",
  "tables": [{"name": "enterprise_seat"}],
  "owner_repository": "biz-app",
  "owners": ["@owner"],
  "declared_writers": [{"repository_id": "biz-app"}],
  "declared_readers": [{"repository_id": "biz-app"}],
  "capabilities": ["entitlements"],
  "change_rules": "Notify owners before schema changes."
}`)
		r, _ = run(t, root, 0, "validate", "--json")
		if got := findCheck(t, r, "contracts"); got != "PASS" {
			t.Fatalf("contracts check after declaration = %q, want PASS; diagnostics: %+v", got, r.Diagnostics)
		}
		if hasDiagnostic(r, "KET_CONTRACTS_UNDECLARED") {
			t.Fatalf("KET_CONTRACTS_UNDECLARED should clear once a contract exists: %+v", r.Diagnostics)
		}
	})
}

func TestContextSurfacesReadinessNoticesForReplayBlindSpots(t *testing.T) {
	root := setupV2ContextRepo(t)
	testgit.Write(t, root, ".ket/references/subscription/index.md", "[Rules](rules.md)\n")
	testgit.Write(t, root, ".ket/references/subscription/rules.md", "# Subscription Rules\n\nBody.\n")
	testgit.Write(t, root, ".ket/references/subscription/rules.meta.json", `{
  "schema_version": 2,
  "document": "rules.md",
  "capability": "subscription",
  "owners": ["@alice"],
  "status": "recorded",
  "provenance": "written",
  "sources": [{"type": "doc", "ref": "docs/spec.md"}],
  "coverage_check": false
}`)
	run(t, root, 0, "task", "init", "001-replay-check", "--owner", "@alice", "--json")
	editJSON(t, root, ".ket/iterations/001-replay-check/iteration.json", func(rec map[string]any) {
		rec["related_capabilities"] = []string{"subscription"}
	})
	commit(t, root, "replay baseline with blind spots")

	r, _ := run(t, root, 0, "context", "--task", "001-replay-check", "--json")
	summary := r.Result["summary"].(map[string]any)
	if got := summary["rule_coverage_summary"]; got != "disabled (0/1 recorded rule(s))" {
		t.Fatalf("rule_coverage_summary = %v, want disabled (0/1 recorded rule(s))", got)
	}
	rawNotices, ok := summary["readiness_notices"].([]any)
	if !ok || len(rawNotices) < 3 {
		t.Fatalf("expected >=3 readiness notices (coverage disabled, no contracts, no verified_against), got %+v", summary["readiness_notices"])
	}

	_, md := run(t, root, 0, "context", "--task", "001-replay-check", "--format", "markdown")
	for _, want := range []string{
		"- Rule coverage: disabled (0/1 recorded rule(s))",
		"- Readiness notices:",
		"Rule coverage check disabled",
		"No data contracts linked",
		"Missing verified_against",
	} {
		if !strings.Contains(md, want) {
			t.Fatalf("context markdown missing %q:\n%s", want, md)
		}
	}

	// Resolving all three readiness blind spots clears readiness_notices.
	sha40 := strings.Repeat("a", 40)
	testgit.Write(t, root, ".ket/contracts/data/sub_tbl.md", "# Sub Table\n")
	testgit.Write(t, root, ".ket/contracts/data/sub_tbl.meta.json", `{
  "schema_version": 2,
  "contract_id": "sub_tbl",
  "document": "sub_tbl.md",
  "kind": "data_table",
  "status": "recorded",
  "provenance": "written",
  "tables": [{"name": "subscriptions"}],
  "owner_repository": "billing-svc",
  "owners": ["@alice"],
  "declared_writers": [{"repository_id": "billing-svc"}],
  "declared_readers": [{"repository_id": "billing-svc"}],
  "capabilities": ["subscription"],
  "change_rules": "Notify owners."
}`)
	testgit.Write(t, root, ".ket/references/subscription/rules.meta.json", `{
  "schema_version": 2,
  "document": "rules.md",
  "capability": "subscription",
  "owners": ["@alice"],
  "status": "recorded",
  "provenance": "written",
  "sources": [{"type": "doc", "ref": "docs/spec.md"}],
  "contracts": ["sub_tbl"],
  "verified_against": [{"repository_id": "billing-svc", "revision": "`+sha40+`", "verified_on": "2026-12-03"}],
  "coverage_check": true,
  "dimensions": {
    "channel": ["app", "web"],
    "state": ["active", "future"]
  },
  "scenarios": [
    {"id": "active", "status": "defined", "when": {"channel": "*", "state": "active"}, "sources": [{"type": "doc", "ref": "docs/spec.md"}]},
    {"id": "future", "status": "undefined", "when": {"channel": "*", "state": "future"}}
  ]
}`)
	commit(t, root, "resolve readiness blind spots")

	r, _ = run(t, root, 0, "context", "--task", "001-replay-check", "--json")
	summary = r.Result["summary"].(map[string]any)
	if got := summary["rule_coverage_summary"]; got != "enabled (1/1 recorded rule(s))" {
		t.Fatalf("rule_coverage_summary = %v, want enabled (1/1 recorded rule(s))", got)
	}
	if notices, exists := summary["readiness_notices"]; exists && len(notices.([]any)) > 0 {
		t.Fatalf("expected readiness_notices to clear, got %+v", notices)
	}
}

func TestScanPathKindAndRuntimeOnlyFilter(t *testing.T) {
	temporaryConfig(t, t.TempDir())
	knowledgeRoot := testgit.Init(t, "sha1")
	run(t, knowledgeRoot, 0, "setup", "--yes", "--project-id", "scan-noise")

	appDir := testgit.Init(t, "sha1")
	testgit.Write(t, appDir, "dal/dao/seat_overview.go", "package dao\nfunc Q() string { return \"SELECT * FROM enterprise_seat WHERE tenant_id = ?\" }\n")
	testgit.Write(t, appDir, "dal/dao/seat_overview_test.go", "package dao\n// SELECT * FROM enterprise_seat\n")
	testgit.Write(t, appDir, "docs/specs/seat-reclaim.md", "# Spec\n\nReads `enterprise_seat`.\n")
	testgit.Write(t, appDir, "docs/sql/enterprise_migration.sql", "CREATE TABLE enterprise_seat (id BIGINT PRIMARY KEY);\n")
	appSHA := commit(t, appDir, "app snapshot")

	editJSON(t, filepath.Join(knowledgeRoot, defaultKnowledgeDir), configFile, func(c map[string]any) {
		c["repositories"] = []map[string]any{
			{"id": "app", "role": "service", "location": "external"},
		}
		c["scan"] = map[string]any{
			"table_sources": []map[string]any{
				{"repository": "app", "globs": []string{"docs/sql/*.sql"}},
			},
		}
	})
	knowledgeSHA := commit(t, knowledgeRoot, "scan config")

	// Default scan includes runtime, test, doc, and tags each match with path_kind.
	rAll, _ := run(t, knowledgeRoot, 0, "scan",
		"--knowledge-rev", knowledgeSHA,
		"--repo", "app",
		"--repo-path", "app="+appDir,
		"--rev", "app="+appSHA,
		"--table", "enterprise_seat",
		"--json",
	)
	tblAll := findScanTable(t, rAll, "enterprise_seat")
	kindByPath := map[string]string{}
	for _, raw := range tblAll["matches"].([]any) {
		m := raw.(map[string]any)
		kindByPath[m["path"].(string)] = m["path_kind"].(string)
	}
	wantKinds := map[string]string{
		"dal/dao/seat_overview.go":         "runtime",
		"dal/dao/seat_overview_test.go":    "test",
		"docs/specs/seat-reclaim.md":       "doc",
		"docs/sql/enterprise_migration.sql": "runtime",
	}
	for p, want := range wantKinds {
		if kindByPath[p] != want {
			t.Fatalf("path_kind[%q] = %q, want %q (all: %+v)", p, kindByPath[p], want, kindByPath)
		}
	}

	// --runtime-only drops docs and tests while keeping runtime code and configured table_sources,
	// and transparently records runtime_only_filter in omitted.
	rRuntime, _ := run(t, knowledgeRoot, 0, "scan",
		"--knowledge-rev", knowledgeSHA,
		"--repo", "app",
		"--repo-path", "app="+appDir,
		"--rev", "app="+appSHA,
		"--table", "enterprise_seat",
		"--runtime-only",
		"--json",
	)
	tblRuntime := findScanTable(t, rRuntime, "enterprise_seat")
	var keptPaths []string
	for _, raw := range tblRuntime["matches"].([]any) {
		m := raw.(map[string]any)
		keptPaths = append(keptPaths, m["path"].(string))
	}
	slices.Sort(keptPaths)
	wantKept := []string{"dal/dao/seat_overview.go", "docs/sql/enterprise_migration.sql"}
	if !slices.Equal(keptPaths, wantKept) {
		t.Fatalf("--runtime-only kept paths = %v, want %v", keptPaths, wantKept)
	}
	omitted := rRuntime.Result["omitted"].([]any)
	foundFilterOmission := false
	for _, raw := range omitted {
		om := raw.(map[string]any)
		if om["reason"] == "runtime_only_filter" && om["count"].(float64) == 2 {
			foundFilterOmission = true
		}
	}
	if !foundFilterOmission {
		t.Fatalf("expected runtime_only_filter omission with count=2, got %+v", omitted)
	}
}

func TestSetupV2EmbedsUpgradedReviewProbesAndTemplates(t *testing.T) {
	root := testgit.Init(t, "sha1")
	run(t, root, 0, "setup", "--yes", "--project-id", "probes-demo", "--json")

	reviewSkill := read(t, root, ".ket/skills/review/SKILL.md")
	for _, term := range []string{
		"Spec-to-Baseline Code & DDL Audit",
		"P1 · 归属隔离与查询基数（Ownership Isolation & Query Cardinality）",
		"P2 · 落库真实值、时间精度与软删语义（Stored Values, Time Precision & Soft-Delete Semantics）",
		"P3 · 时效/生命周期状态与事务锁纪律（Temporal/Lifecycle States & Transaction Lock Discipline）",
		"P4 · 异常降级路径与对称路径一致性（Error/Degradation Paths & Symmetric Path Consistency）",
		"Evidence Gate",
		"--runtime-only",
		"KET_RULE_COVERAGE_DISABLED",
		"KET_CONTRACTS_UNDECLARED",
	} {
		if !strings.Contains(reviewSkill, term) {
			t.Errorf("review/SKILL.md missing upgraded guidance %q", term)
		}
	}

	contractTmpl := read(t, root, ".ket/templates/contract/contract-id.md")
	for _, term := range []string{
		"归属与隔离键（Ownership & Isolation Key）",
		"唯一键与 1:N 基数（Unique Keys & 1:N Cardinality）",
		"落库真实枚举/状态值（Actual Stored Enum/Status Values）",
		"时间字段精度与 `NULL` 语义（Timestamp Column Precision & `NULL` Semantics）",
		"软删与共存规则（Soft-Delete & Coexistence Rules）",
	} {
		if !strings.Contains(contractTmpl, term) {
			t.Errorf("contract-id.md template missing %q", term)
		}
	}

	rulesMeta := read(t, root, ".ket/templates/rules/rules.meta.json")
	if !strings.Contains(rulesMeta, `"coverage_check": true`) || !strings.Contains(rulesMeta, `"subject_state"`) {
		t.Errorf("rules.meta.json template should default to orthogonal dimensions with coverage_check: true:\n%s", rulesMeta)
	}
}

func expectDiagnosticSeverity(t *testing.T, r v2.Response, code, severity string) {
	t.Helper()
	for _, d := range r.Diagnostics {
		if d.Code == code && d.Severity == severity {
			return
		}
	}
	t.Fatalf("expected diagnostic %s (%s), got %+v", code, severity, r.Diagnostics)
}
