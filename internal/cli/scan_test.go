package cli

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"ket/internal/testgit"
	"ket/schemas/v2"
)

func setupScanFixture(t *testing.T) (knowledgeRoot, backendDir, workerDir, knowledgeSHA, backendSHA, workerSHA string) {
	t.Helper()
	temporaryConfig(t, t.TempDir())
	knowledgeRoot = testgit.Init(t, "sha1")
	run(t, knowledgeRoot, 0, "setup", "--yes", "--project-id", "scan-demo")

	backendDir = testgit.Init(t, "sha1")
	workerDir = testgit.Init(t, "sha1")

	// Backend repo: migration DDL, declared writer in internal/points, ORM model, binary file, ignored file, dynamic SQL.
	testgit.Write(t, backendDir, "db/migrations/001_init.sql", `
CREATE TABLE IF NOT EXISTS public.points_ledger (
    id BIGINT PRIMARY KEY,
    user_id BIGINT NOT NULL,
    delta INT NOT NULL
);
CREATE TABLE audit_events (
    id BIGINT PRIMARY KEY,
    payload TEXT
);
`)
	testgit.Write(t, backendDir, "internal/points/store.go", `package points

func Credit(userID int64, delta int) string {
	return "INSERT INTO points_ledger (user_id, delta) VALUES ($1, $2)"
}

func Balance(userID int64) string {
	return "SELECT SUM(delta) FROM points_ledger WHERE user_id = $1"
}

func IgnorePrefix() string {
	// Identifier boundary check: must NOT match points_ledger
	return "SELECT * FROM points_ledger_archive JOIN my_points_ledger ON 1=1 WHERE points_ledger2 = 1"
}
`)
	testgit.Write(t, backendDir, "internal/points/model.go", `package points

type PointsLedger struct{}

func (PointsLedger) TableName() string { return "points_ledger" }
`)
	testgit.Write(t, backendDir, "internal/points/dynamic.go", `package points

const tableName = "points_ledger"
`)
	// Binary file containing table name bytes + NUL: must be skipped cleanly.
	testgit.Write(t, backendDir, "assets/icon.bin", "\x00\x01SELECT * FROM points_ledger\x00\xff")
	// Ignored path that mentions points_ledger: must be excluded by ignore_globs.
	testgit.Write(t, backendDir, "vendor/lib/ref.sql", "SELECT * FROM points_ledger;\n")
	// Extra pattern custom migration under db/migrations (also covered by ignore_globs to verify table_sources override).
	testgit.Write(t, backendDir, "db/migrations/002_custom.rb", `create_table :loyalty_tiers do |t|
  t.string :name
end
`)
	backendSHA = commit(t, backendDir, "backend v1")

	// Worker repo: undeclared reader of points_ledger + declared writer of billing_invoices (not actually writing -> missing role warning).
	testgit.Write(t, workerDir, "jobs/export.sql", `
SELECT user_id, delta
FROM
    points_ledger
WHERE delta > 0;
`)
	testgit.Write(t, workerDir, "jobs/cleanup.go", `package jobs
// just a note about billing_invoices
`)
	workerSHA = commit(t, workerDir, "worker v1")

	// Configure knowledge repo with 3 repos: backend (bound), worker (bound), reporting (unbound).
	editJSON(t, filepath.Join(knowledgeRoot, defaultKnowledgeDir), configFile, func(c map[string]any) {
		c["capabilities"] = []map[string]any{
			{"id": "points", "owners": []string{"@alice"}},
			{"id": "billing", "owners": []string{"@bob"}},
		}
		c["repositories"] = []map[string]any{
			{"id": "backend", "role": "service", "location": "external"},
			{"id": "worker", "role": "worker", "location": "external"},
			{"id": "reporting", "role": "analytics", "location": "external"},
		}
		c["scan"] = map[string]any{
			"table_sources": []map[string]any{
				{"repository": "backend", "globs": []string{"db/migrations/**"}},
			},
			"extra_patterns": []map[string]any{
				{"id": "rails-create-table", "regex": `create_table\s+:([a-z_][a-z0-9_]*)`, "group": 1},
			},
			"ignore_globs": []string{"vendor/**", "db/**"},
			"limits": map[string]any{
				"max_files":       1000,
				"max_file_bytes":  1048576,
				"max_total_bytes": 16777216,
			},
		}
	})

	const contractsDir = "contracts/data"
	pointsMeta := map[string]any{
		"schema_version":   2,
		"contract_id":      "points_ledger",
		"document":         "points_ledger.md",
		"kind":             "data_table",
		"status":           "recorded",
		"provenance":       "written",
		"tables":           []map[string]any{{"name": "points_ledger", "description": "User points ledger"}},
		"owner_repository": "backend",
		"owners":           []string{"@alice"},
		"declared_writers": []map[string]any{
			{"repository_id": "backend", "paths": []string{"internal/points/**"}},
		},
		"declared_readers": []map[string]any{
			{"repository_id": "backend"},
			{"repository_id": "reporting"},
		},
		"capabilities": []string{"points"},
		"change_rules": "Additive columns only.",
	}
	writeContract(t, knowledgeRoot, contractsDir, "points_ledger", pointsMeta, "# Points Ledger\n")

	billingMeta := map[string]any{
		"schema_version":   2,
		"contract_id":      "billing_invoices",
		"document":         "billing_invoices.md",
		"kind":             "data_table",
		"status":           "recorded",
		"provenance":       "written",
		"tables":           []map[string]any{{"name": "billing_invoices"}},
		"owner_repository": "backend",
		"owners":           []string{"@bob"},
		"declared_writers": []map[string]any{
			{"repository_id": "worker"},
		},
		"declared_readers": []map[string]any{
			{"repository_id": "reporting"},
		},
		"capabilities": []string{"billing"},
		"change_rules": "Notify billing team.",
	}
	writeContract(t, knowledgeRoot, contractsDir, "billing_invoices", billingMeta, "# Billing Invoices\n")

	knowledgeSHA = commit(t, knowledgeRoot, "knowledge v1")

	// Bind backend and worker, leaving reporting unbound.
	run(t, knowledgeRoot, 0, "repo", "bind", "backend", backendDir, "--json")
	run(t, knowledgeRoot, 0, "repo", "bind", "worker", workerDir, "--json")

	return knowledgeRoot, backendDir, workerDir, knowledgeSHA, backendSHA, workerSHA
}

func findScanTable(t *testing.T, r v2.Response, name string) map[string]any {
	t.Helper()
	tables, ok := r.Result["tables"].([]any)
	if !ok {
		t.Fatalf("missing tables in result: %+v", r.Result)
	}
	for _, raw := range tables {
		tbl := raw.(map[string]any)
		if tbl["name"] == name {
			return tbl
		}
	}
	t.Fatalf("table %q not found in %+v", name, tables)
	return nil
}

func findScanRepo(t *testing.T, r v2.Response, id string) map[string]any {
	t.Helper()
	repos, ok := r.Result["repositories"].([]any)
	if !ok {
		t.Fatalf("missing repositories in result: %+v", r.Result)
	}
	for _, raw := range repos {
		repo := raw.(map[string]any)
		if repo["repository_id"] == id {
			return repo
		}
	}
	t.Fatalf("repository %q not found in %+v", id, repos)
	return nil
}

func TestScanMultiRepoCoreClassificationsDiscrepanciesAndDeterminism(t *testing.T) {
	root, backendDir, workerDir, knowledgeSHA, backendSHA, workerSHA := setupScanFixture(t)

	// Make uncommitted worktree changes in both code repos and knowledge repo: scan MUST ignore them and never mutate worktrees.
	testgit.Write(t, backendDir, "internal/points/uncommitted.go", `const q = "DELETE FROM points_ledger"`)
	testgit.Write(t, workerDir, "jobs/uncommitted.sql", "INSERT INTO billing_invoices VALUES (1);")
	testgit.Write(t, root, ".ket/contracts/data/uncommitted.md", "# Draft\n")

	r, raw1 := run(t, root, 0, "scan", "--json")
	_, raw2 := run(t, root, 0, "scan", "--json")
	if raw1 != raw2 {
		t.Fatalf("ket scan --json was not deterministic:\nrun1=%s\nrun2=%s", raw1, raw2)
	}

	// Envelope & top-level fields.
	if r.Command != "scan" {
		t.Fatalf("command = %q, want scan", r.Command)
	}
	resultField(t, r, "knowledge_revision", knowledgeSHA)
	resultField(t, r, "coverage", "PARTIAL")

	// Limitations must mention dynamic SQL, views, triggers, stored procedures, sync/reporting jobs, ORM mappings.
	lims, ok := r.Result["limitations"].([]any)
	if !ok || len(lims) == 0 {
		t.Fatalf("missing limitations: %+v", r.Result["limitations"])
	}
	joinedLims := strings.ToLower(strings.Join(func() []string {
		out := make([]string, len(lims))
		for i, v := range lims {
			out[i] = v.(string)
		}
		return out
	}(), "\n"))
	for _, term := range []string{"dynamic sql", "view", "trigger", "stored procedure", "sync", "reporting", "orm"} {
		if !strings.Contains(joinedLims, term) {
			t.Fatalf("limitations missing %q: %s", term, joinedLims)
		}
	}

	// Repositories reporting.
	bRepo := findScanRepo(t, r, "backend")
	if bRepo["revision"] != backendSHA || bRepo["scanned"] != true || bRepo["complete"] != true {
		t.Fatalf("unexpected backend repo state: %+v", bRepo)
	}
	wRepo := findScanRepo(t, r, "worker")
	if wRepo["revision"] != workerSHA || wRepo["scanned"] != true || wRepo["complete"] != true {
		t.Fatalf("unexpected worker repo state: %+v", wRepo)
	}
	repRepo := findScanRepo(t, r, "reporting")
	if repRepo["revision"] != nil || repRepo["scanned"] != false || repRepo["reason"] == "" {
		t.Fatalf("unexpected unbound reporting repo state: %+v", repRepo)
	}

	// Unbound reporting repo must be in omitted[] and emit REVIEW_REQUIRED diagnostic.
	omitted := r.Result["omitted"].([]any)
	if !slices.ContainsFunc(omitted, func(v any) bool {
		m := v.(map[string]any)
		return m["repository_id"] == "reporting" && m["scope"] == "repository"
	}) {
		t.Fatalf("reporting missing from omitted: %+v", omitted)
	}
	expectDiagnostic(t, r, "KET_REPOSITORY_MAPPING_REQUIRED")

	// points_ledger matches: verify DDL (even though db/** is in ignore_globs!), suspected_write, suspected_read, orm, unknown;
	// verify vendor/lib/ref.sql was ignored, assets/icon.bin skipped, and identifier boundaries respected.
	pl := findScanTable(t, r, "points_ledger")
	if pl["declared"] != true || pl["contract_id"] != "points_ledger" {
		t.Fatalf("unexpected points_ledger header: %+v", pl)
	}
	matches := pl["matches"].([]any)
	seenClass := map[string]bool{}
	for _, raw := range matches {
		m := raw.(map[string]any)
		pathStr := m["path"].(string)
		if strings.HasPrefix(pathStr, "vendor/") || pathStr == "assets/icon.bin" || strings.Contains(pathStr, "uncommitted") {
			t.Fatalf("unexpected match from ignored/binary/uncommitted file: %+v", m)
		}
		key := m["repository_id"].(string) + ":" + pathStr + ":" + m["classification"].(string)
		seenClass[key] = true
		if m["line"].(float64) < 1 || m["count"].(float64) < 1 {
			t.Fatalf("invalid line/count in match: %+v", m)
		}
	}
	for _, want := range []string{
		"backend:db/migrations/001_init.sql:ddl",
		"backend:internal/points/store.go:suspected_write",
		"backend:internal/points/store.go:suspected_read",
		"backend:internal/points/model.go:orm",
		"backend:internal/points/dynamic.go:unknown",
		"worker:jobs/export.sql:suspected_read",
	} {
		if !seenClass[want] {
			t.Fatalf("missing expected match %q; got %+v", want, matches)
		}
	}

	// Discrepancies on points_ledger:
	// - worker is an undeclared reader -> REVIEW_REQUIRED
	// - reporting is declared reader, BUT unbound (incomplete) -> MUST NOT emit declared_role_not_observed WARNING!
	plDiscs := pl["discrepancies"].([]any)
	hasWorkerUndeclared := false
	for _, raw := range plDiscs {
		d := raw.(map[string]any)
		if d["repository_id"] == "worker" && d["role"] == "reader" && d["severity"] == "REVIEW_REQUIRED" {
			hasWorkerUndeclared = true
		}
		if d["repository_id"] == "reporting" {
			t.Fatalf("unbound repo reporting must NOT emit false missing-role warning: %+v", d)
		}
	}
	if !hasWorkerUndeclared {
		t.Fatalf("expected undeclared reader discrepancy for worker in %+v", plDiscs)
	}
	if !contractHasDiagnostic(r, "KET_SCAN_UNDECLARED_CONSUMER", "REVIEW_REQUIRED") {
		t.Fatalf("expected REVIEW_REQUIRED KET_SCAN_UNDECLARED_CONSUMER, got %+v", r.Diagnostics)
	}

	// Discrepancies on billing_invoices:
	// - worker IS declared writer AND worker was completely scanned, but has NO write -> MUST emit WARNING!
	// - reporting IS declared reader, but unbound -> MUST NOT emit WARNING!
	bi := findScanTable(t, r, "billing_invoices")
	biDiscs := bi["discrepancies"].([]any)
	hasWorkerMissing := false
	for _, raw := range biDiscs {
		d := raw.(map[string]any)
		if d["repository_id"] == "worker" && d["role"] == "writer" && d["severity"] == "WARNING" {
			hasWorkerMissing = true
		}
		if d["repository_id"] == "reporting" {
			t.Fatalf("unbound repo reporting must NOT emit false missing-role warning on billing_invoices: %+v", d)
		}
	}
	if !hasWorkerMissing {
		t.Fatalf("expected missing declared writer WARNING for worker in %+v", biDiscs)
	}
	if !contractHasDiagnostic(r, "KET_SCAN_DECLARED_ROLE_UNOBSERVED", "WARNING") {
		t.Fatalf("expected WARNING KET_SCAN_DECLARED_ROLE_UNOBSERVED, got %+v", r.Diagnostics)
	}

	// Text output must also include key sections and be deterministic.
	_, text1 := run(t, root, 0, "scan")
	_, text2 := run(t, root, 0, "scan")
	if text1 != text2 {
		t.Fatalf("text scan output was not deterministic")
	}
	for _, want := range []string{knowledgeSHA, "PARTIAL", "points_ledger", "billing_invoices", "reporting", "dynamic SQL"} {
		if !strings.Contains(strings.ToLower(text1), strings.ToLower(want)) {
			t.Fatalf("text output missing %q:\n%s", want, text1)
		}
	}

	// Verify read-only: only the files we intentionally left untracked exist; nothing added or modified by scan.
	if status := testgit.Run(t, backendDir, "status", "--porcelain"); status != "?? internal/points/uncommitted.go" {
		t.Fatalf("scan mutated backend worktree: %q", status)
	}
	if status := testgit.Run(t, workerDir, "status", "--porcelain"); status != "?? jobs/uncommitted.sql" {
		t.Fatalf("scan mutated worker worktree: %q", status)
	}
}

func TestScanFiltersDiscoverAndPinnedRevisions(t *testing.T) {
	root, backendDir, workerDir, knowledgeSHA, backendSHA1, workerSHA1 := setupScanFixture(t)

	// Add a second commit to backend introducing a new write in a different path and a new table.
	testgit.Write(t, backendDir, "cmd/backfill/main.go", `package main
const q = "UPDATE points_ledger SET delta = 0"
`)
	backendSHA2 := commit(t, backendDir, "backend v2")

	// Add a second commit to knowledge removing billing_invoices contract.
	editJSON(t, filepath.Join(root, defaultKnowledgeDir), configFile, func(c map[string]any) {
		c["scan"].(map[string]any)["limits"] = map[string]any{
			"max_files":       1000,
			"max_file_bytes":  1048576,
			"max_total_bytes": 16777216,
		}
	})
	testgit.Run(t, root, "rm", "-q", ".ket/contracts/data/billing_invoices.md", ".ket/contracts/data/billing_invoices.meta.json")
	knowledgeSHA2 := commit(t, root, "remove billing contract")
	_ = knowledgeSHA2

	// 1. Pin --knowledge-rev to knowledgeSHA1 and --rev backend=backendSHA1 -> billing_invoices exists, cmd/backfill/main.go NOT seen!
	r, _ := run(t, root, 0, "scan",
		"--knowledge-rev", knowledgeSHA,
		"--rev", "backend="+backendSHA1,
		"--rev", "worker="+workerSHA1,
		"--repo", "backend",
		"--repo", "worker",
		"--json",
	)
	resultField(t, r, "knowledge_revision", knowledgeSHA)
	findScanTable(t, r, "billing_invoices")
	pl := findScanTable(t, r, "points_ledger")
	for _, raw := range pl["matches"].([]any) {
		m := raw.(map[string]any)
		if m["path"] == "cmd/backfill/main.go" {
			t.Fatalf("pinned backend v1 should not see v2 file: %+v", m)
		}
	}
	// Since --repo excluded reporting, reporting should not appear in repositories[].
	if len(r.Result["repositories"].([]any)) != 2 {
		t.Fatalf("expected 2 targeted repos, got %+v", r.Result["repositories"])
	}

	// 2. Pin --rev backend=backendSHA2 with --contract points_ledger -> sees undeclared write outside declared path internal/points/**!
	r, _ = run(t, root, 0, "scan",
		"--contract", "points_ledger",
		"--repo", "backend",
		"--rev", "backend="+backendSHA2,
		"--json",
	)
	if len(r.Result["tables"].([]any)) != 1 {
		t.Fatalf("expected 1 table for --contract points_ledger, got %+v", r.Result["tables"])
	}
	pl = findScanTable(t, r, "points_ledger")
	if !slices.ContainsFunc(pl["discrepancies"].([]any), func(v any) bool {
		d := v.(map[string]any)
		return d["repository_id"] == "backend" && d["role"] == "writer" && d["severity"] == "REVIEW_REQUIRED"
	}) {
		t.Fatalf("expected undeclared write path discrepancy in backend v2: %+v", pl["discrepancies"])
	}

	// 3. --table selects an ad-hoc table (undeclared -> declared: false, contract_id: nil).
	r, _ = run(t, root, 0, "scan", "--table", "audit_events", "--repo", "backend", "--json")
	if len(r.Result["tables"].([]any)) != 1 {
		t.Fatalf("expected 1 table for --table audit_events, got %+v", r.Result["tables"])
	}
	ae := findScanTable(t, r, "audit_events")
	if ae["declared"] != false || ae["contract_id"] != nil {
		t.Fatalf("expected undeclared audit_events with nil contract_id: %+v", ae)
	}
	if len(ae["matches"].([]any)) == 0 {
		t.Fatalf("expected DDL match for audit_events")
	}

	// 4. --discover extracts points_ledger (declared: true), audit_events (declared: false via SQL DDL),
	// and loyalty_tiers (declared: false via scan.extra_patterns), deduplicating cleanly!
	r, _ = run(t, root, 0, "scan", "--discover", "--repo", "backend", "--json")
	plDisc := findScanTable(t, r, "points_ledger")
	if plDisc["declared"] != true || plDisc["contract_id"] != "points_ledger" {
		t.Fatalf("discovered points_ledger should be declared: %+v", plDisc)
	}
	aeDisc := findScanTable(t, r, "audit_events")
	if aeDisc["declared"] != false || aeDisc["contract_id"] != nil {
		t.Fatalf("discovered audit_events should be undeclared: %+v", aeDisc)
	}
	ltDisc := findScanTable(t, r, "loyalty_tiers")
	if ltDisc["declared"] != false || ltDisc["contract_id"] != nil {
		t.Fatalf("discovered loyalty_tiers from extra_patterns should be undeclared: %+v", ltDisc)
	}
	expectDiagnostic(t, r, "KET_SCAN_UNDECLARED_TABLE")

	// 5. --repo-path override works without binding.
	reportingDir := testgit.Init(t, "sha1")
	testgit.Write(t, reportingDir, "reports/points.sql", "SELECT * FROM points_ledger;\n")
	repSHA := commit(t, reportingDir, "reporting v1")
	r, _ = run(t, root, 0, "scan",
		"--contract", "points_ledger",
		"--repo", "reporting",
		"--repo-path", "reporting="+reportingDir,
		"--json",
	)
	rep := findScanRepo(t, r, "reporting")
	if rep["revision"] != repSHA || rep["source"] != "override" || rep["scanned"] != true {
		t.Fatalf("unexpected override reporting repo: %+v", rep)
	}
	_ = workerDir
}

func TestScanUnreadableExplicitRevExits2WithPartialResults(t *testing.T) {
	root, _, _, _, backendSHA, _ := setupScanFixture(t)
	badSHA := strings.Repeat("0", 40)

	r, _ := run(t, root, 2, "scan",
		"--contract", "points_ledger",
		"--repo", "backend",
		"--repo", "worker",
		"--rev", "backend="+backendSHA,
		"--rev", "worker="+badSHA,
		"--json",
	)
	if r.Status != "incomplete" {
		t.Fatalf("status = %q, want incomplete", r.Status)
	}
	expectDiagnostic(t, r, "KET_GIT_REV_UNAVAILABLE")

	// Completed repository (backend) MUST preserve its matches in partial results!
	bRepo := findScanRepo(t, r, "backend")
	if bRepo["scanned"] != true || bRepo["revision"] != backendSHA {
		t.Fatalf("backend partial result lost: %+v", bRepo)
	}
	wRepo := findScanRepo(t, r, "worker")
	if wRepo["scanned"] != false || wRepo["revision"] != nil || wRepo["reason"] == "" {
		t.Fatalf("worker failing repo not properly reported: %+v", wRepo)
	}
	pl := findScanTable(t, r, "points_ledger")
	if len(pl["matches"].([]any)) == 0 {
		t.Fatalf("expected partial matches from completed backend repo")
	}
	omitted := r.Result["omitted"].([]any)
	if !slices.ContainsFunc(omitted, func(v any) bool {
		m := v.(map[string]any)
		return m["repository_id"] == "worker" && m["reason"] == "revision_unavailable"
	}) {
		t.Fatalf("worker omission missing: %+v", omitted)
	}

	// Non-SHA invalid explicit --rev also exits 2 and preserves partial results.
	r, _ = run(t, root, 2, "scan",
		"--contract", "points_ledger",
		"--repo", "backend",
		"--repo", "worker",
		"--rev", "worker=not-a-valid-sha",
		"--json",
	)
	expectDiagnostic(t, r, "KET_GIT_REV_UNAVAILABLE")
	if len(findScanTable(t, r, "points_ledger")["matches"].([]any)) == 0 {
		t.Fatalf("expected partial matches from backend when worker --rev is invalid")
	}
}

func TestScanLimitsEnforcementAndNoFalseWarningsOnIncompleteScope(t *testing.T) {
	t.Run("max_file_bytes", func(t *testing.T) {
		root, _, workerDir, _, _, _ := setupScanFixture(t)
		// Put a large file in worker exceeding max_file_bytes.
		testgit.Write(t, workerDir, "jobs/huge.sql", strings.Repeat("-- pad\n", 100)+"INSERT INTO billing_invoices VALUES (1);\n")
		commit(t, workerDir, "huge file")

		editJSON(t, filepath.Join(root, defaultKnowledgeDir), configFile, func(c map[string]any) {
			c["scan"].(map[string]any)["limits"] = map[string]any{
				"max_files":       1000,
				"max_file_bytes":  200,
				"max_total_bytes": 16777216,
			}
		})
		commit(t, root, "small max_file_bytes")

		r, _ := run(t, root, 0, "scan", "--contract", "billing_invoices", "--repo", "worker", "--json")
		wRepo := findScanRepo(t, r, "worker")
		if wRepo["complete"] != false {
			t.Fatalf("worker should be marked incomplete when file exceeds max_file_bytes: %+v", wRepo)
		}
		omitted := r.Result["omitted"].([]any)
		if !slices.ContainsFunc(omitted, func(v any) bool {
			m := v.(map[string]any)
			return m["repository_id"] == "worker" && m["path"] == "jobs/huge.sql" && m["reason"] == "max_file_bytes"
		}) {
			t.Fatalf("expected max_file_bytes omission for jobs/huge.sql: %+v", omitted)
		}
		// Because worker scope is incomplete, missing declared writer MUST NOT emit WARNING!
		bi := findScanTable(t, r, "billing_invoices")
		if len(bi["discrepancies"].([]any)) != 0 {
			t.Fatalf("incomplete scope must not emit missing-role warning: %+v", bi["discrepancies"])
		}
	})

	t.Run("max_files", func(t *testing.T) {
		root, _, workerDir, _, _, _ := setupScanFixture(t)
		for i := 0; i < 5; i++ {
			testgit.Write(t, workerDir, filepath.ToSlash(filepath.Join("jobs", "extra_"+string(rune('a'+i))+".go")), "package jobs\n")
		}
		commit(t, workerDir, "extra files")

		editJSON(t, filepath.Join(root, defaultKnowledgeDir), configFile, func(c map[string]any) {
			c["scan"].(map[string]any)["limits"] = map[string]any{
				"max_files":       2,
				"max_file_bytes":  1048576,
				"max_total_bytes": 16777216,
			}
		})
		commit(t, root, "small max_files")

		r, _ := run(t, root, 0, "scan", "--contract", "billing_invoices", "--repo", "worker", "--json")
		wRepo := findScanRepo(t, r, "worker")
		if wRepo["complete"] != false || wRepo["files_scanned"].(float64) != 2 {
			t.Fatalf("unexpected worker state under max_files=2: %+v", wRepo)
		}
		omitted := r.Result["omitted"].([]any)
		if !slices.ContainsFunc(omitted, func(v any) bool {
			m := v.(map[string]any)
			return m["repository_id"] == "worker" && m["reason"] == "max_files"
		}) {
			t.Fatalf("expected max_files omission: %+v", omitted)
		}
		bi := findScanTable(t, r, "billing_invoices")
		if len(bi["discrepancies"].([]any)) != 0 {
			t.Fatalf("incomplete scope under max_files must not emit missing-role warning: %+v", bi["discrepancies"])
		}
	})

	t.Run("max_total_bytes", func(t *testing.T) {
		root, _, workerDir, _, _, _ := setupScanFixture(t)
		testgit.Write(t, workerDir, "jobs/a_file.txt", strings.Repeat("a", 150))
		testgit.Write(t, workerDir, "jobs/b_file.txt", strings.Repeat("b", 150))
		commit(t, workerDir, "two medium files")

		editJSON(t, filepath.Join(root, defaultKnowledgeDir), configFile, func(c map[string]any) {
			c["scan"].(map[string]any)["limits"] = map[string]any{
				"max_files":       1000,
				"max_file_bytes":  1000,
				"max_total_bytes": 200,
			}
		})
		commit(t, root, "small max_total_bytes")

		r, _ := run(t, root, 0, "scan", "--contract", "billing_invoices", "--repo", "worker", "--json")
		wRepo := findScanRepo(t, r, "worker")
		if wRepo["complete"] != false {
			t.Fatalf("expected incomplete worker under max_total_bytes=200: %+v", wRepo)
		}
		omitted := r.Result["omitted"].([]any)
		if !slices.ContainsFunc(omitted, func(v any) bool {
			m := v.(map[string]any)
			return m["repository_id"] == "worker" && m["reason"] == "max_total_bytes"
		}) {
			t.Fatalf("expected max_total_bytes omission: %+v", omitted)
		}
		bi := findScanTable(t, r, "billing_invoices")
		if len(bi["discrepancies"].([]any)) != 0 {
			t.Fatalf("incomplete scope under max_total_bytes must not emit missing-role warning: %+v", bi["discrepancies"])
		}
	})
}

func TestScanClassificationAndBoundaryUnit(t *testing.T) {
	cases := []struct {
		name  string
		line  string
		prev  string
		table string
		want  string
	}{
		{"create table", "CREATE TABLE IF NOT EXISTS `points_ledger` (id INT);", "", "points_ledger", "ddl"},
		{"alter table", "ALTER TABLE public.points_ledger ADD COLUMN note TEXT;", "", "points_ledger", "ddl"},
		{"drop table", "DROP TABLE IF EXISTS points_ledger;", "", "points_ledger", "ddl"},
		{"truncate table", "TRUNCATE TABLE points_ledger;", "", "points_ledger", "ddl"},
		{"create index", "CREATE INDEX idx_pl ON points_ledger (user_id);", "", "points_ledger", "ddl"},
		{"insert into", `db.Exec("INSERT INTO points_ledger (user_id) VALUES ($1)")`, "", "points_ledger", "suspected_write"},
		{"update", `db.Exec("UPDATE points_ledger SET delta = 1")`, "", "points_ledger", "suspected_write"},
		{"delete from", `db.Exec("DELETE FROM points_ledger WHERE id = 1")`, "", "points_ledger", "suspected_write"},
		{"merge into", `MERGE INTO points_ledger USING src ON ...`, "", "points_ledger", "suspected_write"},
		{"select from", `db.Query("SELECT * FROM points_ledger WHERE id = 1")`, "", "points_ledger", "suspected_read"},
		{"join", `SELECT u.id FROM users u LEFT JOIN points_ledger p ON p.user_id = u.id`, "", "points_ledger", "suspected_read"},
		{"insert select read", `INSERT INTO archive_ledger SELECT * FROM points_ledger`, "", "points_ledger", "suspected_read"},
		{"multiline from", `    points_ledger`, "SELECT id\nFROM", "points_ledger", "suspected_read"},
		{"multiline insert", `    points_ledger (id)`, "INSERT INTO", "points_ledger", "suspected_write"},
		{"orm python", `__tablename__ = "points_ledger"`, "", "points_ledger", "orm"},
		{"orm jpa", `@Table(name = "points_ledger")`, "", "points_ledger", "orm"},
		{"orm prisma", `@@map("points_ledger")`, "", "points_ledger", "orm"},
		{"orm go", `func (PointsLedger) TableName() string { return "points_ledger" }`, "", "points_ledger", "orm"},
		{"unknown const", `const tbl = "points_ledger"`, "", "points_ledger", "unknown"},
		{"unknown comment", `// points_ledger is owned by backend`, "", "points_ledger", "unknown"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			content := tc.line + "\n"
			if tc.prev != "" {
				content = tc.prev + "\n" + content
			}
			matcher := newTableMatcher([]string{tc.table})
			hits := matcher.scanBytes([]byte(content))
			if len(hits) != 1 {
				t.Fatalf("got %d hits for %q, want 1: %+v", len(hits), content, hits)
			}
			if hits[0].classification != tc.want {
				t.Fatalf("classification = %q, want %q (line=%q)", hits[0].classification, tc.want, tc.line)
			}
		})
	}

	// Boundary negatives: must produce 0 hits.
	matcher := newTableMatcher([]string{"points_ledger"})
	for _, nonMatch := range []string{
		"SELECT * FROM points_ledger_archive",
		"SELECT * FROM my_points_ledger",
		"SELECT * FROM points_ledger2",
		"func get_points_ledger_balance() {}",
	} {
		if hits := matcher.scanBytes([]byte(nonMatch)); len(hits) != 0 {
			t.Fatalf("expected 0 hits for %q, got %+v", nonMatch, hits)
		}
	}
}

func TestScanValidationErrors(t *testing.T) {
	root, _, _, _, _, _ := setupScanFixture(t)

	// Undeclared repo in --repo -> exit 1
	r, _ := run(t, root, 1, "scan", "--repo", "ghost", "--json")
	expectDiagnostic(t, r, "KET_REPOSITORY_UNKNOWN")

	// Undeclared repo in --rev -> exit 1
	r, _ = run(t, root, 1, "scan", "--rev", "ghost="+strings.Repeat("a", 40), "--json")
	expectDiagnostic(t, r, "KET_REPOSITORY_UNKNOWN")

	// Unknown --contract -> exit 1
	r, _ = run(t, root, 1, "scan", "--contract", "does_not_exist", "--json")
	expectDiagnostic(t, r, "KET_CONTRACT_UNKNOWN")

	// Malformed --rev -> exit 2
	r, _ = run(t, root, 2, "scan", "--rev", "badformat", "--json")
	expectDiagnostic(t, r, "KET_INPUT_REQUIRED")

	// Duplicate --rev -> exit 2
	r, _ = run(t, root, 2, "scan", "--rev", "backend=abc", "--rev", "backend=def", "--json")
	expectDiagnostic(t, r, "KET_INPUT_REQUIRED")

	// Verify limits JSON structure is present even when no contracts exist.
	emptyRoot := testgit.Init(t, "sha1")
	run(t, emptyRoot, 0, "setup", "--yes", "--project-id", "empty")
	commit(t, emptyRoot, "init")
	r, _ = run(t, emptyRoot, 0, "scan", "--json")
	limitsRaw, _ := json.Marshal(r.Result["limits"])
	if !strings.Contains(string(limitsRaw), `"max_files":100000`) {
		t.Fatalf("unexpected default limits: %s", limitsRaw)
	}
}

func TestScanUnsafePathOnlyReportsUnsafePathReason(t *testing.T) {
	root, backendDir, _, _, _, _ := setupScanFixture(t)

	// Commit a file with a backslash in its path (unsafe per pathguard.Valid) while staying well under scan.limits.
	blobOID := strings.TrimSpace(testgit.Run(t, backendDir, "hash-object", "-w", "db/migrations/001_init.sql"))
	if blobOID == "" {
		t.Fatal("failed to hash blob")
	}
	testgit.Run(t, backendDir, "update-index", "--add", "--cacheinfo", "100644,"+blobOID+`,unsafe\path.sql`)
	testgit.Run(t, backendDir, "commit", "-m", "add unsafe path")

	r, _ := run(t, root, 0, "scan", "--repo", "backend", "--json")
	be := findScanRepo(t, r, "backend")
	if be["scanned"] != true || be["complete"] != false {
		t.Fatalf("expected backend scanned=true complete=false, got %+v", be)
	}
	if be["reason"] != "unsafe_path" {
		t.Fatalf("expected backend reason=unsafe_path (not budget_exceeded), got %+v", be)
	}
	for _, d := range r.Diagnostics {
		if d.Code == "KET_SCAN_BUDGET_EXCEEDED" {
			t.Fatalf("unexpected KET_SCAN_BUDGET_EXCEEDED when only unsafe paths were skipped: %+v", d)
		}
	}
}

func TestScanCaseInsensitiveContractCanonicalization(t *testing.T) {
	root, backendDir, _, _, _, _ := setupScanFixture(t)

	// Add migration using uppercase & mixed-case variants of declared contract table "points_ledger".
	testgit.Write(t, backendDir, "db/migrations/003_case.sql", `
CREATE TABLE POINTS_LEDGER (id BIGINT);
ALTER TABLE Points_Ledger ADD COLUMN note TEXT;
`)
	commit(t, backendDir, "uppercase ddl")

	r, _ := run(t, root, 0, "scan", "--discover", "--repo", "backend", "--repo", "worker", "--json")
	tables := r.Result["tables"].([]any)
	foundCanonical := 0
	for _, raw := range tables {
		tbl := raw.(map[string]any)
		name := tbl["name"].(string)
		if strings.EqualFold(name, "points_ledger") {
			if name != "points_ledger" {
				t.Fatalf("expected canonical declared table name points_ledger, got %q in %+v", name, tbl)
			}
			if tbl["declared"] != true || tbl["contract_id"] != "points_ledger" {
				t.Fatalf("expected declared contract points_ledger, got %+v", tbl)
			}
			foundCanonical++
		}
	}
	if foundCanonical != 1 {
		t.Fatalf("expected exactly 1 points_ledger entry, found %d in %+v", foundCanonical, tables)
	}
	for _, d := range r.Diagnostics {
		if d.Code == "KET_SCAN_UNDECLARED_TABLE" && strings.Contains(strings.ToLower(d.Message), "points_ledger") {
			t.Fatalf("unexpected KET_SCAN_UNDECLARED_TABLE for points_ledger variant: %+v", d)
		}
	}
}
