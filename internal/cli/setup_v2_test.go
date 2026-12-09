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

func TestSetupV2CreatesOnlyProjectKnowledge(t *testing.T) {
	t.Parallel()
	root := testgit.Init(t, "sha1")
	ket := filepath.Join(root, defaultKnowledgeDir)

	// Dry-run plans the project knowledge layout without writing files.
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
		"ket.json",
	}
	if len(plannedPaths) != len(wantCreate) {
		t.Fatalf("unexpected setup operations: %v", plannedPaths)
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
	for _, forbiddenRoot := range []string{"ket.json", "README.md", "knowledge", "development", "review", ".agents"} {
		if _, err := os.Stat(filepath.Join(root, forbiddenRoot)); !os.IsNotExist(err) {
			t.Fatalf("setup unexpectedly created root entry %q: %v", forbiddenRoot, err)
		}
	}

	for _, entry := range []string{"skills", "templates"} {
		if _, err := os.Stat(filepath.Join(ket, entry)); !os.IsNotExist(err) {
			t.Fatalf("setup unexpectedly created .ket/%s: %v", entry, err)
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
	wantEntrypoints := []string{"README.md"}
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

	const legacySkill = "skills/knowledge/SKILL.md"
	const customTemplate = "# Custom task template\n"
	const customSkill = "# Project-specific knowledge workflow\n"
	testgit.Write(t, ket, "templates/task/00-index.md", customTemplate)
	testgit.Write(t, ket, legacySkill, customSkill)
	editJSON(t, ket, configFile, func(c map[string]any) {
		c["knowledge"].(map[string]any)["entrypoints"] = []string{"README.md", legacySkill}
	})
	commit(t, root, "add a project workflow and custom template")

	again, _ := run(t, root, 0, "setup", "--yes", "--json")
	resultField(t, again, "outcome", "already_configured")
	if dirty := testgit.Run(t, root, "status", "--porcelain"); dirty != "" {
		t.Fatalf("repeated setup modified project files: %s", dirty)
	}
	run(t, root, 0, "validate", "--scope", "baseline")
	run(t, root, 0, "task", "init", "001-custom")
	if got := read(t, ket, "iterations/001-custom/00-index.md"); got != customTemplate {
		t.Fatalf("task init ignored custom template: got %q", got)
	}
	if got := read(t, ket, "iterations/001-custom/00-knowledge-changes.md"); !strings.Contains(got, "## 遗留风险与后续跟进") {
		t.Fatalf("task init omitted the Chinese scaffold heading: %s", got)
	}
}

func TestDefaultTemplateExamplesMatchSchemas(t *testing.T) {
	t.Parallel()
	cliTemplates := filepath.Join("..", "..", "skills")
	agentSkill := filepath.Join("..", "..", ".agents", "skills", "ket")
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
		base := cliTemplates
		if strings.HasPrefix(tc.path, "templates/rules/") || strings.HasPrefix(tc.path, "templates/contract/") {
			base = filepath.Join(agentSkill, "assets")
		}
		data := []byte(read(t, base, tc.path))
		if err := contracts.Validate(tc.schema, data); err != nil {
			t.Errorf("template %s failed schema %s: %v", tc.path, tc.schema, err)
		}
	}

}
