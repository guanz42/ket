package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ket/internal/testgit"
)

func TestImpactWorktreeDefaultBaseAndHumanOutput(t *testing.T) {
	t.Parallel()
	root := setupScaffoldProject(t, false)
	addImpactRule(t, root, "main", "src/**")
	headSHA := commit(t, root, "add impact rule")

	// Without --worktree, omitting --base still fails with exit 2.
	run(t, root, 2, "impact", "--json")

	// Create one mapped file and two unmapped files in worktree.
	testgit.Write(t, root, "src/app.go", "package src\n")
	testgit.Write(t, root, "scripts/deploy.sh", "#!/bin/sh\n")
	testgit.Write(t, root, "Makefile", "all:\n")

	// --worktree without --base defaults to HEAD and records transparent JSON metadata.
	r, _ := run(t, root, 0, "impact", "--worktree", "--json")
	if r.Result["base_requested_revision"] != nil {
		t.Fatalf("base_requested_revision = %#v, want nil when omitted", r.Result["base_requested_revision"])
	}
	resultField(t, r, "base_revision_source", "head")
	resultField(t, r, "base_revision", headSHA)
	resultField(t, r, "mapping_coverage", "PARTIAL")

	// Explicit --base takes precedence and records base_revision_source=explicit.
	rExp, _ := run(t, root, 0, "impact", "--base", "HEAD", "--worktree", "--json")
	resultField(t, rExp, "base_requested_revision", "HEAD")
	resultField(t, rExp, "base_revision_source", "explicit")
	resultField(t, rExp, "base_revision", headSHA)

	// Human-readable text output lists unmapped files and next steps.
	_, text := run(t, root, 0, "impact", "--worktree")
	for _, want := range []string{
		"main impact | 3 paths | mapping PARTIAL",
		"Unmapped files (2):",
		"  - Makefile",
		"  - scripts/deploy.sh",
		"Next steps:",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("impact text missing %q:\n%s", want, text)
		}
	}
}

func TestValidateWorktreeDefaultAsOfAndHumanOutput(t *testing.T) {
	t.Parallel()
	root := setupScaffoldProject(t, false)
	ket := filepath.Join(root, defaultKnowledgeDir)
	// Make Q-001 overdue in worktree and commit.
	testgit.Write(t, ket, "questions/Q-001.meta.json", `{
  "schema_version": 2,
  "question_id": "Q-001",
  "document": "Q-001.md",
  "capability": "billing",
  "status": "open",
  "raised_by": "@alice",
  "raised_on": "2026-01-01",
  "owner": "@alice",
  "due": "2026-01-10"
}
`)
	commit(t, root, "overdue open question")

	// Worktree default uses local today and surfaces grouped review checks + next steps.
	_, wtText := run(t, root, 0, "validate")
	for _, want := range []string{
		"Validated worktree:",
		"Due-date check: as_of=",
		"(local_today)",
		"Review required: question_due_dates",
		"Next steps:",
	} {
		if !strings.Contains(wtText, want) {
			t.Fatalf("validate worktree text missing %q:\n%s", want, wtText)
		}
	}

	// Baseline without --as-of stays deterministic NOT_RUN and guides user to pass --as-of.
	rBase, _ := run(t, root, 0, "validate", "--scope", "baseline", "--json")
	if got := findCheck(t, rBase, "question_due_dates"); got != "NOT_RUN" {
		t.Fatalf("baseline question_due_dates = %q, want NOT_RUN", got)
	}
	_, baseText := run(t, root, 0, "validate", "--scope", "baseline")
	for _, want := range []string{
		"Validated baseline: 0 error(s), 0 warning(s), 0 for review",
		"Pass --as-of YYYY-MM-DD",
	} {
		if !strings.Contains(baseText, want) {
			t.Fatalf("validate baseline text missing %q:\n%s", want, baseText)
		}
	}
}

func TestStaleHumanReadableGroupingOutput(t *testing.T) {
	t.Parallel()
	root := setupScaffoldProject(t, false)
	ket := filepath.Join(root, defaultKnowledgeDir)
	cfgPath := filepath.Join(ket, "ket.json")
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
			"id":           "billing-src",
			"repository":   "main",
			"glob":         "src/billing/**",
			"capabilities": []string{"billing"},
			"contracts":    []string{},
			"reason":       "Billing source",
		},
		{
			"id":           "orders-src",
			"repository":   "main",
			"glob":         "src/orders/**",
			"capabilities": []string{},
			"contracts":    []string{"orders"},
			"reason":       "Orders source",
		},
	}
	cfgOut, _ := json.MarshalIndent(cfg, "", "  ")
	testgit.Write(t, ket, "ket.json", string(cfgOut)+"\n")
	testgit.Write(t, root, "src/billing/a.go", "package billing\n")
	testgit.Write(t, root, "src/orders/b.go", "package orders\n")
	testgit.Write(t, ket, "references/billing/rules.meta.json", `{
  "schema_version": 2,
  "document": "rules.md",
  "capability": "billing",
  "owners": ["@alice"],
  "status": "recorded",
  "provenance": "written",
  "sources": [{"type": "doc", "ref": "docs/billing.md"}],
  "verified_against": [{"repository_id": "main", "verified_on": "2026-12-03"}],
  "coverage_check": true,
  "dimensions": {"plan": ["standard"], "cycle": ["monthly"]},
  "scenarios": [
    {"id": "s1", "status": "defined", "when": {"plan": "standard", "cycle": "monthly"}, "sources": [{"type": "doc", "ref": "docs/billing.md"}]}
  ]
}
`)
	testgit.Write(t, ket, "contracts/data/orders.meta.json", `{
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
  "verified_against": [{"repository_id": "main", "verified_on": "2026-12-03"}]
}
`)
	commit(t, root, "baseline code and verified rules")

	// Modify only billing so billing is STALE_CANDIDATE while orders stays NO_MAPPED_CHANGE.
	testgit.Write(t, root, "src/billing/a.go", "package billing\n// modified\n")
	commit(t, root, "modify billing")

	_, text := run(t, root, 0, "stale")
	for _, want := range []string{
		"(1 stale candidate(s), 0 unknown, 1 up-to-date)",
		"Needs attention:",
		"capability_rule\tbilling",
		"samples=src/billing/a.go",
		"Up to date:",
		"data_contract\torders",
		"Next steps:",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("stale text missing %q:\n%s", want, text)
		}
	}
	if strings.Index(text, "Needs attention:") > strings.Index(text, "Up to date:") {
		t.Fatalf("expected Needs attention before Up to date:\n%s", text)
	}
}
