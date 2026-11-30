package cli

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"ket/internal/testgit"
	"ket/schemas/v1"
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
	temporaryConfig(t, t.TempDir())
	root := testgit.Init(t, "sha1")
	run(t, root, 0, "setup", "--yes", "--project-id", "impact-table-demo")

	backendDir := testgit.Init(t, "sha1")
	workerDir := testgit.Init(t, "sha1")
	analyticsDir := testgit.Init(t, "sha1")

	// Worker v1: references legacy_orders and old_billing only.
	testgit.Write(t, workerDir, "jobs/legacy.sql", "SELECT id FROM legacy_orders;\nSELECT id FROM old_billing;\n")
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
	editJSON(t, root, configFile, func(c map[string]any) {
		c["capabilities"] = []map[string]any{
			{"id": "points", "owners": []string{"@points-cap"}},
			{"id": "orders", "owners": []string{"@orders-cap"}},
		}
		c["repositories"] = []map[string]any{
			{"id": "backend", "role": "service", "location": "external", "delivery": true},
			{"id": "worker", "role": "worker", "location": "external", "delivery": true},
			{"id": "analytics", "role": "analytics", "location": "external", "delivery": false},
			{"id": "reporting", "role": "analytics", "location": "external", "delivery": false},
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

	const contractsDir = "knowledge/contracts/data"
	writeContract(t, root, contractsDir, "points_ledger", map[string]any{
		"schema_version":   1,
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
		"schema_version":   1,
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

	// Bind backend, worker, analytics; leave reporting unbound.
	run(t, root, 0, "repo", "bind", "backend", backendDir, "--json")
	run(t, root, 0, "repo", "bind", "worker", workerDir, "--json")
	run(t, root, 0, "repo", "bind", "analytics", analyticsDir, "--json")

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

func getTableImpact(t *testing.T, r v1.Response) map[string]any {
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

func TestImpactTableV1CompatibilityPreserved(t *testing.T) {
	// V1 config with no scan.table_sources must omit table_impact and preserve exact v1 fields & text output.
	root, _ := bindingFixture(t)
	addImpactRule(t, root, "backend", "db/**")
	commit(t, root, "v1 rules")

	code := testgit.Init(t, "sha1")
	testgit.Write(t, code, "db/001.sql", "CREATE TABLE points_ledger (id INT);\n")
	base := commit(t, code, "base")
	testgit.Write(t, code, "db/002.sql", "CREATE TABLE new_tbl (id INT);\n")
	head := commit(t, code, "head")

	r, _ := run(t, root, 0, "impact", "--repo", "backend", "--repo-path", "backend="+code,
		"--base", base, "--head", head, "--json")
	if _, exists := r.Result["table_impact"]; exists {
		t.Fatalf("v1 config without table_sources must not emit table_impact: %+v", r.Result)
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
		t.Fatalf("v1 text output changed:\ngot:  %q\nwant: %q", textOut, wantText)
	}
}

func TestImpactTableExtractionAddedDeletedModifiedRenamedAndExtraPatterns(t *testing.T) {
	fx := setupImpactTableFixture(t)

	// Base commit in backend: has a file to delete, a file to modify, and a file to rename.
	testgit.Write(t, fx.backendDir, "db/migrations/001_delete_me.sql", "CREATE TABLE legacy_orders (id BIGINT);\n")
	testgit.Write(t, fx.backendDir, "db/migrations/002_modify_me.sql", "CREATE TABLE legacy_orders (id BIGINT);\n")
	testgit.Write(t, fx.backendDir, "db/migrations/003_rename_old.sql", `CREATE TABLE old_billing (
    id BIGINT PRIMARY KEY,
    account_id BIGINT NOT NULL,
    amount_cents BIGINT NOT NULL,
    currency TEXT NOT NULL,
    created_at TIMESTAMP NOT NULL
);
`)
	base := commit(t, fx.backendDir, "backend base")

	// 1. Added (A) in commit mode: standard DDL + extra_patterns.
	testgit.Write(t, fx.backendDir, "db/migrations/004_add_points.sql", "CREATE TABLE IF NOT EXISTS public.points_ledger (id BIGINT);\n")
	testgit.Write(t, fx.backendDir, "db/migrations/005_rails.rb", "create_table :loyalty_tiers do |t|\n  t.string :name\nend\n")
	headAdd := commit(t, fx.backendDir, "add migrations")

	rAdd, _ := run(t, fx.root, 0, "impact", "--repo", "backend", "--base", base, "--head", headAdd, "--json")
	// Path-level fields must still be intact.
	resultField(t, rAdd, "mapping_coverage", "FULL")
	resultField(t, rAdd, "base_revision", base)
	resultField(t, rAdd, "head_revision", headAdd)
	if len(rAdd.Result["changed_files"].([]any)) != 2 {
		t.Fatalf("expected 2 changed_files, got %+v", rAdd.Result["changed_files"])
	}
	if len(rAdd.Result["candidate_impacts"].([]any)) != 2 {
		t.Fatalf("expected 2 candidate_impacts, got %+v", rAdd.Result["candidate_impacts"])
	}

	ti := getTableImpact(t, rAdd)
	if ti["extraction"] != "heuristic" || ti["impact_assessment"] != "UNDETERMINED" {
		t.Fatalf("unexpected table_impact markers: %+v", ti)
	}
	// Default search repos = all declared repos OTHER than diffed repo ("backend"): analytics, reporting, worker.
	repos := ti["repositories"].([]any)
	if len(repos) != 3 {
		t.Fatalf("expected 3 searched repos (excluding backend), got %+v", repos)
	}
	if w := findImpactRepo(t, ti, "worker"); w["scanned"] != true || w["revision"] != fx.workerV2 {
		t.Fatalf("unexpected worker repo: %+v", w)
	}
	if an := findImpactRepo(t, ti, "analytics"); an["scanned"] != true || an["revision"] != fx.analyticsV1 {
		t.Fatalf("unexpected analytics repo: %+v", an)
	}
	if rep := findImpactRepo(t, ti, "reporting"); rep["scanned"] != false || rep["reason"] != "unbound" || rep["revision"] != nil {
		t.Fatalf("unexpected unbound reporting repo: %+v", rep)
	}
	expectDiagnostic(t, rAdd, "KET_REPOSITORY_MAPPING_REQUIRED")

	// Check declared table points_ledger.
	pts := findImpactTable(t, ti, "points_ledger")
	if pts["contract_id"] != "points_ledger" || pts["declared"] != true {
		t.Fatalf("unexpected points_ledger contract: %+v", pts)
	}
	if pts["extraction"] != "heuristic" || pts["impact_assessment"] != "UNDETERMINED" {
		t.Fatalf("unexpected points_ledger markers: %+v", pts)
	}
	if !slices.Equal(pts["owners"].([]any), []any{"@alice"}) {
		t.Fatalf("unexpected points_ledger owners: %+v", pts["owners"])
	}
	if !slices.Equal(pts["repositories"].([]any), []any{"analytics", "worker"}) {
		t.Fatalf("unexpected points_ledger matched repos: %+v", pts["repositories"])
	}
	if pts["match_count"].(float64) != 3 { // 2 in worker/jobs/points.sql + 1 in analytics/reports/daily.sql
		t.Fatalf("expected match_count=3 for points_ledger, got %+v", pts)
	}
	matches := pts["matches"].([]any)
	if len(matches) != 2 {
		t.Fatalf("expected 2 match entries for points_ledger, got %+v", matches)
	}

	// Check undeclared extra_patterns table loyalty_tiers.
	lt := findImpactTable(t, ti, "loyalty_tiers")
	if lt["contract_id"] != nil || lt["declared"] != false {
		t.Fatalf("expected null contract_id for undeclared loyalty_tiers: %+v", lt)
	}
	if len(lt["owners"].([]any)) != 0 {
		t.Fatalf("expected empty owners for undeclared loyalty_tiers: %+v", lt["owners"])
	}
	if !slices.Equal(lt["repositories"].([]any), []any{"worker"}) || lt["match_count"].(float64) != 1 {
		t.Fatalf("expected worker match for loyalty_tiers: %+v", lt)
	}

	// 2. Deleted (D) file: reads old side (--base).
	if err := os.Remove(filepath.Join(fx.backendDir, "db/migrations/001_delete_me.sql")); err != nil {
		t.Fatal(err)
	}
	headDel := commit(t, fx.backendDir, "delete migration")
	rDel, _ := run(t, fx.root, 0, "impact", "--repo", "backend", "--base", headAdd, "--head", headDel,
		"--search-repo", "worker", "--json")
	tiDel := getTableImpact(t, rDel)
	leg := findImpactTable(t, tiDel, "legacy_orders")
	if leg["contract_id"] != "legacy_orders" || !slices.Equal(leg["owners"].([]any), []any{"@bob", "@carol"}) {
		t.Fatalf("unexpected deleted legacy_orders entry: %+v", leg)
	}
	if leg["match_count"].(float64) != 1 || !slices.Equal(leg["repositories"].([]any), []any{"worker"}) {
		t.Fatalf("expected worker match for deleted legacy_orders: %+v", leg)
	}

	// 3. Modified (M) file: inspects BOTH old side (--base) and new side (--head) catching table rename.
	testgit.Write(t, fx.backendDir, "db/migrations/002_modify_me.sql", "CREATE TABLE new_orders (id BIGINT);\n")
	headMod := commit(t, fx.backendDir, "modify migration table name")
	rMod, _ := run(t, fx.root, 0, "impact", "--repo", "backend", "--base", headDel, "--head", headMod,
		"--search-repo", "worker", "--search-repo", "analytics", "--json")
	tiMod := getTableImpact(t, rMod)
	// Must extract BOTH legacy_orders (old side) and new_orders (new side).
	modOld := findImpactTable(t, tiMod, "legacy_orders")
	modNew := findImpactTable(t, tiMod, "new_orders")
	if !slices.Equal(modOld["repositories"].([]any), []any{"worker"}) {
		t.Fatalf("expected worker match for old side legacy_orders: %+v", modOld)
	}
	if !slices.Equal(modNew["repositories"].([]any), []any{"analytics", "worker"}) || modNew["match_count"].(float64) != 2 {
		t.Fatalf("expected analytics+worker matches for new side new_orders: %+v", modNew)
	}

	// 4. Renamed (R) file: inspects BOTH old side (OldPath at --base) and new side (Path at --head).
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
	headRen := commit(t, fx.backendDir, "rename migration file")
	rRen, _ := run(t, fx.root, 0, "impact", "--repo", "backend", "--base", headMod, "--head", headRen,
		"--search-repo", "worker", "--json")
	// Confirm git actually detected a rename (R).
	renFiles := rRen.Result["changed_files"].([]any)
	if len(renFiles) != 1 || renFiles[0].(map[string]any)["change"] != "R" || renFiles[0].(map[string]any)["old_path"] != "db/migrations/003_rename_old.sql" {
		t.Fatalf("expected git rename (R) observation, got %+v", renFiles)
	}
	tiRen := getTableImpact(t, rRen)
	renOld := findImpactTable(t, tiRen, "old_billing")
	renNew := findImpactTable(t, tiRen, "new_billing")
	if !slices.Equal(renOld["repositories"].([]any), []any{"worker"}) || renOld["match_count"].(float64) != 1 {
		t.Fatalf("expected worker match for renamed old_billing: %+v", renOld)
	}
	if !slices.Equal(renNew["repositories"].([]any), []any{"worker"}) || renNew["match_count"].(float64) != 1 {
		t.Fatalf("expected worker match for renamed new_billing: %+v", renNew)
	}

	// 5. Worktree mode (--worktree): reads new side from worktree, while searched repo reads fixed HEAD (ignoring uncommitted edits in worker).
	testgit.Write(t, fx.backendDir, "db/migrations/006_worktree.sql", "CREATE TABLE worktree_events (id BIGINT);\n")
	testgit.Write(t, fx.workerDir, "jobs/uncommitted_only.sql", "SELECT * FROM worktree_events;\n")
	rWT, _ := run(t, fx.root, 0, "impact", "--repo", "backend", "--base", headRen, "--worktree",
		"--search-repo", "worker", "--json")
	resultField(t, rWT, "compare_mode", "worktree")
	tiWT := getTableImpact(t, rWT)
	wtTbl := findImpactTable(t, tiWT, "worktree_events")
	// Worker's committed jobs/orders.go has 1 match; uncommitted_only.sql must NOT be scanned.
	if wtTbl["match_count"].(float64) != 1 {
		t.Fatalf("expected exactly 1 committed match in worker for worktree_events, got %+v", wtTbl)
	}
}

func TestImpactTableUnknownTablesEmitsReviewRequired(t *testing.T) {
	fx := setupImpactTableFixture(t)
	testgit.Write(t, fx.backendDir, "README.md", "init\n")
	base := commit(t, fx.backendDir, "base")

	// Migration matching table_sources with no extractable table name.
	testgit.Write(t, fx.backendDir, "db/migrations/099_comment_only.sql", "-- just a note\nSELECT 1;\n")
	head := commit(t, fx.backendDir, "unextractable migration")

	r, _ := run(t, fx.root, 0, "impact", "--repo", "backend", "--base", base, "--head", head, "--json")
	if r.Status != "completed_with_issues" {
		t.Fatalf("expected completed_with_issues, got %q", r.Status)
	}
	expectDiagnostic(t, r, "KET_IMPACT_TABLE_UNKNOWN")
	foundReview := false
	for _, d := range r.Diagnostics {
		if d.Code == "KET_IMPACT_TABLE_UNKNOWN" && d.Severity == "REVIEW_REQUIRED" && d.File == "db/migrations/099_comment_only.sql" {
			foundReview = true
		}
	}
	if !foundReview {
		t.Fatalf("expected REVIEW_REQUIRED KET_IMPACT_TABLE_UNKNOWN on db/migrations/099_comment_only.sql, got %+v", r.Diagnostics)
	}

	ti := getTableImpact(t, r)
	unknowns := ti["unknown_tables"].([]any)
	if len(unknowns) != 1 {
		t.Fatalf("expected 1 unknown_tables entry, got %+v", unknowns)
	}
	u := unknowns[0].(map[string]any)
	if u["path"] != "db/migrations/099_comment_only.sql" || u["reason"] == "" {
		t.Fatalf("unexpected unknown_tables entry: %+v", u)
	}
	if len(ti["tables"].([]any)) != 0 {
		t.Fatalf("expected 0 extracted tables, got %+v", ti["tables"])
	}

	// Text output should mention unknown table source.
	_, textOut := run(t, fx.root, 0, "impact", "--repo", "backend", "--base", base, "--head", head)
	if !strings.Contains(textOut, "db/migrations/099_comment_only.sql") {
		t.Fatalf("text output missing unknown table source path:\n%s", textOut)
	}
}

func TestImpactTableSearchRepoFilterRevPinningAndInvalidRevPartialResults(t *testing.T) {
	fx := setupImpactTableFixture(t)
	testgit.Write(t, fx.backendDir, "README.md", "init\n")
	base := commit(t, fx.backendDir, "base")
	testgit.Write(t, fx.backendDir, "db/migrations/001_points.sql", "CREATE TABLE points_ledger (id BIGINT);\n")
	head := commit(t, fx.backendDir, "add points_ledger")

	// 1. Filter via --search-repo worker only -> reporting (unbound) & analytics are NOT searched and no unbound diagnostic is emitted.
	rFilter, _ := run(t, fx.root, 0, "impact", "--repo", "backend", "--base", base, "--head", head,
		"--search-repo", "worker", "--json")
	if rFilter.Status != "completed" {
		t.Fatalf("expected clean completed status when unbound repo excluded, got %q diagnostics=%+v", rFilter.Status, rFilter.Diagnostics)
	}
	tiFilter := getTableImpact(t, rFilter)
	if len(tiFilter["repositories"].([]any)) != 1 {
		t.Fatalf("expected only 1 searched repo, got %+v", tiFilter["repositories"])
	}
	pts := findImpactTable(t, tiFilter, "points_ledger")
	if !slices.Equal(pts["repositories"].([]any), []any{"worker"}) || pts["match_count"].(float64) != 2 {
		t.Fatalf("unexpected filtered worker matches: %+v", pts)
	}

	// 2. Pin --rev worker=workerV1 (before points_ledger was referenced in worker) -> 0 matches in worker at v1!
	rPin, _ := run(t, fx.root, 0, "impact", "--repo", "backend", "--base", base, "--head", head,
		"--search-repo", "worker", "--rev", "worker="+fx.workerV1, "--json")
	tiPin := getTableImpact(t, rPin)
	if w := findImpactRepo(t, tiPin, "worker"); w["revision"] != fx.workerV1 || w["requested_revision"] != fx.workerV1 {
		t.Fatalf("worker not pinned to v1: %+v", w)
	}
	ptsPin := findImpactTable(t, tiPin, "points_ledger")
	if ptsPin["match_count"].(float64) != 0 || len(ptsPin["matches"].([]any)) != 0 {
		t.Fatalf("expected 0 matches at workerV1, got %+v", ptsPin)
	}

	// 3. Explicit invalid --rev analytics=<missingSHA> -> exit 2 while keeping partial results from worker!
	badSHA := strings.Repeat("d", 40)
	rBad, _ := run(t, fx.root, 2, "impact", "--repo", "backend", "--base", base, "--head", head,
		"--search-repo", "worker", "--search-repo", "analytics",
		"--rev", "analytics="+badSHA, "--json")
	if rBad.Status != "incomplete" {
		t.Fatalf("expected incomplete status on invalid --rev, got %q", rBad.Status)
	}
	expectDiagnostic(t, rBad, "KET_GIT_REV_UNAVAILABLE")
	tiBad := getTableImpact(t, rBad)
	if w := findImpactRepo(t, tiBad, "worker"); w["scanned"] != true || w["revision"] != fx.workerV2 {
		t.Fatalf("expected worker partial scan to succeed: %+v", w)
	}
	if an := findImpactRepo(t, tiBad, "analytics"); an["scanned"] != false || an["reason"] != "revision_unavailable" || an["revision"] != nil {
		t.Fatalf("expected analytics revision_unavailable: %+v", an)
	}
	ptsBad := findImpactTable(t, tiBad, "points_ledger")
	if !slices.Equal(ptsBad["repositories"].([]any), []any{"worker"}) || ptsBad["match_count"].(float64) != 2 {
		t.Fatalf("expected partial worker matches preserved on exit 2: %+v", ptsBad)
	}

	// 4. Undeclared --search-repo or --rev ID exits 1 with KET_REPOSITORY_UNKNOWN.
	rUnkSearch, _ := run(t, fx.root, 1, "impact", "--repo", "backend", "--base", base, "--head", head,
		"--search-repo", "ghost", "--json")
	expectDiagnostic(t, rUnkSearch, "KET_REPOSITORY_UNKNOWN")

	rUnkRev, _ := run(t, fx.root, 1, "impact", "--repo", "backend", "--base", base, "--head", head,
		"--rev", "ghost="+badSHA, "--json")
	expectDiagnostic(t, rUnkRev, "KET_REPOSITORY_UNKNOWN")
}

func TestImpactNoTableImpactFlag(t *testing.T) {
	fx := setupImpactTableFixture(t)
	testgit.Write(t, fx.backendDir, "README.md", "init\n")
	base := commit(t, fx.backendDir, "base")
	testgit.Write(t, fx.backendDir, "db/migrations/001_points.sql", "CREATE TABLE points_ledger (id BIGINT);\n")
	testgit.Write(t, fx.backendDir, "db/migrations/002_empty.sql", "-- no tables\n")
	head := commit(t, fx.backendDir, "migrations")

	r, _ := run(t, fx.root, 0, "impact", "--repo", "backend", "--base", base, "--head", head,
		"--no-table-impact", "--json")
	if r.Status != "completed" {
		t.Fatalf("expected clean completed with --no-table-impact, got %q diagnostics=%+v", r.Status, r.Diagnostics)
	}
	if _, exists := r.Result["table_impact"]; exists {
		t.Fatalf("--no-table-impact must omit table_impact: %+v", r.Result)
	}
	resultField(t, r, "mapping_coverage", "FULL")
	if len(r.Result["changed_files"].([]any)) != 2 {
		t.Fatalf("expected 2 path-level changed_files: %+v", r.Result["changed_files"])
	}
	for _, d := range r.Diagnostics {
		if d.Code == "KET_IMPACT_TABLE_UNKNOWN" || d.Code == "KET_REPOSITORY_MAPPING_REQUIRED" {
			t.Fatalf("unexpected table impact diagnostic when --no-table-impact set: %+v", d)
		}
	}

	_, textOut := run(t, fx.root, 0, "impact", "--repo", "backend", "--base", base, "--head", head, "--no-table-impact")
	if strings.Contains(textOut, "Table impact") || strings.Contains(textOut, "points_ledger") && !strings.Contains(textOut, "contract\tpoints_ledger") {
		t.Fatalf("unexpected table impact text when --no-table-impact set:\n%s", textOut)
	}
}

func TestImpactTableReadOnlyAndDeterministic(t *testing.T) {
	fx := setupImpactTableFixture(t)
	testgit.Write(t, fx.backendDir, "README.md", "init\n")
	base := commit(t, fx.backendDir, "base")
	testgit.Write(t, fx.backendDir, "db/migrations/001_multi.sql", `
CREATE TABLE points_ledger (id BIGINT);
CREATE TABLE legacy_orders (id BIGINT);
`)
	head := commit(t, fx.backendDir, "multi tables")

	// Dirty worktrees in all repos; commit-mode impact must be completely read-only and deterministic.
	testgit.Write(t, fx.root, "untracked_knowledge.txt", "keep\n")
	testgit.Write(t, fx.backendDir, "db/migrations/uncommitted.sql", "CREATE TABLE ignored_uncommitted (id INT);\n")
	testgit.Write(t, fx.workerDir, "jobs/uncommitted.sql", "SELECT * FROM points_ledger;\n")

	statusBefore := map[string]string{
		"knowledge": testgit.Run(t, fx.root, "status", "--porcelain"),
		"backend":   testgit.Run(t, fx.backendDir, "status", "--porcelain"),
		"worker":    testgit.Run(t, fx.workerDir, "status", "--porcelain"),
		"analytics": testgit.Run(t, fx.analyticsDir, "status", "--porcelain"),
	}

	args := []string{"impact", "--repo", "backend", "--base", base, "--head", head, "--json"}
	_, raw1 := run(t, fx.root, 0, args...)
	_, raw2 := run(t, fx.root, 0, args...)
	if raw1 != raw2 {
		t.Fatalf("ket impact --json was not deterministic:\nrun1=%s\nrun2=%s", raw1, raw2)
	}

	// Also run text output mode.
	_, textOut := run(t, fx.root, 0, "impact", "--repo", "backend", "--base", base, "--head", head)
	if !strings.Contains(textOut, "points_ledger") || !strings.Contains(textOut, "legacy_orders") || !strings.Contains(textOut, "UNDETERMINED") {
		t.Fatalf("expected table impact summary in text output:\n%s", textOut)
	}

	for name, dir := range map[string]string{
		"knowledge": fx.root,
		"backend":   fx.backendDir,
		"worker":    fx.workerDir,
		"analytics": fx.analyticsDir,
	} {
		if after := testgit.Run(t, dir, "status", "--porcelain"); after != statusBefore[name] {
			t.Fatalf("ket impact mutated %s worktree:\nbefore=%q\nafter=%q", name, statusBefore[name], after)
		}
	}
}

func TestImpactTableEdgeCasesNonMatchingBinaryAlterRenameAndPinnedKnowledge(t *testing.T) {
	fx := setupImpactTableFixture(t)
	testgit.Write(t, fx.backendDir, "README.md", "v1\n")
	base := commit(t, fx.backendDir, "base")

	// 1. Diff touching only non-table-source file -> no spurious unbound repo diagnostics, empty tables/repos.
	testgit.Write(t, fx.backendDir, "README.md", "v2\n")
	headReadme := commit(t, fx.backendDir, "readme only")
	rReadme, _ := run(t, fx.root, 0, "impact", "--repo", "backend", "--base", base, "--head", headReadme, "--json")
	tiReadme := getTableImpact(t, rReadme)
	if len(tiReadme["tables"].([]any)) != 0 || len(tiReadme["unknown_tables"].([]any)) != 0 || len(tiReadme["repositories"].([]any)) != 0 {
		t.Fatalf("expected empty table_impact for non-migration diff, got %+v", tiReadme)
	}
	for _, d := range rReadme.Diagnostics {
		if d.Code == "KET_REPOSITORY_MAPPING_REQUIRED" || d.Code == "KET_IMPACT_TABLE_UNKNOWN" {
			t.Fatalf("unexpected table diagnostic on non-migration diff: %+v", d)
		}
	}

	// 2. Added migration with ALTER TABLE ... RENAME TO ... + binary file under table_sources.
	testgit.Write(t, fx.backendDir, "db/migrations/010_alter_rename.sql", "ALTER TABLE legacy_orders RENAME TO new_orders;\n")
	testgit.Write(t, fx.backendDir, "db/migrations/011_binary.sql", "\x00\x01CREATE TABLE binary_tbl (id INT);\x00")
	headEdge := commit(t, fx.backendDir, "alter rename and binary")

	// Update knowledge repo to remove legacy_orders contract, then run with --knowledge-rev pinned to v1.
	if err := os.Remove(filepath.Join(fx.root, "knowledge/contracts/data/legacy_orders.meta.json")); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(fx.root, "knowledge/contracts/data/legacy_orders.md")); err != nil {
		t.Fatal(err)
	}
	commit(t, fx.root, "remove legacy_orders contract")

	rEdge, _ := run(t, fx.root, 0, "impact", "--repo", "backend", "--base", headReadme, "--head", headEdge,
		"--knowledge-rev", fx.knowledgeSHA, "--search-repo", "worker", "--json")
	tiEdge := getTableImpact(t, rEdge)
	leg := findImpactTable(t, tiEdge, "legacy_orders")
	if leg["contract_id"] != "legacy_orders" || !slices.Equal(leg["owners"].([]any), []any{"@bob", "@carol"}) {
		t.Fatalf("pinned --knowledge-rev did not resolve historical contract: %+v", leg)
	}
	newOrd := findImpactTable(t, tiEdge, "new_orders")
	if newOrd["contract_id"] != nil || newOrd["match_count"].(float64) != 1 {
		t.Fatalf("expected new_orders from ALTER TABLE RENAME TO: %+v", newOrd)
	}
	unknowns := tiEdge["unknown_tables"].([]any)
	if len(unknowns) != 1 || unknowns[0].(map[string]any)["path"] != "db/migrations/011_binary.sql" || unknowns[0].(map[string]any)["reason"] != "binary_file" {
		t.Fatalf("expected binary_file in unknown_tables, got %+v", unknowns)
	}
	expectDiagnostic(t, rEdge, "KET_IMPACT_TABLE_UNKNOWN")
}

func TestImpactAndPRValidateInvalidRevWithoutExtractedTables(t *testing.T) {
	fx := setupImpactTableFixture(t)
	badSHA := strings.Repeat("d", 40)

	testgit.Write(t, fx.backendDir, "README.md", "v1\n")
	base := commit(t, fx.backendDir, "base")

	// 1. Non-table-source diff (no sourceChanges) with invalid --rev -> exit 2, KET_GIT_REV_UNAVAILABLE, partial results kept.
	testgit.Write(t, fx.backendDir, "README.md", "v2\n")
	headReadme := commit(t, fx.backendDir, "readme only")

	r1, _ := run(t, fx.root, 2, "impact", "--repo", "backend", "--base", base, "--head", headReadme,
		"--rev", "worker="+badSHA, "--json")
	expectDiagnostic(t, r1, "KET_GIT_REV_UNAVAILABLE")
	if len(r1.Result["changed_files"].([]any)) != 1 {
		t.Fatalf("expected partial changed_files preserved, got %+v", r1.Result)
	}

	// 2. Comment-only migration (no extracted tables) with invalid --rev -> exit 2, KET_GIT_REV_UNAVAILABLE, unknown_tables kept.
	testgit.Write(t, fx.backendDir, "db/migrations/099_comment.sql", "-- no DDL here\nSELECT 1;\n")
	headEmptyMig := commit(t, fx.backendDir, "empty migration")

	r2, _ := run(t, fx.root, 2, "impact", "--repo", "backend", "--base", headReadme, "--head", headEmptyMig,
		"--rev", "worker="+badSHA, "--json")
	expectDiagnostic(t, r2, "KET_GIT_REV_UNAVAILABLE")
	ti2 := getTableImpact(t, r2)
	if len(ti2["unknown_tables"].([]any)) != 1 {
		t.Fatalf("expected partial unknown_tables preserved, got %+v", ti2)
	}

	// 3. Extracted table with --search-repo worker, plus invalid --rev analytics=<bad> (unsearched repo) -> exit 2, partial worker scan kept.
	testgit.Write(t, fx.backendDir, "db/migrations/100_points.sql", "CREATE TABLE points_ledger (id BIGINT);\n")
	headPts := commit(t, fx.backendDir, "add points_ledger")

	r3, _ := run(t, fx.root, 2, "impact", "--repo", "backend", "--base", headEmptyMig, "--head", headPts,
		"--search-repo", "worker", "--rev", "analytics="+badSHA, "--json")
	expectDiagnostic(t, r3, "KET_GIT_REV_UNAVAILABLE")
	ti3 := getTableImpact(t, r3)
	pts3 := findImpactTable(t, ti3, "points_ledger")
	if pts3["match_count"].(float64) != 2 {
		t.Fatalf("expected partial worker matches preserved, got %+v", pts3)
	}

	// 4. PR validate with staleness disabled and non-table-source diff + invalid --rev -> exit 2, KET_GIT_REV_UNAVAILABLE.
	editJSON(t, fx.root, configFile, func(c map[string]any) {
		c["staleness"] = map[string]any{"enabled": false}
	})
	govDisabled := commit(t, fx.root, "staleness disabled")

	r4, _ := run(t, fx.root, 2, "validate", "--repo", "backend", "--base", base, "--head", headReadme,
		"--governance-baseline", govDisabled, "--rev", "worker="+badSHA, "--json")
	expectDiagnostic(t, r4, "KET_GIT_REV_UNAVAILABLE")
	if r4.Result["impact"] == nil {
		t.Fatalf("expected partial PR impact result preserved, got %+v", r4.Result)
	}

	// 5. PR validate with --no-table-impact and staleness disabled + invalid --rev -> exit 2, KET_GIT_REV_UNAVAILABLE.
	r5, _ := run(t, fx.root, 2, "validate", "--repo", "backend", "--base", base, "--head", headReadme,
		"--governance-baseline", govDisabled, "--no-table-impact", "--rev", "worker="+badSHA, "--json")
	expectDiagnostic(t, r5, "KET_GIT_REV_UNAVAILABLE")
	if r5.Result["impact"] == nil {
		t.Fatalf("expected partial PR impact result preserved, got %+v", r5.Result)
	}

	// 6. PR validate with staleness enabled, no checkpointed rules/contracts, non-table-source diff + invalid --rev -> exit 2.
	editJSON(t, fx.root, configFile, func(c map[string]any) {
		c["staleness"] = map[string]any{"enabled": true}
	})
	govEnabled := commit(t, fx.root, "staleness enabled")

	r6, _ := run(t, fx.root, 2, "validate", "--repo", "backend", "--base", base, "--head", headReadme,
		"--governance-baseline", govEnabled, "--rev", "worker="+badSHA, "--json")
	expectDiagnostic(t, r6, "KET_GIT_REV_UNAVAILABLE")
	if r6.Result["impact"] == nil {
		t.Fatalf("expected partial PR impact result preserved, got %+v", r6.Result)
	}
}

func TestImpactTableOneSidedReadFailureEmitsUnknownAndStillScans(t *testing.T) {
	fx := setupImpactTableFixture(t)
	testgit.Write(t, fx.backendDir, "db/migrations/001_mod.sql", "CREATE TABLE points_ledger (id BIGINT);\n")
	base := commit(t, fx.backendDir, "base with valid sql")

	// Modify migration so head side becomes binary (unreadable as text), while base side still has points_ledger.
	testgit.Write(t, fx.backendDir, "db/migrations/001_mod.sql", "\x00\x01binary-payload\x00\xff")
	head := commit(t, fx.backendDir, "head binary migration")

	r, _ := run(t, fx.root, 0, "impact", "--repo", "backend", "--base", base, "--head", head,
		"--search-repo", "worker", "--json")
	if r.Status != "completed_with_issues" {
		t.Fatalf("expected completed_with_issues on one-sided read failure, got %q diagnostics=%+v", r.Status, r.Diagnostics)
	}
	expectDiagnostic(t, r, "KET_IMPACT_TABLE_UNKNOWN")
	foundReview := false
	for _, d := range r.Diagnostics {
		if d.Code == "KET_IMPACT_TABLE_UNKNOWN" && d.Severity == "REVIEW_REQUIRED" && d.File == "db/migrations/001_mod.sql" {
			foundReview = true
		}
	}
	if !foundReview {
		t.Fatalf("expected REVIEW_REQUIRED KET_IMPACT_TABLE_UNKNOWN on db/migrations/001_mod.sql, got %+v", r.Diagnostics)
	}

	ti := getTableImpact(t, r)
	unknowns := ti["unknown_tables"].([]any)
	if len(unknowns) != 1 {
		t.Fatalf("expected 1 unknown_tables entry for one-sided failure, got %+v", unknowns)
	}
	u := unknowns[0].(map[string]any)
	if u["path"] != "db/migrations/001_mod.sql" || u["reason"] != "binary_file" {
		t.Fatalf("unexpected unknown_tables entry: %+v", u)
	}

	// Base side table must STILL be extracted and scanned in worker.
	pts := findImpactTable(t, ti, "points_ledger")
	if pts["declared"] != true || pts["contract_id"] != "points_ledger" || pts["match_count"].(float64) != 2 {
		t.Fatalf("expected base-side points_ledger to still be scanned, got %+v", pts)
	}
}

func TestImpactTableCaseInsensitiveContractCanonicalization(t *testing.T) {
	fx := setupImpactTableFixture(t)
	testgit.Write(t, fx.backendDir, "db/migrations/001_upper.sql", "CREATE TABLE POINTS_LEDGER (id BIGINT);\n")
	base := commit(t, fx.backendDir, "base upper")
	testgit.Write(t, fx.backendDir, "db/migrations/001_upper.sql", "ALTER TABLE Points_Ledger ADD COLUMN note TEXT;\n")
	head := commit(t, fx.backendDir, "head mixed")

	r, _ := run(t, fx.root, 0, "impact", "--repo", "backend", "--base", base, "--head", head,
		"--search-repo", "worker", "--json")
	ti := getTableImpact(t, r)
	tables := ti["tables"].([]any)
	if len(tables) != 1 {
		t.Fatalf("expected 1 deduplicated canonical table entry, got %+v", tables)
	}
	pts := findImpactTable(t, ti, "points_ledger")
	if pts["declared"] != true || pts["contract_id"] != "points_ledger" || !slices.Equal(pts["owners"].([]any), []any{"@alice"}) {
		t.Fatalf("expected uppercase/mixed DDL table to match declared contract points_ledger, got %+v", pts)
	}
	if pts["match_count"].(float64) != 2 {
		t.Fatalf("expected worker matches for canonicalized points_ledger, got %+v", pts)
	}
}


