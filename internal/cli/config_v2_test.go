package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"ket/internal/testgit"
	"ket/schemas/v1"
)

func testInvocation(t *testing.T) *invocation {
	t.Helper()
	contracts, err := v1.Compile()
	if err != nil {
		t.Fatal(err)
	}
	return &invocation{Context: t.Context(), contracts: contracts}
}

func v1ConfigJSON() string {
	return `{
  "schema_version": 1,
  "project": {"id": "legacy-v1"},
  "knowledge": {
    "task_directory": "knowledge/iterations",
    "references_directory": "knowledge/references",
    "decisions_directory": "knowledge/decisions",
    "integrations_directory": "knowledge/versions/integrations",
    "releases_directory": "knowledge/versions/releases"
  },
  "repositories": [
    {"id": "main", "role": "service", "location": "self", "delivery": true}
  ],
  "impact_rules": [],
  "policy": {
    "require_git_isolation": false,
    "public_ref": null,
    "legacy_paths": ["knowledge/archive/**"]
  }
}`
}

func TestDecodeConfigV1DefaultsAndV2Fields(t *testing.T) {
	a := testInvocation(t)

	// Pure v1 config loads cleanly with all v2 defaults applied.
	cfg, err := a.decodeConfig([]byte(v1ConfigJSON()))
	if err != nil {
		t.Fatalf("decode v1 config: %v", err)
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
  "schema_version": 1,
  "project": {"id": "v2-proj"},
  "knowledge": {
    "task_directory": "knowledge/iterations",
    "references_directory": "knowledge/references",
    "decisions_directory": "knowledge/decisions",
    "questions_directory": "docs/questions",
    "contracts_directory": "docs/contracts",
    "integrations_directory": "knowledge/versions/integrations",
    "releases_directory": "knowledge/versions/releases"
  },
  "capabilities": [
    {"id": "points", "owners": ["@alice", "@bob"], "description": "Points accrual"}
  ],
  "repositories": [
    {"id": "main", "role": "service", "location": "self", "delivery": true}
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
    "require_git_isolation": false,
    "public_ref": null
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
		if err := json.Unmarshal([]byte(v1ConfigJSON()), &doc); err != nil {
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

func TestV1BackwardCompatibilityAndIdempotentSetup(t *testing.T) {
	root := testgit.Init(t, "sha1")
	testgit.Run(t, root, "symbolic-ref", "HEAD", "refs/heads/main")

	// Construct a pure v1 repository with no v2 fields and no questions/contracts directories.
	v1Cfg := `{
  "schema_version": 1,
  "project": {"id": "legacy-v1"},
  "knowledge": {
    "task_directory": "knowledge/iterations",
    "references_directory": "knowledge/references",
    "decisions_directory": "knowledge/decisions",
    "integrations_directory": "knowledge/versions/integrations",
    "releases_directory": "knowledge/versions/releases",
    "archive_directory": "knowledge/archive",
    "entrypoints": ["SKILL.md", "knowledge/SKILL.md", "development/SKILL.md"]
  },
  "repositories": [
    {"id": "main", "role": "unclassified", "location": "self", "delivery": false}
  ],
  "impact_rules": [],
  "policy": {
    "require_git_isolation": false,
    "public_ref": "refs/heads/main",
    "legacy_paths": ["knowledge/archive/**"]
  }
}
`
	testgit.Write(t, root, configFile, v1Cfg)
	testgit.Write(t, root, "SKILL.md", "# Root Skill\n")
	testgit.Write(t, root, "knowledge/SKILL.md", "# Knowledge Skill\n")
	testgit.Write(t, root, "development/SKILL.md", "# Development Skill\n")
	testgit.Write(t, root, "knowledge/references/billing/index.md", "[Overview](overview.md)\n")
	testgit.Write(t, root, "knowledge/references/billing/overview.md", "# Billing Overview\n\nAuthoritative v1 rule.\n")
	// Historical non-numeric ADR ID.
	testgit.Write(t, root, "knowledge/decisions/legacy-billing-rule.md", "# Legacy Billing Decision\n\nKeep rounding half-up.\n")
	testgit.Write(t, root, "knowledge/decisions/legacy-billing-rule.meta.json",
		`{"schema_version":1,"decision_id":"legacy-billing-rule","document":"legacy-billing-rule.md","status":"accepted","capabilities":["billing"],"contracts":[],"review_evidence":[{"system":"git-pr","reference":"PR-42"}],"supersedes":[]}`)
	// Historical v1 task without v2 fields.
	testgit.Write(t, root, "knowledge/iterations/legacy-task/iteration.json",
		`{"schema_version":1,"task_slug":"legacy-task","title":"Legacy Task","source_type":"unspecified","source":null,"owner":null,"status":"in_progress","knowledge_base_sha":null,"stages":[],"related_capabilities":["billing"],"related_contracts":[],"knowledge_refs":[],"repositories":[]}`)
	testgit.Write(t, root, "knowledge/iterations/legacy-task/00-index.md", "# Legacy Task\n")
	testgit.Write(t, root, "knowledge/iterations/legacy-task/00-knowledge-changes.md", "# Knowledge Changes\n")

	anchor := commit(t, root, "initial pure v1 project")

	// Missing questions/contracts directories must be treated as empty collections.
	run(t, root, 0, "validate", "--json")
	run(t, root, 0, "validate", "--scope", "baseline", "--knowledge-rev", anchor, "--json")

	r, _ := run(t, root, 0, "doctor", "--json")
	resultField(t, r, "environment_state", "READY")
	resultField(t, r, "knowledge_readiness", "USABLE")
	resultField(t, r, "public_revision", anchor)

	r, md := run(t, root, 0, "context", "--task", "legacy-task", "--format", "markdown")
	_ = r
	if !strings.Contains(md, "Keep rounding half-up.") || !strings.Contains(md, "Authoritative v1 rule.") {
		t.Fatalf("context missed historical v1 ADR or reference:\n%s", md)
	}

	// Repeating ket setup on an already-configured v1 project returns already_configured
	// and does not modify ket.json or create missing v2 directories.
	r, _ = run(t, root, 0, "setup", "--yes", "--json")
	resultField(t, r, "outcome", "already_configured")
	if read(t, root, configFile) != v1Cfg {
		t.Fatal("setup modified existing v1 ket.json")
	}
	for _, absent := range []string{"knowledge/questions", "knowledge/contracts/data"} {
		if _, err := os.Stat(filepath.Join(root, absent)); !os.IsNotExist(err) {
			t.Fatalf("setup created %s on already-configured v1 project: %v", absent, err)
		}
	}
	if dirty := testgit.Run(t, root, "status", "--porcelain"); dirty != "" {
		t.Fatalf("repeated setup left worktree dirty: %s", dirty)
	}

	// Replacing a missing default v2 management directory with a regular file is rejected.
	testgit.Write(t, root, "knowledge/questions", "not a directory")
	r, _ = run(t, root, 1, "validate", "--json")
	expectDiagnostic(t, r, "KET_PATH_UNSAFE")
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
