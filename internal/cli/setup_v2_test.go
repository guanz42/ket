package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"ket/internal/testgit"
	"ket/schemas/v1"
)

func TestSetupV2ScaffoldsDirectoriesTemplatesAndReviewSkill(t *testing.T) {
	root := testgit.Init(t, "sha1")

	// Dry-run plans the v2 directories, entrypoints (including review/SKILL.md), and five object templates.
	plan, _ := run(t, root, 0, "setup", "--yes", "--dry-run", "--project-id", "v2-app", "--json")
	resultField(t, plan, "outcome", "planned")
	plannedPaths := map[string]string{}
	for _, raw := range plan.Result["operations"].([]any) {
		op := raw.(map[string]any)
		plannedPaths[op["path"].(string)] = op["action"].(string)
	}
	wantCreate := []string{
		"knowledge/questions",
		"knowledge/contracts/data",
		"SKILL.md",
		"knowledge/SKILL.md",
		"development/SKILL.md",
		"review/SKILL.md",
		"knowledge/templates/rules/rules.md",
		"knowledge/templates/rules/rules.meta.json",
		"knowledge/templates/question/Q-000.md",
		"knowledge/templates/question/Q-000.meta.json",
		"knowledge/templates/decision/ADR-001.md",
		"knowledge/templates/decision/ADR-001.meta.json",
		"knowledge/templates/contract/contract-id.md",
		"knowledge/templates/contract/contract-id.meta.json",
		"knowledge/templates/task/00-index.md",
		"knowledge/templates/task/00-knowledge-changes.md",
		"knowledge/templates/task/iteration.json",
		"ket.json",
	}
	for _, p := range wantCreate {
		if plannedPaths[p] != "create" {
			t.Fatalf("dry-run operation for %q = %q, want create", p, plannedPaths[p])
		}
	}

	// Real setup creates everything cleanly.
	r, _ := run(t, root, 0, "setup", "--yes", "--project-id", "v2-app", "--json")
	resultField(t, r, "outcome", "created")

	// Verify ket.json has v2 defaults including review/SKILL.md.
	var cfg configuration
	if err := json.Unmarshal([]byte(read(t, root, configFile)), &cfg); err != nil {
		t.Fatalf("unmarshal ket.json: %v", err)
	}
	if cfg.Knowledge.Questions != "knowledge/questions" {
		t.Fatalf("questions_directory = %q, want knowledge/questions", cfg.Knowledge.Questions)
	}
	if cfg.Knowledge.Contracts != "knowledge/contracts/data" {
		t.Fatalf("contracts_directory = %q, want knowledge/contracts/data", cfg.Knowledge.Contracts)
	}
	wantEntrypoints := []string{"SKILL.md", "knowledge/SKILL.md", "development/SKILL.md", "review/SKILL.md"}
	if !slices.Equal(cfg.Knowledge.Entrypoints, wantEntrypoints) {
		t.Fatalf("entrypoints = %v, want %v", cfg.Knowledge.Entrypoints, wantEntrypoints)
	}

	// Verify new directories exist.
	for _, dir := range []string{"knowledge/questions", "knowledge/contracts/data"} {
		info, err := os.Stat(filepath.Join(root, dir))
		if err != nil || !info.IsDir() {
			t.Fatalf("expected directory %q to exist: %v", dir, err)
		}
	}

	// Verify Skill contents cover required v2 workflows.
	skillChecks := map[string][]string{
		"SKILL.md": {
			"v2-app",
			"knowledge/SKILL.md",
			"development/SKILL.md",
			"review/SKILL.md",
			"knowledge/templates/",
			"ket.json",
		},
		"knowledge/SKILL.md": {
			"written",
			"oral_recorded",
			"code_derived",
			"ai_draft",
			"written_back_to",
			"no_update_needed",
			"deferred",
			"ket validate",
			"ket doctor",
			"ket stale",
		},
		"development/SKILL.md": {
			"Q-",
			"interim_assumption",
			"PR",
			"oral",
			"meeting",
			"chat",
			"other",
			"ket context",
			"ket validate",
		},
		"review/SKILL.md": {
			"ket context",
			"ket validate",
			"--as-of",
			"ket scan",
			"ket impact",
			"ai_draft",
			"owner",
			"due",
		},
	}
	for file, terms := range skillChecks {
		body := read(t, root, file)
		for _, term := range terms {
			if !strings.Contains(body, term) {
				t.Errorf("%s missing expected term %q", file, term)
			}
		}
	}

	// Validate all five JSON templates directly against compiled v2 JSON schemas.
	contracts, err := v1.Compile()
	if err != nil {
		t.Fatal(err)
	}
	schemaTemplates := []struct {
		path   string
		schema string
	}{
		{"knowledge/templates/rules/rules.meta.json", v1.Rules},
		{"knowledge/templates/question/Q-000.meta.json", v1.Question},
		{"knowledge/templates/decision/ADR-001.meta.json", v1.ADR},
		{"knowledge/templates/contract/contract-id.meta.json", v1.Contract},
		{"knowledge/templates/task/iteration.json", v1.Iteration},
	}
	for _, tc := range schemaTemplates {
		data := []byte(read(t, root, tc.path))
		if err := contracts.Validate(tc.schema, data); err != nil {
			t.Errorf("template %s failed schema %s: %v", tc.path, tc.schema, err)
		}
	}

	// Verify Markdown template skeletons are non-empty and match docs/spec-v2.md sections.
	mdTemplates := map[string][]string{
		"knowledge/templates/rules/rules.md":          {"Q-ID", "|"},
		"knowledge/templates/question/Q-000.md":       {"Q-000", "PR"},
		"knowledge/templates/decision/ADR-001.md":     {"ADR-001"},
		"knowledge/templates/contract/contract-id.md": {"DDL", "owner"},
		"knowledge/templates/task/00-index.md":        {"00-knowledge-changes.md"},
		"knowledge/templates/task/00-knowledge-changes.md": {"closure"},
	}
	for file, terms := range mdTemplates {
		body := read(t, root, file)
		for _, term := range terms {
			if !strings.Contains(strings.ToLower(body), strings.ToLower(term)) {
				t.Errorf("template %s missing expected content %q", file, term)
			}
		}
	}

	// Commit freshly scaffolded project: validate passes cleanly and doctor reports READY + EMPTY.
	commit(t, root, "initial v2 setup")
	val, _ := run(t, root, 0, "validate", "--json")
	summary := val.Result["summary"].(map[string]any)
	if summary["errors"].(float64) != 0 || summary["warnings"].(float64) != 0 || summary["review_required"].(float64) != 0 {
		t.Fatalf("fresh v2 setup had unexpected validate summary: %+v (%+v)", summary, val.Diagnostics)
	}
	doc, _ := run(t, root, 0, "doctor", "--json")
	resultField(t, doc, "environment_state", "READY")
	resultField(t, doc, "knowledge_readiness", "EMPTY")

	// Repeating ket setup on an already-configured v2 project returns already_configured with zero modifications.
	again, _ := run(t, root, 0, "setup", "--yes", "--json")
	resultField(t, again, "outcome", "already_configured")
	if dirty := testgit.Run(t, root, "status", "--porcelain"); dirty != "" {
		t.Fatalf("repeated setup modified files in v2 project: %s", dirty)
	}
}

func TestSetupV2RepeatedSetupOnV1ProjectWithoutEntrypointsField(t *testing.T) {
	root := testgit.Init(t, "sha1")
	v1Cfg := v1ConfigJSON() + "\n"
	testgit.Write(t, root, configFile, v1Cfg)
	testgit.Write(t, root, "SKILL.md", "# Legacy Root Skill\n")
	testgit.Write(t, root, "knowledge/SKILL.md", "# Legacy Knowledge Skill\n")
	testgit.Write(t, root, "development/SKILL.md", "# Legacy Development Skill\n")
	commit(t, root, "v1 project omitting entrypoints")

	// Existing v1 configs omitting entrypoints must NOT require review/SKILL.md.
	run(t, root, 0, "validate", "--json")
	doc, _ := run(t, root, 0, "doctor", "--json")
	resultField(t, doc, "environment_state", "READY")

	// Repeating ket setup returns already_configured and touches zero files.
	r, _ := run(t, root, 0, "setup", "--yes", "--json")
	resultField(t, r, "outcome", "already_configured")
	if read(t, root, configFile) != v1Cfg {
		t.Fatal("repeated setup modified v1 ket.json")
	}
	for _, absent := range []string{"review/SKILL.md", "knowledge/templates/rules/rules.md", "knowledge/questions", "knowledge/contracts/data"} {
		if _, err := os.Stat(filepath.Join(root, absent)); !os.IsNotExist(err) {
			t.Fatalf("repeated setup created %q on v1 project: %v", absent, err)
		}
	}
	if dirty := testgit.Run(t, root, "status", "--porcelain"); dirty != "" {
		t.Fatalf("repeated setup left v1 worktree dirty: %s", dirty)
	}
}

func TestSetupV2EndToEndInstantiateAllFiveTemplates(t *testing.T) {
	root := testgit.Init(t, "sha1")
	run(t, root, 0, "setup", "--yes", "--project-id", "e2e-v2", "--json")

	// Declare the billing capability in ket.json while leaving policy.public_ref null.
	editJSON(t, root, configFile, func(c map[string]any) {
		c["capabilities"] = []map[string]any{
			{"id": "billing", "owners": []string{"@alice"}, "description": "Subscription billing"},
		}
	})

	// 1. Instantiate Capability Rules from knowledge/templates/rules/
	testgit.Write(t, root, "knowledge/references/billing/index.md", "# Billing\n\n- [Billing Rules](rules.md)\n")
	testgit.Write(t, root, "knowledge/references/billing/rules.md", read(t, root, "knowledge/templates/rules/rules.md"))
	testgit.Write(t, root, "knowledge/references/billing/rules.meta.json", read(t, root, "knowledge/templates/rules/rules.meta.json"))
	editJSON(t, root, "knowledge/references/billing/rules.meta.json", func(m map[string]any) {
		m["capability"] = "billing"
		m["owners"] = []string{"@alice"}
		m["status"] = "recorded"
		m["contracts"] = []string{"billing-ledger"}
		m["coverage_check"] = true
	})

	// 2. Instantiate Open Question from knowledge/templates/question/
	testgit.Write(t, root, "knowledge/questions/Q-001.md", strings.ReplaceAll(read(t, root, "knowledge/templates/question/Q-000.md"), "Q-000", "Q-001"))
	testgit.Write(t, root, "knowledge/questions/Q-001.meta.json", read(t, root, "knowledge/templates/question/Q-000.meta.json"))
	editJSON(t, root, "knowledge/questions/Q-001.meta.json", func(m map[string]any) {
		m["question_id"] = "Q-001"
		m["document"] = "Q-001.md"
		m["capability"] = "billing"
		m["owner"] = "@alice"
		m["source_task"] = "billing-v2"
		m["due"] = "2026-06-15"
	})

	// 3. Instantiate Decision Record (ADR) from knowledge/templates/decision/
	testgit.Write(t, root, "knowledge/decisions/ADR-001.md", read(t, root, "knowledge/templates/decision/ADR-001.md"))
	testgit.Write(t, root, "knowledge/decisions/ADR-001.meta.json", read(t, root, "knowledge/templates/decision/ADR-001.meta.json"))
	editJSON(t, root, "knowledge/decisions/ADR-001.meta.json", func(m map[string]any) {
		m["capabilities"] = []string{"billing"}
		m["contracts"] = []string{"billing-ledger"}
	})

	// 4. Instantiate Data Contract from knowledge/templates/contract/
	testgit.Write(t, root, "knowledge/contracts/data/billing-ledger.md", read(t, root, "knowledge/templates/contract/contract-id.md"))
	testgit.Write(t, root, "knowledge/contracts/data/billing-ledger.meta.json", read(t, root, "knowledge/templates/contract/contract-id.meta.json"))
	editJSON(t, root, "knowledge/contracts/data/billing-ledger.meta.json", func(m map[string]any) {
		m["contract_id"] = "billing-ledger"
		m["document"] = "billing-ledger.md"
		m["status"] = "recorded"
		m["owners"] = []string{"@alice"}
		m["capabilities"] = []string{"billing"}
		m["tables"] = []map[string]any{
			{"name": "billing_ledger", "description": "Billing ledger entries"},
		}
	})

	// 5. Instantiate Task from knowledge/templates/task/
	testgit.Write(t, root, "knowledge/iterations/billing-v2/00-index.md", read(t, root, "knowledge/templates/task/00-index.md"))
	testgit.Write(t, root, "knowledge/iterations/billing-v2/00-knowledge-changes.md", read(t, root, "knowledge/templates/task/00-knowledge-changes.md"))
	testgit.Write(t, root, "knowledge/iterations/billing-v2/iteration.json", read(t, root, "knowledge/templates/task/iteration.json"))
	editJSON(t, root, "knowledge/iterations/billing-v2/iteration.json", func(m map[string]any) {
		m["task_slug"] = "billing-v2"
		m["title"] = "Billing v2 rollout"
		m["related_capabilities"] = []string{"billing"}
		m["related_contracts"] = []string{"billing-ledger"}
		m["related_questions"] = []string{"Q-001"}
	})

	commit(t, root, "instantiate all five v2 templates")

	// ket validate passes with 0 errors.
	val, _ := run(t, root, 0, "validate", "--as-of", "2026-06-10", "--json")
	summary := val.Result["summary"].(map[string]any)
	if summary["errors"].(float64) != 0 {
		t.Fatalf("validate reported errors: %+v", val.Diagnostics)
	}
	run(t, root, 0, "validate", "--task", "billing-v2", "--as-of", "2026-06-10", "--json")

	// ket doctor reaches USABLE without policy.public_ref!
	doc, _ := run(t, root, 0, "doctor", "--json")
	resultField(t, doc, "environment_state", "READY")
	resultField(t, doc, "knowledge_readiness", "USABLE")
	resultField(t, doc, "public_revision", nil)

	// ket context renders cleanly in markdown and JSON.
	ctxResp, _ := run(t, root, 0, "context", "--task", "billing-v2", "--json")
	if ctxResp.Status != "completed" && ctxResp.Status != "completed_with_issues" {
		t.Fatalf("unexpected context status: %q", ctxResp.Status)
	}
	foundEntry := false
	for _, raw := range ctxResp.Result["items"].([]any) {
		item := raw.(map[string]any)
		if item["path"] == "review/SKILL.md" {
			foundEntry = true
		}
	}
	if !foundEntry {
		t.Fatalf("context items did not include review/SKILL.md: %+v", ctxResp.Result["items"])
	}
	_, md := run(t, root, 0, "context", "--task", "billing-v2", "--format", "markdown")
	if !strings.Contains(md, "billing") || !strings.Contains(md, "knowledge/references/billing/rules.md") {
		t.Fatalf("context markdown missing expected billing rule reference:\n%s", md)
	}
}

func TestSetupV2ReusesExistingCustomTemplateWithoutOverwriting(t *testing.T) {
	root := testgit.Init(t, "sha1")
	const custom = "# Custom Team Rule Template\n"
	testgit.Write(t, root, "knowledge/templates/rules/rules.md", custom)

	plan, _ := run(t, root, 0, "setup", "--yes", "--dry-run", "--json")
	action := ""
	for _, raw := range plan.Result["operations"].([]any) {
		op := raw.(map[string]any)
		if op["path"] == "knowledge/templates/rules/rules.md" {
			action = op["action"].(string)
		}
	}
	if action != "reuse" {
		t.Fatalf("existing template action = %q, want reuse", action)
	}

	run(t, root, 0, "setup", "--yes", "--json")
	if got := read(t, root, "knowledge/templates/rules/rules.md"); got != custom {
		t.Fatalf("setup overwrote existing custom template: got %q", got)
	}
}

func TestAgentIntegrationDocsCoverCodexAndClaudeCode(t *testing.T) {
	guidePath := filepath.Join("..", "..", "docs", "agent-integration.md")
	data, err := os.ReadFile(guidePath)
	if err != nil {
		t.Fatalf("read %s: %v", guidePath, err)
	}
	body := string(data)
	required := []string{
		"Codex",
		"AGENTS.md",
		"Claude Code",
		"CLAUDE.md",
		"knowledge/SKILL.md",
		"development/SKILL.md",
		"review/SKILL.md",
		"knowledge/templates/",
		"ket setup",
		"ket doctor",
		"ket task init",
		"ket context",
		"ket validate",
		"--as-of",
		"ket scan",
		"ket impact",
		"ket stale",
	}
	for _, term := range required {
		if !strings.Contains(body, term) {
			t.Errorf("docs/agent-integration.md missing required section/term %q", term)
		}
	}
}
