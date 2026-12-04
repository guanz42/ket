package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"ket/internal/testgit"
	"ket/schemas/v2"
)

func TestSetupV2ScaffoldsDirectoriesTemplatesAndReviewSkill(t *testing.T) {
	root := testgit.Init(t, "sha1")
	ket := filepath.Join(root, defaultKnowledgeDir)

	// Dry-run plans the unified .ket/ directories, entrypoints (including skills/review/SKILL.md), and five object templates without creating .ket/.
	plan, _ := run(t, root, 0, "setup", "--yes", "--dry-run", "--project-id", "v2-app", "--json")
	resultField(t, plan, "outcome", "planned")
	resultField(t, plan, "knowledge_prefix", ".ket")
	if _, err := os.Stat(ket); !os.IsNotExist(err) {
		t.Fatalf("dry-run created .ket directory: %v", err)
	}
	plannedPaths := map[string]string{}
	for _, raw := range plan.Result["operations"].([]any) {
		op := raw.(map[string]any)
		plannedPaths[op["path"].(string)] = op["action"].(string)
	}
	wantCreate := []string{
		"iterations",
		"references",
		"decisions",
		"questions",
		"contracts/data",
		"archive",
		"README.md",
		"skills/knowledge/SKILL.md",
		"skills/development/SKILL.md",
		"skills/review/SKILL.md",
		"templates/rules/rules.md",
		"templates/rules/rules.meta.json",
		"templates/question/Q-000.md",
		"templates/question/Q-000.meta.json",
		"templates/decision/ADR-001.md",
		"templates/decision/ADR-001.meta.json",
		"templates/contract/contract-id.md",
		"templates/contract/contract-id.meta.json",
		"templates/task/00-index.md",
		"templates/task/00-knowledge-changes.md",
		"templates/task/iteration.json",
		"ket.json",
	}
	for _, p := range wantCreate {
		if plannedPaths[p] != "create" {
			t.Fatalf("dry-run operation for %q = %q, want create", p, plannedPaths[p])
		}
	}

	// Real setup creates everything cleanly inside .ket/ with zero root clutter.
	r, _ := run(t, root, 0, "setup", "--yes", "--project-id", "v2-app", "--json")
	resultField(t, r, "outcome", "created")
	resultField(t, r, "knowledge_prefix", ".ket")
	for _, forbiddenRoot := range []string{"ket.json", "README.md", "knowledge", "development", "review"} {
		if _, err := os.Stat(filepath.Join(root, forbiddenRoot)); !os.IsNotExist(err) {
			t.Fatalf("setup unexpectedly created root entry %q: %v", forbiddenRoot, err)
		}
	}

	// Verify .ket/ket.json has v2 defaults under the unified .ket/ layout.
	var cfg configuration
	if err := json.Unmarshal([]byte(read(t, ket, configFile)), &cfg); err != nil {
		t.Fatalf("unmarshal ket.json: %v", err)
	}
	if cfg.Knowledge.Questions != "questions" {
		t.Fatalf("questions_directory = %q, want questions", cfg.Knowledge.Questions)
	}
	if cfg.Knowledge.Contracts != "contracts/data" {
		t.Fatalf("contracts_directory = %q, want contracts/data", cfg.Knowledge.Contracts)
	}
	wantEntrypoints := []string{"README.md", "skills/knowledge/SKILL.md", "skills/development/SKILL.md", "skills/review/SKILL.md"}
	if !slices.Equal(cfg.Knowledge.Entrypoints, wantEntrypoints) {
		t.Fatalf("entrypoints = %v, want %v", cfg.Knowledge.Entrypoints, wantEntrypoints)
	}

	// Verify new directories exist inside .ket/.
	for _, dir := range []string{"questions", "contracts/data"} {
		info, err := os.Stat(filepath.Join(ket, dir))
		if err != nil || !info.IsDir() {
			t.Fatalf("expected directory %q to exist: %v", dir, err)
		}
	}

	// Verify Skill contents cover required v2 workflows.
	skillChecks := map[string][]string{
		"README.md": {
			"v2-app",
			"skills/knowledge/SKILL.md",
			"skills/development/SKILL.md",
			"skills/review/SKILL.md",
			"templates/",
			"ket.json",
		},
		"skills/knowledge/SKILL.md": {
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
		"skills/development/SKILL.md": {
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
		"skills/review/SKILL.md": {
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
		body := read(t, ket, file)
		for _, term := range terms {
			if !strings.Contains(body, term) {
				t.Errorf("%s missing expected term %q", file, term)
			}
		}
	}

	// Validate all five JSON templates directly against compiled v2 JSON schemas.
	contracts, err := v2.Compile()
	if err != nil {
		t.Fatal(err)
	}
	schemaTemplates := []struct {
		path   string
		schema string
	}{
		{"templates/rules/rules.meta.json", v2.Rules},
		{"templates/question/Q-000.meta.json", v2.Question},
		{"templates/decision/ADR-001.meta.json", v2.ADR},
		{"templates/contract/contract-id.meta.json", v2.Contract},
		{"templates/task/iteration.json", v2.Iteration},
	}
	for _, tc := range schemaTemplates {
		data := []byte(read(t, ket, tc.path))
		if err := contracts.Validate(tc.schema, data); err != nil {
			t.Errorf("template %s failed schema %s: %v", tc.path, tc.schema, err)
		}
	}

	// Verify Markdown template skeletons are non-empty and match docs/spec-v2.md sections.
	mdTemplates := map[string][]string{
		"templates/rules/rules.md":               {"Q-ID", "|"},
		"templates/question/Q-000.md":            {"Q-000", "PR"},
		"templates/decision/ADR-001.md":          {"ADR-001"},
		"templates/contract/contract-id.md":      {"DDL", "owner"},
		"templates/task/00-index.md":             {"00-knowledge-changes.md"},
		"templates/task/00-knowledge-changes.md": {"closure"},
	}
	for file, terms := range mdTemplates {
		body := read(t, ket, file)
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
	resultField(t, doc, "knowledge_prefix", ".ket")

	// Repeating ket setup on an already-configured v2 project returns already_configured with zero modifications.
	again, _ := run(t, root, 0, "setup", "--yes", "--json")
	resultField(t, again, "outcome", "already_configured")
	if dirty := testgit.Run(t, root, "status", "--porcelain"); dirty != "" {
		t.Fatalf("repeated setup modified files in v2 project: %s", dirty)
	}
}

func TestSetupV2EndToEndInstantiateAllFiveTemplates(t *testing.T) {
	root := testgit.Init(t, "sha1")
	ket := filepath.Join(root, defaultKnowledgeDir)
	run(t, root, 0, "setup", "--yes", "--project-id", "e2e-v2", "--json")

	// Declare the billing capability in .ket/ket.json.
	editJSON(t, ket, configFile, func(c map[string]any) {
		c["capabilities"] = []map[string]any{
			{"id": "billing", "owners": []string{"@alice"}, "description": "Subscription billing"},
		}
	})

	// 1. Instantiate Capability Rules from .ket/templates/rules/
	testgit.Write(t, ket, "references/billing/index.md", "# Billing\n\n- [Billing Rules](rules.md)\n")
	testgit.Write(t, ket, "references/billing/rules.md", read(t, ket, "templates/rules/rules.md"))
	testgit.Write(t, ket, "references/billing/rules.meta.json", read(t, ket, "templates/rules/rules.meta.json"))
	editJSON(t, ket, "references/billing/rules.meta.json", func(m map[string]any) {
		m["capability"] = "billing"
		m["owners"] = []string{"@alice"}
		m["status"] = "recorded"
		m["contracts"] = []string{"billing-ledger"}
		m["coverage_check"] = true
	})

	// 2. Instantiate Open Question from .ket/templates/question/
	testgit.Write(t, ket, "questions/Q-001.md", strings.ReplaceAll(read(t, ket, "templates/question/Q-000.md"), "Q-000", "Q-001"))
	testgit.Write(t, ket, "questions/Q-001.meta.json", read(t, ket, "templates/question/Q-000.meta.json"))
	editJSON(t, ket, "questions/Q-001.meta.json", func(m map[string]any) {
		m["question_id"] = "Q-001"
		m["document"] = "Q-001.md"
		m["capability"] = "billing"
		m["owner"] = "@alice"
		m["source_task"] = "002-billing-v2"
		m["due"] = "2026-06-15"
	})

	// 3. Instantiate Decision Record (ADR) from .ket/templates/decision/
	testgit.Write(t, ket, "decisions/ADR-001.md", read(t, ket, "templates/decision/ADR-001.md"))
	testgit.Write(t, ket, "decisions/ADR-001.meta.json", read(t, ket, "templates/decision/ADR-001.meta.json"))
	editJSON(t, ket, "decisions/ADR-001.meta.json", func(m map[string]any) {
		m["capabilities"] = []string{"billing"}
		m["contracts"] = []string{"billing-ledger"}
	})

	// 4. Instantiate Data Contract from .ket/templates/contract/
	testgit.Write(t, ket, "contracts/data/billing-ledger.md", read(t, ket, "templates/contract/contract-id.md"))
	testgit.Write(t, ket, "contracts/data/billing-ledger.meta.json", read(t, ket, "templates/contract/contract-id.meta.json"))
	editJSON(t, ket, "contracts/data/billing-ledger.meta.json", func(m map[string]any) {
		m["contract_id"] = "billing-ledger"
		m["document"] = "billing-ledger.md"
		m["status"] = "recorded"
		m["owners"] = []string{"@alice"}
		m["capabilities"] = []string{"billing"}
		m["tables"] = []map[string]any{
			{"name": "billing_ledger", "description": "Billing ledger entries"},
		}
	})

	// 5. Instantiate Task from .ket/templates/task/
	testgit.Write(t, ket, "iterations/002-billing-v2/00-index.md", read(t, ket, "templates/task/00-index.md"))
	testgit.Write(t, ket, "iterations/002-billing-v2/00-knowledge-changes.md", read(t, ket, "templates/task/00-knowledge-changes.md"))
	testgit.Write(t, ket, "iterations/002-billing-v2/iteration.json", read(t, ket, "templates/task/iteration.json"))
	editJSON(t, ket, "iterations/002-billing-v2/iteration.json", func(m map[string]any) {
		m["task_slug"] = "002-billing-v2"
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
	run(t, root, 0, "validate", "--task", "002-billing-v2", "--as-of", "2026-06-10", "--json")

	// ket doctor reaches USABLE after committing a recorded rule.
	doc, _ := run(t, root, 0, "doctor", "--json")
	resultField(t, doc, "environment_state", "READY")
	resultField(t, doc, "knowledge_readiness", "USABLE")

	// ket context renders cleanly in markdown and JSON.
	ctxResp, _ := run(t, root, 0, "context", "--task", "002-billing-v2", "--json")
	if ctxResp.Status != "completed" && ctxResp.Status != "completed_with_issues" {
		t.Fatalf("unexpected context status: %q", ctxResp.Status)
	}
	foundEntry := false
	for _, raw := range ctxResp.Result["items"].([]any) {
		item := raw.(map[string]any)
		if item["path"] == "skills/review/SKILL.md" {
			foundEntry = true
		}
	}
	if !foundEntry {
		t.Fatalf("context items did not include skills/review/SKILL.md: %+v", ctxResp.Result["items"])
	}
	_, md := run(t, root, 0, "context", "--task", "002-billing-v2", "--format", "markdown")
	if !strings.Contains(md, "billing") || !strings.Contains(md, "references/billing/rules.md") {
		t.Fatalf("context markdown missing expected billing rule reference:\n%s", md)
	}
}

func TestSetupV2ReusesExistingCustomTemplateWithoutOverwriting(t *testing.T) {
	root := testgit.Init(t, "sha1")
	ket := filepath.Join(root, defaultKnowledgeDir)
	const custom = "# Custom Team Rule Template\n"
	testgit.Write(t, ket, "templates/rules/rules.md", custom)

	plan, _ := run(t, root, 0, "setup", "--yes", "--dry-run", "--json")
	action := ""
	for _, raw := range plan.Result["operations"].([]any) {
		op := raw.(map[string]any)
		if op["path"] == "templates/rules/rules.md" {
			action = op["action"].(string)
		}
	}
	if action != "reuse" {
		t.Fatalf("existing template action = %q, want reuse", action)
	}

	run(t, root, 0, "setup", "--yes", "--json")
	if got := read(t, ket, "templates/rules/rules.md"); got != custom {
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
		".ket/README.md",
		".ket/skills/knowledge/SKILL.md",
		".ket/skills/development/SKILL.md",
		".ket/skills/review/SKILL.md",
		".ket/templates/",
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

func TestSetupV2AndTaskInitGenerateChineseKnowledgeDocs(t *testing.T) {
	root := testgit.Init(t, "sha1")
	ket := filepath.Join(root, defaultKnowledgeDir)
	run(t, root, 0, "setup", "--yes", "--project-id", "zh-demo", "--json")

	// All four embedded Skills default to Simplified Chinese and keep protocol identifiers intact.
	chineseSkillChecks := map[string][]string{
		"README.md":                   {"内置 Skill", "Agent-Executed, Human-Decided", "单一真相源（SSOT）", "对象模板", "文档语言约定", "默认使用简体中文"},
		"skills/knowledge/SKILL.md":   {"Knowledge Skill（知识建库与维护）", "默认使用简体中文", "严守来源纪律", "ADR 沉淀克制原则"},
		"skills/development/SKILL.md": {"Development Skill（任务研发与缺口跟踪）", "默认使用简体中文", "先行假设与 PR 引用", "ket task status"},
		"skills/review/SKILL.md":      {"Review Skill（评审前检查与风险发现）", "默认使用简体中文", "输出五段式评审前报告", "Agent-Executed, Human-Decided"},
	}
	for file, terms := range chineseSkillChecks {
		body := read(t, ket, file)
		for _, term := range terms {
			if !strings.Contains(body, term) {
				t.Errorf("%s missing Chinese guidance %q", file, term)
			}
		}
	}

	// All five Markdown object templates align with docs/spec-v2.md Chinese skeletons.
	chineseTemplateChecks := map[string][]string{
		"templates/rules/rules.md":               {"# 能力规则", "## 适用范围与状态流转", "## 决策表", "## 边界与异常", "## 跨能力约束", "## 来源与未知项"},
		"templates/question/Q-000.md":            {"## 场景与能力", "## 备选理解与影响", "## 先行实现与 PR 引用", "## 实际答复与回写位置"},
		"templates/decision/ADR-001.md":          {"## 背景与来源问题", "## 备选方案与取舍", "## 决定与依据", "## 受影响的场景与复核条件"},
		"templates/contract/contract-id.md":      {"# 数据契约", "## 表、归属仓与维护人（Owner）", "## 字段与状态语义", "## 读写场景", "## 变更通知与验证方式", "## 待复核项"},
		"templates/task/00-index.md":             {"[知识变更记录](00-knowledge-changes.md)", "iteration.json", "## 背景与范围补充", "## 实现取舍与上下文笔记"},
		"templates/task/00-knowledge-changes.md": {"# 知识变更记录", "closure.disposition", "## 可复用发现与回写理由", "## 遗留风险与后续跟进"},
	}
	for file, terms := range chineseTemplateChecks {
		body := read(t, ket, file)
		for _, term := range terms {
			if !strings.Contains(body, term) {
				t.Errorf("%s missing Chinese skeleton %q", file, term)
			}
		}
	}

	// ket task init generates Chinese 00-index.md and 00-knowledge-changes.md that pass ket validate.
	commit(t, root, "setup chinese ket workspace")
	run(t, root, 0, "task", "init", "001-zh-task", "--title", "中文任务验证", "--json")

	indexBody := read(t, ket, "iterations/001-zh-task/00-index.md")
	if !strings.Contains(indexBody, "[知识变更记录](00-knowledge-changes.md)") {
		t.Fatalf("task init 00-index.md missing Chinese link:\n%s", indexBody)
	}
	changesBody := read(t, ket, "iterations/001-zh-task/00-knowledge-changes.md")
	if !strings.Contains(changesBody, "# 知识变更记录") || !strings.Contains(changesBody, "closure") {
		t.Fatalf("task init 00-knowledge-changes.md missing expected Chinese scaffold:\n%s", changesBody)
	}

	val, _ := run(t, root, 0, "validate", "--task", "001-zh-task", "--json")
	summary := val.Result["summary"].(map[string]any)
	if summary["errors"].(float64) != 0 {
		t.Fatalf("validate failed on Chinese task init output: %+v", val.Diagnostics)
	}

	// Verify checkSetupNavigation still detects mismatched project IDs with the Chinese SKILL.md template.
	if err := os.Remove(filepath.Join(ket, configFile)); err != nil {
		t.Fatal(err)
	}
	conflict, _ := run(t, root, 1, "setup", "--yes", "--project-id", "other-project", "--json")
	if !hasDiagnostic(conflict, "KET_SETUP_CONFLICT") {
		t.Fatalf("expected KET_SETUP_CONFLICT for mismatched project ID on Chinese SKILL.md, got %+v", conflict.Diagnostics)
	}
}
