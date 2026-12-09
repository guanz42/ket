package cli

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"ket/internal/testgit"
	"ket/schemas/v2"
)

type impactTableFixture struct {
	root         string
	backendDir   string
	workerDir    string
	analyticsDir string
	knowledgeSHA string
	workerV1     string
	workerV2     string
	analyticsV1  string
}

func setupImpactTableFixture(t *testing.T) impactTableFixture {
	t.Helper()
	root := testgit.Init(t, "sha1")
	run(t, root, 0, "setup", "--yes", "--project-id", "impact-table-demo")

	backendDir := testgit.Init(t, "sha1")
	workerDir := testgit.Init(t, "sha1")
	analyticsDir := testgit.Init(t, "sha1")

	// Worker v1: references legacy_orders and old_billing only.
	testgit.Write(t, workerDir, "jobs/legacy.sql", "SELECT id FROM legacy_orders;\nSELECT id FROM old_billing;\nSELECT id FROM deleted_table;\n")
	workerV1 := commit(t, workerDir, "worker v1")

	// Worker v2: adds references to points_ledger, new_orders, new_billing, loyalty_tiers, worktree_events.
	testgit.Write(t, workerDir, "jobs/points.sql", `
SELECT user_id, delta FROM points_ledger WHERE delta > 0;
SELECT COUNT(*) FROM points_ledger;
`)
	testgit.Write(t, workerDir, "jobs/orders.go", `package jobs

const q1 = "SELECT * FROM new_orders"
const q2 = "INSERT INTO loyalty_tiers (name) VALUES ('gold')"
const q3 = "SELECT * FROM new_billing"
const q4 = "SELECT * FROM worktree_events"
`)
	workerV2 := commit(t, workerDir, "worker v2")

	// Analytics v1: references points_ledger and new_orders.
	testgit.Write(t, analyticsDir, "reports/daily.sql", `
SELECT p.user_id, o.id
FROM points_ledger p
JOIN new_orders o ON o.user_id = p.user_id;
`)
	analyticsV1 := commit(t, analyticsDir, "analytics v1")

	// Configure knowledge repo with 4 repos: backend (diffed), worker (bound), analytics (bound), reporting (unbound).
	editJSON(t, filepath.Join(root, defaultKnowledgeDir), configFile, func(c map[string]any) {
		c["capabilities"] = []map[string]any{
			{"id": "points", "owners": []string{"@points-cap"}},
			{"id": "orders", "owners": []string{"@orders-cap"}},
		}
		c["repositories"] = []map[string]any{
			{"id": "backend", "role": "service", "location": "external"},
			{"id": "worker", "role": "worker", "location": "external"},
			{"id": "analytics", "role": "analytics", "location": "external"},
			{"id": "reporting", "role": "analytics", "location": "external"},
		}
		c["impact_rules"] = []map[string]any{
			{
				"id":           "migrations-rule",
				"repository":   "backend",
				"glob":         "db/migrations/**",
				"capabilities": []string{"points"},
				"contracts":    []string{"points_ledger"},
				"reason":       "database migrations",
			},
		}
		c["scan"] = map[string]any{
			"table_sources": []map[string]any{
				{"repository": "backend", "globs": []string{"db/migrations/**"}},
			},
			"extra_patterns": []map[string]any{
				{"id": "rails-create-table", "regex": `create_table\s+:([a-z_][a-z0-9_]*)`, "group": 1},
			},
			"ignore_globs": []string{"vendor/**"},
			"limits": map[string]any{
				"max_files":       1000,
				"max_file_bytes":  1048576,
				"max_total_bytes": 16777216,
			},
		}
	})

	const contractsDir = "contracts/data"
	writeContract(t, root, contractsDir, "points_ledger", map[string]any{
		"schema_version":   2,
		"contract_id":      "points_ledger",
		"document":         "points_ledger.md",
		"kind":             "data_table",
		"status":           "recorded",
		"provenance":       "written",
		"tables":           []map[string]any{{"name": "points_ledger", "description": "User points ledger"}},
		"owner_repository": "backend",
		"owners":           []string{"@alice"},
		"declared_writers": []map[string]any{{"repository_id": "backend"}},
		"declared_readers": []map[string]any{{"repository_id": "worker"}},
		"capabilities":     []string{"points"},
		"change_rules":     "Additive columns only.",
	}, "# Points Ledger\n")

	writeContract(t, root, contractsDir, "legacy_orders", map[string]any{
		"schema_version":   2,
		"contract_id":      "legacy_orders",
		"document":         "legacy_orders.md",
		"kind":             "data_table",
		"status":           "recorded",
		"provenance":       "written",
		"tables":           []map[string]any{{"name": "legacy_orders"}},
		"owner_repository": "backend",
		"owners":           []string{"@bob", "@carol"},
		"declared_writers": []map[string]any{{"repository_id": "backend"}},
		"declared_readers": []map[string]any{{"repository_id": "worker"}},
		"capabilities":     []string{"orders"},
		"change_rules":     "Notify order owners.",
	}, "# Legacy Orders\n")

	knowledgeSHA := commit(t, root, "knowledge v1")

	return impactTableFixture{
		root:         root,
		backendDir:   backendDir,
		workerDir:    workerDir,
		analyticsDir: analyticsDir,
		knowledgeSHA: knowledgeSHA,
		workerV1:     workerV1,
		workerV2:     workerV2,
		analyticsV1:  analyticsV1,
	}
}

func getTableImpact(t *testing.T, r v2.Response) map[string]any {
	t.Helper()
	ti, ok := r.Result["table_impact"].(map[string]any)
	if !ok {
		t.Fatalf("missing table_impact in result: %+v", r.Result)
	}
	return ti
}

func findImpactTable(t *testing.T, ti map[string]any, name string) map[string]any {
	t.Helper()
	tables, ok := ti["tables"].([]any)
	if !ok {
		t.Fatalf("missing tables in table_impact: %+v", ti)
	}
	for _, raw := range tables {
		tbl := raw.(map[string]any)
		if tbl["name"] == name {
			return tbl
		}
	}
	t.Fatalf("table %q not found in table_impact.tables: %+v", name, tables)
	return nil
}

func findImpactRepo(t *testing.T, ti map[string]any, id string) map[string]any {
	t.Helper()
	repos, ok := ti["repositories"].([]any)
	if !ok {
		t.Fatalf("missing repositories in table_impact: %+v", ti)
	}
	for _, raw := range repos {
		repo := raw.(map[string]any)
		if repo["repository_id"] == id {
			return repo
		}
	}
	t.Fatalf("repository %q not found in table_impact.repositories: %+v", id, repos)
	return nil
}

func TestImpactWithoutTableSources(t *testing.T) {
	t.Parallel()
	// Without table sources, impact reports path-level findings.
	root := externalRepoProject(t)
	addImpactRule(t, root, "backend", "db/**")
	commit(t, root, "path rules")

	code := testgit.Init(t, "sha1")
	testgit.Write(t, code, "db/001.sql", "CREATE TABLE points_ledger (id INT);\n")
	base := commit(t, code, "base")
	testgit.Write(t, code, "db/002.sql", "CREATE TABLE new_tbl (id INT);\n")
	head := commit(t, code, "head")

	r, _ := run(t, root, 0, "impact", "--repo", "backend", "--repo-path", "backend="+code,
		"--base", base, "--head", head, "--json")
	if _, exists := r.Result["table_impact"]; exists {
		t.Fatalf("config without table_sources must not emit table_impact: %+v", r.Result)
	}
	resultField(t, r, "mapping_coverage", "FULL")
	resultField(t, r, "impact_assessment", "UNDETERMINED")
	if candidates := r.Result["candidate_impacts"].([]any); len(candidates) != 2 {
		t.Fatalf("expected 2 path-level candidate_impacts, got %+v", candidates)
	}
	_, textOut := run(t, root, 0, "impact", "--repo", "backend", "--repo-path", "backend="+code,
		"--base", base, "--head", head)
	wantText := "backend impact | 1 paths | mapping FULL\ncapability\tpoints\ncontract\tpoints-api\n"
	if textOut != wantText {
		t.Fatalf("unexpected impact text:\ngot:  %q\nwant: %q", textOut, wantText)
	}
}

func TestImpactTable(t *testing.T) {
	t.Parallel()
	fx := setupImpactTableFixture(t)
	runImpact := func(t *testing.T, want int, args ...string) (v2.Response, string) {
		t.Helper()
		return run(t, fx.root, want, append(slices.Clone(args),
			"--repo-path", "backend="+fx.backendDir, "--repo-path", "worker="+fx.workerDir,
			"--repo-path", "analytics="+fx.analyticsDir)...)
	}

	// Base commit in backend: has a file to delete, a file to modify, and a file to rename.
	testgit.Write(t, fx.backendDir, "db/migrations/001_delete_me.sql", "CREATE TABLE deleted_table (id BIGINT);\n")
	testgit.Write(t, fx.backendDir, "db/migrations/002_modify_me.sql", "CREATE TABLE legacy_orders (id BIGINT);\n")
	testgit.Write(t, fx.backendDir, "db/migrations/003_rename_old.sql", `CREATE TABLE old_billing (
    id BIGINT PRIMARY KEY,
    account_id BIGINT NOT NULL,
    amount_cents BIGINT NOT NULL,
    currency TEXT NOT NULL,
    created_at TIMESTAMP NOT NULL
);
`)
	testgit.Write(t, fx.backendDir, "README.md", "base\n")
	base := commit(t, fx.backendDir, "backend base")

	// 1. Added (A) in commit mode: standard DDL + extra_patterns.
	testgit.Write(t, fx.backendDir, "db/migrations/004_add_points.sql", "CREATE TABLE IF NOT EXISTS public.POINTS_LEDGER (id BIGINT);\nALTER TABLE Points_Ledger ADD COLUMN note TEXT;\nALTER TABLE migration_before RENAME TO migration_after;\n")
	testgit.Write(t, fx.backendDir, "db/migrations/005_rails.rb", "create_table :loyalty_tiers do |t|\n  t.string :name\nend\n")

	// Exercise old and new sides of deleted, modified, and renamed files in one diff.
	if err := os.Remove(filepath.Join(fx.backendDir, "db/migrations/001_delete_me.sql")); err != nil {
		t.Fatal(err)
	}
	testgit.Write(t, fx.backendDir, "db/migrations/002_modify_me.sql", "CREATE TABLE new_orders (id BIGINT);\n")
	testgit.Run(t, fx.backendDir, "mv", "db/migrations/003_rename_old.sql", "db/migrations/003_rename_new.sql")
	// Keep enough shared lines for git rename detection (-M50%), while changing table name.
	testgit.Write(t, fx.backendDir, "db/migrations/003_rename_new.sql", `CREATE TABLE new_billing (
    id BIGINT PRIMARY KEY,
    account_id BIGINT NOT NULL,
    amount_cents BIGINT NOT NULL,
    currency TEXT NOT NULL,
    created_at TIMESTAMP NOT NULL
);
`)
	head := commit(t, fx.backendDir, "rename migration file")
	// The follow-up diff needs both the comment-only and binary-head omissions.
	testgit.Write(t, fx.backendDir, "db/migrations/008_comment.sql", "-- no DDL\nSELECT 1;\n")
	commentOnly := commit(t, fx.backendDir, "comment-only migration")
	testgit.Write(t, fx.backendDir, "db/migrations/004_add_points.sql", "\x00\x01binary payload")
	boundary := commit(t, fx.backendDir, "unextractable migrations")
	testgit.Run(t, fx.backendDir, "reset", "--hard", head)

	// Pin commands to the old contract while keeping a later knowledge HEAD.
	testgit.Run(t, fx.root, "rm", "-q", ".ket/contracts/data/legacy_orders.md", ".ket/contracts/data/legacy_orders.meta.json")
	commit(t, fx.root, "remove legacy contract")

	testgit.Write(t, fx.root, "untracked_knowledge.txt", "keep\n")
	testgit.Write(t, fx.backendDir, "db/migrations/006_worktree.sql", "CREATE TABLE worktree_events (id BIGINT);\n")
	testgit.Write(t, fx.workerDir, "jobs/uncommitted_only.sql", "SELECT * FROM worktree_events;\n")

	compare := []string{"impact", "--repo", "backend", "--base", base, "--head", head, "--knowledge-rev", fx.knowledgeSHA}
	status := map[string]string{}
	for _, dir := range []string{fx.root, fx.backendDir, fx.workerDir, fx.analyticsDir} {
		status[dir] = testgit.Run(t, dir, "status", "--porcelain")
	}

	t.Run("read-only commands", func(t *testing.T) {
		t.Run("extraction and determinism", func(t *testing.T) {
			t.Parallel()
			r, first := runImpact(t, 0, append(slices.Clone(compare), "--json")...)
			resultField(t, r, "mapping_coverage", "FULL")
			resultField(t, r, "base_revision", base)
			resultField(t, r, "head_revision", head)
			changes := map[string]string{}
			for _, raw := range r.Result["changed_files"].([]any) {
				f := raw.(map[string]any)
				changes[f["path"].(string)] = f["change"].(string)
				if f["change"] == "R" && f["old_path"] != "db/migrations/003_rename_old.sql" {
					t.Fatalf("unexpected rename: %+v", f)
				}
			}
			want := map[string]string{
				"db/migrations/001_delete_me.sql":  "D",
				"db/migrations/002_modify_me.sql":  "M",
				"db/migrations/003_rename_new.sql": "R",
				"db/migrations/004_add_points.sql": "A",
				"db/migrations/005_rails.rb":       "A",
			}
			if !maps.Equal(changes, want) {
				t.Fatalf("unexpected changed files: %+v", changes)
			}
			ti := getTableImpact(t, r)
			if ti["extraction"] != "heuristic" || ti["impact_assessment"] != "UNDETERMINED" {
				t.Fatalf("unexpected table impact metadata: %+v", ti)
			}
			if w := findImpactRepo(t, ti, "worker"); w["scanned"] != true || w["revision"] != fx.workerV2 {
				t.Fatalf("unexpected worker repo: %+v", w)
			}
			if a := findImpactRepo(t, ti, "analytics"); a["scanned"] != true || a["revision"] != fx.analyticsV1 {
				t.Fatalf("unexpected analytics repo: %+v", a)
			}
			if rep := findImpactRepo(t, ti, "reporting"); rep["scanned"] != false || rep["reason"] != "unbound" {
				t.Fatalf("unexpected reporting repo: %+v", rep)
			}
			expectDiagnostic(t, r, "KET_REPOSITORY_MAPPING_REQUIRED")

			// A deleted file and the old sides of modified/renamed files all contribute matches.
			for name, count := range map[string]float64{
				"deleted_table": 1, "legacy_orders": 1, "new_orders": 2, "old_billing": 1,
				"new_billing": 1, "points_ledger": 3, "loyalty_tiers": 1,
				"migration_before": 0, "migration_after": 0,
			} {
				if tbl := findImpactTable(t, ti, name); tbl["match_count"] != count {
					t.Fatalf("expected %v matches for %s, got %+v", count, name, tbl)
				}
			}
			if tables := ti["tables"].([]any); len(tables) != 9 {
				t.Fatalf("expected nine unique table names after case normalization: %+v", tables)
			}
			pts := findImpactTable(t, ti, "points_ledger")
			if pts["contract_id"] != "points_ledger" || pts["declared"] != true || !slices.Equal(pts["owners"].([]any), []any{"@alice"}) {
				t.Fatalf("expected mixed-case DDL to match the canonical contract: %+v", pts)
			}
			leg := findImpactTable(t, ti, "legacy_orders")
			if leg["contract_id"] != "legacy_orders" || !slices.Equal(leg["owners"].([]any), []any{"@bob", "@carol"}) {
				t.Fatalf("expected the pinned knowledge revision to retain the contract: %+v", leg)
			}
			if lt := findImpactTable(t, ti, "loyalty_tiers"); lt["declared"] != false || lt["contract_id"] != nil {
				t.Fatalf("unexpected contract for extra-pattern table: %+v", lt)
			}
			_, second := runImpact(t, 0, append(slices.Clone(compare), "--json")...)
			if first != second {
				t.Fatalf("impact JSON changed between runs:\n%s\n%s", first, second)
			}
			_, summary := runImpact(t, 0, compare...)
			if !strings.Contains(summary, "points_ledger") || !strings.Contains(summary, "UNDETERMINED") {
				t.Fatalf("expected table impact summary: %s", summary)
			}
		})

		t.Run("search filter and revisions", func(t *testing.T) {
			t.Parallel()
			r, _ := runImpact(t, 0, append(slices.Clone(compare), "--search-repo", "worker",
				"--rev", "worker="+fx.workerV1, "--json")...)
			ti := getTableImpact(t, r)
			if len(ti["repositories"].([]any)) != 1 {
				t.Fatalf("expected exactly one searched repository: %+v", ti["repositories"])
			}
			if w := findImpactRepo(t, ti, "worker"); w["revision"] != fx.workerV1 || w["requested_revision"] != fx.workerV1 {
				t.Fatalf("worker not pinned: %+v", w)
			}
			if pts := findImpactTable(t, ti, "points_ledger"); pts["match_count"] != float64(0) {
				t.Fatalf("expected zero worker matches at its old revision: %+v", pts)
			}

			r, _ = runImpact(t, 2, append(slices.Clone(compare), "--search-repo", "worker", "--search-repo", "analytics",
				"--rev", "analytics="+strings.Repeat("d", 40), "--json")...)
			expectDiagnostic(t, r, "KET_GIT_REV_UNAVAILABLE")
			if r.Status != "incomplete" {
				t.Fatalf("expected incomplete status, got %q", r.Status)
			}
			ti = getTableImpact(t, r)
			if a := findImpactRepo(t, ti, "analytics"); a["scanned"] != false || a["reason"] != "revision_unavailable" {
				t.Fatalf("expected unavailable analytics revision: %+v", a)
			}
			pts := findImpactTable(t, ti, "points_ledger")
			if pts["match_count"] != float64(2) || !slices.Equal(pts["repositories"].([]any), []any{"worker"}) {
				t.Fatalf("expected partial worker matches: %+v", pts)
			}
		})

		t.Run("no table impact", func(t *testing.T) {
			t.Parallel()
			r, _ := runImpact(t, 0, append(slices.Clone(compare), "--no-table-impact", "--json")...)
			resultField(t, r, "mapping_coverage", "FULL")
			if _, exists := r.Result["table_impact"]; exists || len(r.Result["changed_files"].([]any)) != 5 {
				t.Fatalf("expected path-only impact for five files: %+v", r.Result)
			}
			if r.Status != "completed" {
				t.Fatalf("expected clean result without a table scan: %+v", r.Diagnostics)
			}
		})

		t.Run("worktree input with pinned search", func(t *testing.T) {
			t.Parallel()
			rWT, _ := runImpact(t, 0, "impact", "--repo", "backend", "--base", head, "--worktree",
				"--search-repo", "worker", "--json")
			resultField(t, rWT, "compare_mode", "worktree")
			tiWT := getTableImpact(t, rWT)
			wtTbl := findImpactTable(t, tiWT, "worktree_events")
			// Worker's committed jobs/orders.go has 1 match; uncommitted_only.sql must NOT be scanned.
			if wtTbl["match_count"].(float64) != 1 {
				t.Fatalf("expected exactly 1 committed match in worker for worktree_events, got %+v", wtTbl)
			}
		})

		t.Run("unknown tables and one-sided read", func(t *testing.T) {
			t.Parallel()
			r, _ := runImpact(t, 0, "impact", "--repo", "backend", "--base", head, "--head", boundary,
				"--search-repo", "worker", "--json")
			if r.Status != "completed_with_issues" || !contractHasDiagnostic(r, "KET_IMPACT_TABLE_UNKNOWN", "REVIEW_REQUIRED") {
				t.Fatalf("expected a completed result with unknown table review items: %+v", r)
			}
			ti := getTableImpact(t, r)
			unknowns := ti["unknown_tables"].([]any)
			if len(unknowns) != 2 {
				t.Fatalf("expected unknown tables for binary and comment-only migrations: %+v", ti)
			}
			for path, reason := range map[string]string{
				"db/migrations/004_add_points.sql": "binary_file",
				"db/migrations/008_comment.sql":    "",
			} {
				if !slices.ContainsFunc(unknowns, func(raw any) bool {
					u := raw.(map[string]any)
					return u["path"] == path && u["reason"] != "" && (reason == "" || u["reason"] == reason)
				}) {
					t.Fatalf("missing unknown table for %s: %+v", path, unknowns)
				}
			}
			if pts := findImpactTable(t, ti, "points_ledger"); pts["contract_id"] != "points_ledger" || pts["match_count"] != float64(2) {
				t.Fatalf("expected committed worker matches from the readable side of the diff: %+v", pts)
			}

			// An explicit revision is required to resolve even when no table could be extracted.
			r, _ = runImpact(t, 2, "impact", "--repo", "backend", "--base", head, "--head", commentOnly,
				"--rev", "worker="+strings.Repeat("d", 40), "--json")
			expectDiagnostic(t, r, "KET_GIT_REV_UNAVAILABLE")
			if tables := getTableImpact(t, r)["unknown_tables"].([]any); len(tables) != 1 {
				t.Fatalf("expected the unextractable source to remain in the partial result: %+v", tables)
			}
		})
	})

	for dir, before := range status {
		if after := testgit.Run(t, dir, "status", "--porcelain"); after != before {
			t.Fatalf("impact changed %s worktree: %q -> %q", dir, before, after)
		}
	}
}
