package cli

import (
	"bytes"
	"encoding/json"
	"regexp"
	"strings"
	"testing"

	"ket/internal/testgit"
	"ket/schemas/v2"
)

func testInvocation(t *testing.T) *invocation {
	t.Helper()
	contracts, err := v2.Compile()
	if err != nil {
		t.Fatal(err)
	}
	return &invocation{Context: t.Context(), contracts: contracts}
}

func minimalConfigJSON() string {
	return `{
  "schema_version": 2,
  "project": {"id": "minimal-config"},
  "knowledge": {
    "task_directory": "knowledge/iterations",
    "references_directory": "knowledge/references",
    "decisions_directory": "knowledge/decisions"
  },
  "repositories": [
    {"id": "main", "role": "service", "location": "self"}
  ],
  "impact_rules": [],
  "policy": {
    "require_git_isolation": false,
    "legacy_paths": ["knowledge/archive/**"]
  }
}`
}

func TestDecodeConfigDefaultsAndScanOptions(t *testing.T) {
	a := testInvocation(t)

	// Minimal configuration uses the default layout and scan limits.
	cfg, err := a.decodeConfig([]byte(minimalConfigJSON()))
	if err != nil {
		t.Fatalf("decode minimal config: %v", err)
	}
	if cfg.Knowledge.Questions != "knowledge/questions" {
		t.Fatalf("default questions_directory = %q, want knowledge/questions", cfg.Knowledge.Questions)
	}
	if cfg.Knowledge.Contracts != "knowledge/contracts/data" {
		t.Fatalf("default contracts_directory = %q, want knowledge/contracts/data", cfg.Knowledge.Contracts)
	}
	if len(cfg.Capabilities) != 0 {
		t.Fatalf("default capabilities = %+v, want empty", cfg.Capabilities)
	}
	limits := cfg.scanLimits()
	if limits.MaxFiles != 100_000 || limits.MaxFileBytes != 1<<20 || limits.MaxTotalBytes != 256<<20 {
		t.Fatalf("default scan limits = %+v, want 100000 / 1MiB / 256MiB", limits)
	}
	if !cfg.stalenessEnabled() {
		t.Fatal("default staleness.enabled = false, want true")
	}

	// Partial scan.limits and staleness.enabled=false.
	v2Partial := `{
  "schema_version": 2,
  "project": {"id": "v2-proj"},
  "knowledge": {
    "task_directory": "knowledge/iterations",
    "references_directory": "knowledge/references",
    "decisions_directory": "knowledge/decisions",
    "questions_directory": "docs/questions",
    "contracts_directory": "docs/contracts"
  },
  "capabilities": [
    {"id": "points", "owners": ["@alice", "@bob"], "description": "Points accrual"}
  ],
  "repositories": [
    {"id": "main", "role": "service", "location": "self"}
  ],
  "impact_rules": [],
  "scan": {
    "table_sources": [
      {"repository": "main", "globs": ["db/migrations/**/*.sql"]}
    ],
    "extra_patterns": [
      {"id": "pos", "regex": "tbl\\(([a-z_]+)\\)", "group": 1},
      {"id": "named", "regex": "from (?P<table>[a-z_]+)", "group": "table"}
    ],
    "ignore_globs": ["vendor/**", "**/*.gen.go"],
    "limits": {"max_files": 500}
  },
  "staleness": {"enabled": false},
  "policy": {
    "require_git_isolation": false
  }
}`
	cfg, err = a.decodeConfig([]byte(v2Partial))
	if err != nil {
		t.Fatalf("decode v2 config: %v", err)
	}
	if cfg.Knowledge.Questions != "docs/questions" || cfg.Knowledge.Contracts != "docs/contracts" {
		t.Fatalf("custom directories not preserved: %+v", cfg.Knowledge)
	}
	if len(cfg.Capabilities) != 1 || cfg.Capabilities[0].ID != "points" || cfg.Capabilities[0].Description != "Points accrual" {
		t.Fatalf("unexpected capabilities: %+v", cfg.Capabilities)
	}
	limits = cfg.scanLimits()
	if limits.MaxFiles != 500 || limits.MaxFileBytes != 1<<20 || limits.MaxTotalBytes != 256<<20 {
		t.Fatalf("partial scan limits = %+v, want 500 / 1MiB / 256MiB", limits)
	}
	if cfg.stalenessEnabled() {
		t.Fatal("staleness.enabled = true, want false")
	}
	reNamed := regexp.MustCompile(cfg.Scan.ExtraPatterns[1].Regex)
	idx, err := cfg.Scan.ExtraPatterns[1].Group.resolve(reNamed)
	if err != nil || idx != 1 {
		t.Fatalf("named group resolve = %d, %v; want 1, nil", idx, err)
	}
}

func TestDecodeConfigV2SemanticRejections(t *testing.T) {
	a := testInvocation(t)

	mutate := func(t *testing.T, fn func(map[string]any)) []byte {
		t.Helper()
		var doc map[string]any
		if err := json.Unmarshal([]byte(minimalConfigJSON()), &doc); err != nil {
			t.Fatal(err)
		}
		fn(doc)
		raw, err := json.Marshal(doc)
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}

	cases := []struct {
		name string
		edit func(map[string]any)
	}{
		{
			name: "questions overlaps decisions",
			edit: func(c map[string]any) {
				c["knowledge"].(map[string]any)["questions_directory"] = "knowledge/decisions"
			},
		},
		{
			name: "contracts nested inside questions",
			edit: func(c map[string]any) {
				c["knowledge"].(map[string]any)["contracts_directory"] = "knowledge/questions/contracts"
			},
		},
		{
			name: "questions contains contracts",
			edit: func(c map[string]any) {
				c["knowledge"].(map[string]any)["questions_directory"] = "knowledge/contracts"
			},
		},
		{
			name: "case-insensitive directory overlap",
			edit: func(c map[string]any) {
				c["knowledge"].(map[string]any)["questions_directory"] = "knowledge/References"
			},
		},
		{
			name: "entrypoint overlaps default questions_directory",
			edit: func(c map[string]any) {
				c["knowledge"].(map[string]any)["entrypoints"] = []string{"SKILL.md", "knowledge/questions/README.md"}
			},
		},
		{
			name: "entrypoint overlaps default contracts_directory",
			edit: func(c map[string]any) {
				c["knowledge"].(map[string]any)["entrypoints"] = []string{"SKILL.md", "knowledge/contracts/data/index.md"}
			},
		},
		{
			name: "duplicate capability IDs",
			edit: func(c map[string]any) {
				c["capabilities"] = []map[string]any{
					{"id": "points", "owners": []string{"@alice"}},
					{"id": "points", "owners": []string{"@bob"}},
				}
			},
		},
		{
			name: "blank capability owner",
			edit: func(c map[string]any) {
				c["capabilities"] = []map[string]any{
					{"id": "points", "owners": []string{"   "}},
				}
			},
		},
		{
			name: "unregistered repository in scan.table_sources",
			edit: func(c map[string]any) {
				c["scan"] = map[string]any{
					"table_sources": []map[string]any{
						{"repository": "unknown-repo", "globs": []string{"migrations/**/*.sql"}},
					},
				}
			},
		},
		{
			name: "invalid glob in scan.table_sources",
			edit: func(c map[string]any) {
				c["scan"] = map[string]any{
					"table_sources": []map[string]any{
						{"repository": "main", "globs": []string{"migrations/foo**bar/*.sql"}},
					},
				}
			},
		},
		{
			name: "invalid glob in scan.ignore_globs",
			edit: func(c map[string]any) {
				c["scan"] = map[string]any{
					"ignore_globs": []string{"vendor/[a-z]/**"},
				}
			},
		},
		{
			name: "duplicate id in scan.extra_patterns",
			edit: func(c map[string]any) {
				c["scan"] = map[string]any{
					"extra_patterns": []map[string]any{
						{"id": "dup", "regex": "tbl\\(([a-z]+)\\)", "group": 1},
						{"id": "dup", "regex": "ref\\(([a-z]+)\\)", "group": 1},
					},
				}
			},
		},
		{
			name: "invalid RE2 regex (lookahead)",
			edit: func(c map[string]any) {
				c["scan"] = map[string]any{
					"extra_patterns": []map[string]any{
						{"id": "bad-re2", "regex": "(?=foo)([a-z]+)", "group": 1},
					},
				}
			},
		},
		{
			name: "invalid RE2 regex (syntax)",
			edit: func(c map[string]any) {
				c["scan"] = map[string]any{
					"extra_patterns": []map[string]any{
						{"id": "bad-syntax", "regex": "tbl\\(([a-z]+", "group": 1},
					},
				}
			},
		},
		{
			name: "numeric capture group out of range",
			edit: func(c map[string]any) {
				c["scan"] = map[string]any{
					"extra_patterns": []map[string]any{
						{"id": "oob-group", "regex": "tbl\\(([a-z]+)\\)", "group": 2},
					},
				}
			},
		},
		{
			name: "numeric capture group when regex has no groups",
			edit: func(c map[string]any) {
				c["scan"] = map[string]any{
					"extra_patterns": []map[string]any{
						{"id": "no-groups", "regex": "tbl_orders", "group": 1},
					},
				}
			},
		},
		{
			name: "named capture group missing from regex",
			edit: func(c map[string]any) {
				c["scan"] = map[string]any{
					"extra_patterns": []map[string]any{
						{"id": "missing-name", "regex": "from (?P<other>[a-z]+)", "group": "table"},
					},
				}
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			raw := mutate(t, tc.edit)
			if _, err := a.decodeConfig(raw); err == nil {
				t.Fatalf("expected decodeConfig to reject %s", tc.name)
			}
		})
	}
}

func TestV2ConfigCLIIntegrationAndIdempotentSetup(t *testing.T) {
	root := testgit.Init(t, "sha1")
	run(t, root, 0, "setup", "--yes", "--project-id", "v2-demo", "--json")
	run(t, root, 0, "task", "init", "v2-task", "--json")

	// Add v2 config sections while keeping directories minimal.
	editJSON(t, root, configFile, func(c map[string]any) {
		k := c["knowledge"].(map[string]any)
		k["questions_directory"] = "knowledge/custom-questions"
		k["contracts_directory"] = "knowledge/custom-contracts"
		c["capabilities"] = []map[string]any{
			{"id": "points", "owners": []string{"@alice"}, "description": "Points rules"},
		}
		c["scan"] = map[string]any{
			"table_sources": []map[string]any{
				{"repository": "main", "globs": []string{"db/migrations/**/*.sql"}},
			},
			"extra_patterns": []map[string]any{
				{"id": "orm", "regex": "table\\(\"(?P<table>[a-z0-9_]+)\"\\)", "group": "table"},
			},
			"ignore_globs": []string{"vendor/**"},
			"limits":       map[string]any{"max_files": 25000},
		}
		c["staleness"] = map[string]any{"enabled": false}
	})
	v2Saved := read(t, root, configFile)
	commit(t, root, "commit v2 config")

	// Validate, doctor, and context work cleanly when custom questions/contracts dirs are absent.
	run(t, root, 0, "validate", "--json")
	r, _ := run(t, root, 0, "doctor", "--json")
	resultField(t, r, "environment_state", "READY")
	run(t, root, 0, "context", "--task", "v2-task", "--json")

	// Repeating ket setup on an already-configured v2 project returns already_configured without modifying files.
	r, _ = run(t, root, 0, "setup", "--yes", "--json")
	resultField(t, r, "outcome", "already_configured")
	if read(t, root, configFile) != v2Saved {
		t.Fatal("setup modified existing v2 ket.json")
	}
	if dirty := testgit.Run(t, root, "status", "--porcelain"); dirty != "" {
		t.Fatalf("repeated setup left v2 worktree dirty: %s", dirty)
	}

	// Invalid v2 config (unregistered repo in scan.table_sources) fails validate with exit 2.
	editJSON(t, root, configFile, func(c map[string]any) {
		c["scan"].(map[string]any)["table_sources"] = []map[string]any{
			{"repository": "missing-repo", "globs": []string{"db/**/*.sql"}},
		}
	})
	r, _ = run(t, root, 2, "validate", "--json")
	expectDiagnostic(t, r, "KET_CONFIG_INVALID")
}

func TestVersionCommands(t *testing.T) {
	for _, args := range [][]string{{"--version"}, {"version"}} {
		var out, errOut bytes.Buffer
		code := Run(t.Context(), args, strings.NewReader(""), &out, &errOut)
		if code != 0 {
			t.Fatalf("ket %v exit %d, stderr: %s", args, code, errOut.String())
		}
		want := "ket " + version + "\n"
		if out.String() != want {
			t.Fatalf("ket %v output = %q, want %q", args, out.String(), want)
		}
	}
}
