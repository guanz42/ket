package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"ket/internal/testgit"
	"ket/schemas/v1"
)

type staleFixture struct {
	root           string
	backendDir     string
	workerDir      string
	reportingDir   string
	backendV1      string
	backendV2      string
	backendV3      string
	workerV1       string
	workerV2       string
	knowledgeV1    string
	knowledgeV2    string
}

func writeCapabilityRule(t *testing.T, root, capability, stem string, meta map[string]any, body string) {
	t.Helper()
	data, err := json.MarshalIndent(meta, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join("knowledge/references", capability)
	testgit.Write(t, root, filepath.Join(dir, stem+".md"), body)
	testgit.Write(t, root, filepath.Join(dir, stem+".meta.json"), string(data)+"\n")
}

func setupStaleFixture(t *testing.T) staleFixture {
	t.Helper()
	temporaryConfig(t, t.TempDir())
	root := testgit.Init(t, "sha1")
	run(t, root, 0, "setup", "--yes", "--project-id", "stale-demo")

	backendDir := testgit.Init(t, "sha1")
	workerDir := testgit.Init(t, "sha1")
	reportingDir := testgit.Init(t, "sha1")

	// Backend commits:
	// v1: initial baseline
	testgit.Write(t, backendDir, "points/calc.go", "package points\n// v1\n")
	testgit.Write(t, backendDir, "billing/invoice.go", "package billing\n// v1\n")
	testgit.Write(t, backendDir, "db/migrations/001_points.sql", "CREATE TABLE points_ledger (id BIGINT);\n")
	testgit.Write(t, backendDir, "docs/readme.txt", "v1\n")
	backendV1 := commit(t, backendDir, "backend v1")

	// v2: only touches unmapped docs/readme.txt (no mapped change for points/billing/points_ledger)
	testgit.Write(t, backendDir, "docs/readme.txt", "v2\n")
	backendV2 := commit(t, backendDir, "backend v2 unmapped only")

	// v3: touches points/* (12 files to also test sample cap & sorting) + db/migrations/002_points.sql
	for i := 1; i <= 12; i++ {
		testgit.Write(t, backendDir, fmt.Sprintf("points/file_%02d.go", i), fmt.Sprintf("package points\n// %d\n", i))
	}
	testgit.Write(t, backendDir, "db/migrations/002_points.sql", "ALTER TABLE points_ledger ADD COLUMN note TEXT;\n")
	backendV3 := commit(t, backendDir, "backend v3 mapped changes")

	// Worker commits:
	testgit.Write(t, workerDir, "jobs/points.go", "package jobs\n// v1\n")
	testgit.Write(t, workerDir, "jobs/other.go", "package jobs\n// v1\n")
	workerV1 := commit(t, workerDir, "worker v1")

	testgit.Write(t, workerDir, "jobs/other.go", "package jobs\n// v2\n")
	workerV2 := commit(t, workerDir, "worker v2 unmapped for points")

	// Reporting repo (left unbound in fixture unless overridden with --repo-path):
	testgit.Write(t, reportingDir, "reports/points.sql", "SELECT * FROM points_ledger;\n")
	commit(t, reportingDir, "reporting v1")

	missingSHA := strings.Repeat("c", 40)

	editJSON(t, root, configFile, func(c map[string]any) {
		c["capabilities"] = []map[string]any{
			{"id": "billing", "owners": []string{"@billing-owner"}},
			{"id": "orders", "owners": []string{"@orders-owner"}},
			{"id": "points", "owners": []string{"@points-owner"}},
		}
		c["repositories"] = []map[string]any{
			{"id": "backend", "role": "service", "location": "external", "delivery": true},
			{"id": "worker", "role": "worker", "location": "external", "delivery": true},
			{"id": "reporting", "role": "analytics", "location": "external", "delivery": false},
		}
		c["impact_rules"] = []map[string]any{
			{
				"id":           "points-backend",
				"repository":   "backend",
				"glob":         "points/**",
				"capabilities": []string{"points"},
				"contracts":    []string{},
				"reason":       "points calculation code",
			},
			{
				"id":           "points-worker",
				"repository":   "worker",
				"glob":         "jobs/points.go",
				"capabilities": []string{"points"},
				"contracts":    []string{},
				"reason":       "points worker job",
			},
			{
				"id":           "billing-backend",
				"repository":   "backend",
				"glob":         "billing/**",
				"capabilities": []string{"billing"},
				"contracts":    []string{},
				"reason":       "billing code",
			},
			{
				"id":           "points-ledger-migrations",
				"repository":   "backend",
				"glob":         "db/migrations/**",
				"capabilities": []string{},
				"contracts":    []string{"points_ledger"},
				"reason":       "points ledger migrations",
			},
		}
	})

	// 1. Capability rule: points/rules.md -> backend (STALE_CANDIDATE vs v3, NO_MAPPED_CHANGE vs v2), worker (NO_MAPPED_CHANGE vs v2), reporting (UNKNOWN unbound)
	writeCapabilityRule(t, root, "points", "rules", map[string]any{
		"schema_version": 1,
		"document":       "rules.md",
		"capability":     "points",
		"owners":         []string{"@points-owner"},
		"status":         "recorded",
		"provenance":     "written",
		"sources":        []map[string]any{{"type": "doc", "ref": "PRD-100"}},
		"verified_against": []map[string]any{
			{"repository_id": "backend", "revision": backendV1, "verified_on": "2026-11-01"},
			{"repository_id": "worker", "revision": workerV1, "verified_on": "2026-11-01"},
			{"repository_id": "reporting", "revision": backendV1, "verified_on": "2026-11-01"},
		},
	}, "# Points Rules\n")

	// 2. Second capability rule file for same capability (tests deterministic tie-breaker by path):
	writeCapabilityRule(t, root, "points", "rules-edge", map[string]any{
		"schema_version": 1,
		"document":       "rules-edge.md",
		"capability":     "points",
		"owners":         []string{"@points-owner"},
		"status":         "recorded",
		"provenance":     "written",
		"sources":        []map[string]any{{"type": "doc", "ref": "PRD-101"}},
		"verified_against": []map[string]any{
			{"repository_id": "backend", "revision": backendV3, "verified_on": "2026-11-10"},
		},
	}, "# Points Edge Rules\n")

	// 3. Capability rule: billing -> backend (NO_MAPPED_CHANGE because billing/** wasn't modified in v2 or v3)
	writeCapabilityRule(t, root, "billing", "rules", map[string]any{
		"schema_version": 1,
		"document":       "rules.md",
		"capability":     "billing",
		"owners":         []string{"@billing-owner"},
		"status":         "recorded",
		"provenance":     "written",
		"sources":        []map[string]any{{"type": "doc", "ref": "PRD-200"}},
		"verified_against": []map[string]any{
			{"repository_id": "backend", "revision": backendV1, "verified_on": "2026-11-01"},
		},
	}, "# Billing Rules\n")

	// 4. Capability rule: orders -> has NO impact_rules for backend (UNKNOWN missing_impact_rules)
	writeCapabilityRule(t, root, "orders", "rules", map[string]any{
		"schema_version": 1,
		"document":       "rules.md",
		"capability":     "orders",
		"owners":         []string{"@orders-owner"},
		"status":         "recorded",
		"provenance":     "written",
		"sources":        []map[string]any{{"type": "doc", "ref": "PRD-300"}},
		"verified_against": []map[string]any{
			{"repository_id": "backend", "revision": backendV1, "verified_on": "2026-11-01"},
		},
	}, "# Orders Rules\n")

	// 5. Capability rule without verified_against (must be excluded in default scope):
	writeCapabilityRule(t, root, "billing", "rules-unverified", map[string]any{
		"schema_version": 1,
		"document":       "rules-unverified.md",
		"capability":     "billing",
		"owners":         []string{"@billing-owner"},
		"status":         "draft",
		"provenance":     "ai_draft",
	}, "# Unverified Billing Draft\n")

	const contractsDir = "knowledge/contracts/data"
	// 6. Data contract: points_ledger -> backend (STALE_CANDIDATE via db/migrations/002_points.sql)
	writeContract(t, root, contractsDir, "points_ledger", map[string]any{
		"schema_version":   1,
		"contract_id":      "points_ledger",
		"document":         "points_ledger.md",
		"kind":             "data_table",
		"status":           "recorded",
		"provenance":       "written",
		"tables":           []map[string]any{{"name": "points_ledger"}},
		"owner_repository": "backend",
		"owners":           []string{"@alice"},
		"declared_writers": []map[string]any{{"repository_id": "backend"}},
		"declared_readers": []map[string]any{{"repository_id": "worker"}},
		"capabilities":     []string{"points"},
		"change_rules":     "Additive only.",
		"verified_against": []map[string]any{
			{"repository_id": "backend", "revision": backendV1, "verified_on": "2026-11-01"},
		},
	}, "# Points Ledger\n")

	// 7. Data contract: bad_verified -> unreadable verified_revision (UNKNOWN verified_revision_unavailable)
	writeContract(t, root, contractsDir, "bad_verified", map[string]any{
		"schema_version":   1,
		"contract_id":      "bad_verified",
		"document":         "bad_verified.md",
		"kind":             "data_table",
		"status":           "recorded",
		"provenance":       "written",
		"tables":           []map[string]any{{"name": "bad_verified_tbl"}},
		"owner_repository": "backend",
		"owners":           []string{"@bob"},
		"declared_writers": []map[string]any{{"repository_id": "backend"}},
		"declared_readers": []map[string]any{},
		"capabilities":     []string{"points"},
		"change_rules":     "Notify bob.",
		"verified_against": []map[string]any{
			{"repository_id": "backend", "revision": missingSHA, "verified_on": "2026-11-01"},
		},
	}, "# Bad Verified\n")

	// Add impact rule for bad_verified so its UNKNOWN reason is specifically verified_revision_unavailable (not missing_impact_rules)
	editJSON(t, root, configFile, func(c map[string]any) {
		rules := c["impact_rules"].([]any)
		c["impact_rules"] = append(rules, map[string]any{
			"id":           "bad-verified-rule",
			"repository":   "backend",
			"glob":         "points/**",
			"capabilities": []string{},
			"contracts":    []string{"bad_verified"},
			"reason":       "bad verified test rule",
		})
	})

	knowledgeV1 := commit(t, root, "knowledge v1")

	// Knowledge v2: update points_ledger verified_against to backendV3 (no longer stale at HEAD).
	writeContract(t, root, contractsDir, "points_ledger", map[string]any{
		"schema_version":   1,
		"contract_id":      "points_ledger",
		"document":         "points_ledger.md",
		"kind":             "data_table",
		"status":           "recorded",
		"provenance":       "written",
		"tables":           []map[string]any{{"name": "points_ledger"}},
		"owner_repository": "backend",
		"owners":           []string{"@alice"},
		"declared_writers": []map[string]any{{"repository_id": "backend"}},
		"declared_readers": []map[string]any{{"repository_id": "worker"}},
		"capabilities":     []string{"points"},
		"change_rules":     "Additive only.",
		"verified_against": []map[string]any{
			{"repository_id": "backend", "revision": backendV3, "verified_on": "2026-11-15"},
		},
	}, "# Points Ledger\n")
	knowledgeV2 := commit(t, root, "knowledge v2 re-verified points_ledger")

	run(t, root, 0, "repo", "bind", "backend", backendDir, "--json")
	run(t, root, 0, "repo", "bind", "worker", workerDir, "--json")

	return staleFixture{
		root:         root,
		backendDir:   backendDir,
		workerDir:    workerDir,
		reportingDir: reportingDir,
		backendV1:    backendV1,
		backendV2:    backendV2,
		backendV3:    backendV3,
		workerV1:     workerV1,
		workerV2:     workerV2,
		knowledgeV1:  knowledgeV1,
		knowledgeV2:  knowledgeV2,
	}
}

func findStaleObject(t *testing.T, r v1.Response, objType, id, path string) map[string]any {
	t.Helper()
	objs, ok := r.Result["objects"].([]any)
	if !ok {
		t.Fatalf("missing objects in stale result: %+v", r.Result)
	}
	for _, raw := range objs {
		o := raw.(map[string]any)
		if o["type"] == objType && o["id"] == id && (path == "" || o["path"] == path) {
			return o
		}
	}
	t.Fatalf("stale object (%s, %s, %s) not found in %+v", objType, id, path, objs)
	return nil
}

func findStaleComparison(t *testing.T, obj map[string]any, repoID string) map[string]any {
	t.Helper()
	comps, ok := obj["comparisons"].([]any)
	if !ok {
		t.Fatalf("missing comparisons in object: %+v", obj)
	}
	for _, raw := range comps {
		c := raw.(map[string]any)
		if c["repository_id"] == repoID {
			return c
		}
	}
	t.Fatalf("comparison for repo %q not found in %+v", repoID, comps)
	return nil
}

func TestStaleDefaultScopeAndThreeVerdicts(t *testing.T) {
	fx := setupStaleFixture(t)

	// Run at knowledgeV1 so points_ledger is also STALE_CANDIDATE.
	r, _ := run(t, fx.root, 0, "stale", "--knowledge-rev", fx.knowledgeV1, "--json")
	if r.Command != "stale" {
		t.Fatalf("command = %q, want stale", r.Command)
	}
	if r.Status != "completed_with_issues" {
		t.Fatalf("status = %q, want completed_with_issues", r.Status)
	}
	resultField(t, r, "knowledge_revision", fx.knowledgeV1)
	resultField(t, r, "staleness_enabled", true)

	// Verify deterministic ordering of objects[] by ID, then Type, then Path, and exclusion of unverified objects.
	objs := r.Result["objects"].([]any)
	gotOrder := make([]string, 0, len(objs))
	for _, raw := range objs {
		o := raw.(map[string]any)
		gotOrder = append(gotOrder, fmt.Sprintf("%s|%s|%s", o["id"], o["type"], o["path"]))
	}
	wantOrder := []string{
		"bad_verified|data_contract|knowledge/contracts/data/bad_verified.md",
		"billing|capability_rule|knowledge/references/billing/rules.md",
		"orders|capability_rule|knowledge/references/orders/rules.md",
		"points|capability_rule|knowledge/references/points/rules-edge.md",
		"points|capability_rule|knowledge/references/points/rules.md",
		"points_ledger|data_contract|knowledge/contracts/data/points_ledger.md",
	}
	if !slices.Equal(gotOrder, wantOrder) {
		t.Fatalf("objects order mismatch:\ngot:  %v\nwant: %v", gotOrder, wantOrder)
	}

	// 1. points/rules.md:
	// - backend: STALE_CANDIDATE (12 matched files, sample_paths capped & sorted)
	// - worker: NO_MAPPED_CHANGE (matched_files=0, sample_paths=[])
	// - reporting: UNKNOWN (unbound, matched_files=nil, sample_paths=[])
	ptsRules := findStaleObject(t, r, "capability_rule", "points", "knowledge/references/points/rules.md")
	ptsBackend := findStaleComparison(t, ptsRules, "backend")
	if ptsBackend["verdict"] != "STALE_CANDIDATE" {
		t.Fatalf("expected STALE_CANDIDATE for points/backend: %+v", ptsBackend)
	}
	if ptsBackend["verified_revision"] != fx.backendV1 || ptsBackend["target_revision"] != fx.backendV3 {
		t.Fatalf("wrong revision pair: %+v", ptsBackend)
	}
	if ptsBackend["matched_files"].(float64) != 12 {
		t.Fatalf("expected matched_files=12, got %+v", ptsBackend)
	}
	samples := ptsBackend["sample_paths"].([]any)
	if len(samples) != 10 || samples[0] != "points/file_01.go" || samples[9] != "points/file_10.go" {
		t.Fatalf("unexpected sample_paths: %+v", samples)
	}

	ptsWorker := findStaleComparison(t, ptsRules, "worker")
	if ptsWorker["verdict"] != "NO_MAPPED_CHANGE" || ptsWorker["matched_files"].(float64) != 0 || len(ptsWorker["sample_paths"].([]any)) != 0 {
		t.Fatalf("expected NO_MAPPED_CHANGE for points/worker: %+v", ptsWorker)
	}

	ptsReporting := findStaleComparison(t, ptsRules, "reporting")
	if ptsReporting["verdict"] != "UNKNOWN" || ptsReporting["matched_files"] != nil || ptsReporting["reason"] != "unbound" || ptsReporting["target_revision"] != nil {
		t.Fatalf("expected UNKNOWN(unbound) for points/reporting: %+v", ptsReporting)
	}

	// 2. billing/rules.md -> NO_MAPPED_CHANGE
	billing := findStaleObject(t, r, "capability_rule", "billing", "knowledge/references/billing/rules.md")
	billBackend := findStaleComparison(t, billing, "backend")
	if billBackend["verdict"] != "NO_MAPPED_CHANGE" || billBackend["matched_files"].(float64) != 0 {
		t.Fatalf("expected NO_MAPPED_CHANGE for billing/backend: %+v", billBackend)
	}

	// 3. orders/rules.md -> UNKNOWN (missing_impact_rules)
	orders := findStaleObject(t, r, "capability_rule", "orders", "knowledge/references/orders/rules.md")
	ordBackend := findStaleComparison(t, orders, "backend")
	if ordBackend["verdict"] != "UNKNOWN" || ordBackend["matched_files"] != nil || ordBackend["reason"] != "missing_impact_rules" {
		t.Fatalf("expected UNKNOWN(missing_impact_rules) for orders/backend: %+v", ordBackend)
	}

	// 4. points_ledger contract -> STALE_CANDIDATE (1 matched file: db/migrations/002_points.sql)
	ledger := findStaleObject(t, r, "data_contract", "points_ledger", "knowledge/contracts/data/points_ledger.md")
	ledgerBackend := findStaleComparison(t, ledger, "backend")
	if ledgerBackend["verdict"] != "STALE_CANDIDATE" || ledgerBackend["matched_files"].(float64) != 1 {
		t.Fatalf("expected STALE_CANDIDATE(1) for points_ledger/backend: %+v", ledgerBackend)
	}
	if !slices.Equal(ledgerBackend["sample_paths"].([]any), []any{"db/migrations/002_points.sql"}) {
		t.Fatalf("unexpected sample_paths for points_ledger: %+v", ledgerBackend["sample_paths"])
	}

	// 5. bad_verified contract -> UNKNOWN (verified_revision_unavailable)
	badVer := findStaleObject(t, r, "data_contract", "bad_verified", "knowledge/contracts/data/bad_verified.md")
	badBackend := findStaleComparison(t, badVer, "backend")
	if badBackend["verdict"] != "UNKNOWN" || badBackend["matched_files"] != nil || badBackend["reason"] != "verified_revision_unavailable" {
		t.Fatalf("expected UNKNOWN(verified_revision_unavailable) for bad_verified/backend: %+v", badBackend)
	}

	// Diagnostics must include REVIEW_REQUIRED KET_STALE_CANDIDATE.
	expectDiagnostic(t, r, "KET_STALE_CANDIDATE")
	for _, d := range r.Diagnostics {
		if d.Code == "KET_STALE_CANDIDATE" && d.Severity != "REVIEW_REQUIRED" {
			t.Fatalf("KET_STALE_CANDIDATE must be REVIEW_REQUIRED, got %+v", d)
		}
	}

	// Text output should be readable and mention verdicts.
	_, textOut := run(t, fx.root, 0, "stale", "--knowledge-rev", fx.knowledgeV1)
	if !strings.Contains(textOut, "STALE_CANDIDATE") || !strings.Contains(textOut, "NO_MAPPED_CHANGE") || !strings.Contains(textOut, "UNKNOWN") {
		t.Fatalf("stale text output missing verdicts:\n%s", textOut)
	}
}

func TestStaleConfigEnabledFalseAndExplicitFilters(t *testing.T) {
	fx := setupStaleFixture(t)

	// Disable staleness in ket.json and commit.
	editJSON(t, fx.root, configFile, func(c map[string]any) {
		c["staleness"] = map[string]any{"enabled": false}
	})
	disabledRev := commit(t, fx.root, "disable staleness")

	// Default scope checks nothing and exits 0 cleanly.
	rOff, _ := run(t, fx.root, 0, "stale", "--json")
	if rOff.Status != "completed" {
		t.Fatalf("expected clean completed status when disabled, got %q diagnostics=%+v", rOff.Status, rOff.Diagnostics)
	}
	resultField(t, rOff, "knowledge_revision", disabledRev)
	resultField(t, rOff, "staleness_enabled", false)
	if objs := rOff.Result["objects"].([]any); len(objs) != 0 {
		t.Fatalf("expected 0 objects when staleness disabled, got %+v", objs)
	}

	// Explicit --capability still runs even when staleness.enabled=false.
	rCap, _ := run(t, fx.root, 0, "stale", "--capability", "billing", "--json")
	if rCap.Status != "completed" {
		t.Fatalf("expected clean completed status for billing, got %q diagnostics=%+v", rCap.Status, rCap.Diagnostics)
	}
	if objs := rCap.Result["objects"].([]any); len(objs) != 1 {
		t.Fatalf("expected 1 billing object, got %+v", objs)
	}
	findStaleObject(t, rCap, "capability_rule", "billing", "knowledge/references/billing/rules.md")

	// Explicit repeatable --capability and --contract together.
	rBoth, _ := run(t, fx.root, 0, "stale", "--knowledge-rev", fx.knowledgeV1,
		"--capability", "billing", "--contract", "points_ledger", "--json")
	if objs := rBoth.Result["objects"].([]any); len(objs) != 2 {
		t.Fatalf("expected 2 filtered objects, got %+v", objs)
	}
	findStaleObject(t, rBoth, "capability_rule", "billing", "")
	findStaleObject(t, rBoth, "data_contract", "points_ledger", "")
}

func TestStaleKnowledgeRevRevPinningRepoPathAndInvalidRevPartialResults(t *testing.T) {
	fx := setupStaleFixture(t)

	// At HEAD (knowledgeV2), points_ledger was re-verified at backendV3 -> NO_MAPPED_CHANGE.
	rHead, _ := run(t, fx.root, 0, "stale", "--contract", "points_ledger", "--json")
	if rHead.Status != "completed" {
		t.Fatalf("expected clean completed status at HEAD for points_ledger, got %q diagnostics=%+v", rHead.Status, rHead.Diagnostics)
	}
	resultField(t, rHead, "knowledge_revision", fx.knowledgeV2)
	ledgerHead := findStaleObject(t, rHead, "data_contract", "points_ledger", "")
	if c := findStaleComparison(t, ledgerHead, "backend"); c["verdict"] != "NO_MAPPED_CHANGE" || c["matched_files"].(float64) != 0 {
		t.Fatalf("expected NO_MAPPED_CHANGE at HEAD: %+v", c)
	}

	// Pinning --rev backend=backendV2 at knowledgeV1 -> points_ledger becomes NO_MAPPED_CHANGE (backendV2 only touched docs/readme.txt).
	rPin, _ := run(t, fx.root, 0, "stale", "--knowledge-rev", fx.knowledgeV1,
		"--contract", "points_ledger", "--rev", "backend="+fx.backendV2, "--json")
	if rPin.Status != "completed" {
		t.Fatalf("expected clean completed status when pinned to backendV2, got %q diagnostics=%+v", rPin.Status, rPin.Diagnostics)
	}
	ledgerPin := findStaleObject(t, rPin, "data_contract", "points_ledger", "")
	if c := findStaleComparison(t, ledgerPin, "backend"); c["verdict"] != "NO_MAPPED_CHANGE" || c["target_revision"] != fx.backendV2 {
		t.Fatalf("expected NO_MAPPED_CHANGE at backendV2: %+v", c)
	}

	// Supplying --repo-path for unbound reporting resolves reporting (and hits missing_impact_rules rather than unbound).
	rOverride, _ := run(t, fx.root, 0, "stale", "--knowledge-rev", fx.knowledgeV1,
		"--capability", "points", "--repo-path", "reporting="+fx.reportingDir, "--json")
	pts := findStaleObject(t, rOverride, "capability_rule", "points", "knowledge/references/points/rules.md")
	if rep := findStaleComparison(t, pts, "reporting"); rep["verdict"] != "UNKNOWN" || rep["reason"] != "missing_impact_rules" {
		t.Fatalf("expected missing_impact_rules once reporting bound via --repo-path: %+v", rep)
	}

	// Explicit invalid/unreadable --rev worker=<badSHA> -> exits 2, reports worker, preserves partial backend result!
	badSHA := strings.Repeat("d", 40)
	rBad, _ := run(t, fx.root, 2, "stale", "--knowledge-rev", fx.knowledgeV1,
		"--capability", "points", "--rev", "worker="+badSHA, "--json")
	if rBad.Status != "incomplete" {
		t.Fatalf("expected incomplete status on invalid --rev, got %q", rBad.Status)
	}
	expectDiagnostic(t, rBad, "KET_GIT_REV_UNAVAILABLE")
	foundWorkerMsg := false
	for _, d := range rBad.Diagnostics {
		if d.Code == "KET_GIT_REV_UNAVAILABLE" && strings.Contains(d.Message, "worker") {
			foundWorkerMsg = true
		}
	}
	if !foundWorkerMsg {
		t.Fatalf("expected KET_GIT_REV_UNAVAILABLE mentioning worker, got %+v", rBad.Diagnostics)
	}

	ptsBad := findStaleObject(t, rBad, "capability_rule", "points", "knowledge/references/points/rules.md")
	// Partial result for backend MUST be preserved!
	if b := findStaleComparison(t, ptsBad, "backend"); b["verdict"] != "STALE_CANDIDATE" || b["matched_files"].(float64) != 12 {
		t.Fatalf("expected preserved backend STALE_CANDIDATE partial result: %+v", b)
	}
	if w := findStaleComparison(t, ptsBad, "worker"); w["verdict"] != "UNKNOWN" || w["reason"] != "revision_unavailable" || w["target_revision"] != nil {
		t.Fatalf("expected worker UNKNOWN(revision_unavailable): %+v", w)
	}

	// Undeclared repository in --rev or --repo-path exits 1 with KET_REPOSITORY_UNKNOWN.
	rUnkRev, _ := run(t, fx.root, 1, "stale", "--rev", "ghost="+badSHA, "--json")
	expectDiagnostic(t, rUnkRev, "KET_REPOSITORY_UNKNOWN")
	rUnkPath, _ := run(t, fx.root, 1, "stale", "--repo-path", "ghost="+fx.backendDir, "--json")
	expectDiagnostic(t, rUnkPath, "KET_REPOSITORY_UNKNOWN")
}

func TestStaleReadOnlyAndDeterministic(t *testing.T) {
	fx := setupStaleFixture(t)

	// Dirty worktrees across all repos; stale must ignore worktree edits and never mutate any worktree.
	testgit.Write(t, fx.root, "untracked_knowledge.txt", "keep\n")
	testgit.Write(t, fx.backendDir, "billing/uncommitted.go", "package billing\n")
	testgit.Write(t, fx.workerDir, "jobs/points.go", "package jobs\n// dirty\n")

	statusBefore := map[string]string{
		"knowledge": testgit.Run(t, fx.root, "status", "--porcelain"),
		"backend":   testgit.Run(t, fx.backendDir, "status", "--porcelain"),
		"worker":    testgit.Run(t, fx.workerDir, "status", "--porcelain"),
	}

	args := []string{"stale", "--knowledge-rev", fx.knowledgeV1, "--json"}
	_, raw1 := run(t, fx.root, 0, args...)
	_, raw2 := run(t, fx.root, 0, args...)
	if raw1 != raw2 {
		t.Fatalf("ket stale --json not deterministic:\nrun1=%s\nrun2=%s", raw1, raw2)
	}

	for name, dir := range map[string]string{
		"knowledge": fx.root,
		"backend":   fx.backendDir,
		"worker":    fx.workerDir,
	} {
		if after := testgit.Run(t, dir, "status", "--porcelain"); after != statusBefore[name] {
			t.Fatalf("ket stale mutated %s worktree:\nbefore=%q\nafter=%q", name, statusBefore[name], after)
		}
	}
}

func TestValidatePRTableImpactAndStaleHints(t *testing.T) {
	temporaryConfig(t, t.TempDir())
	root := testgit.Init(t, "sha1")
	run(t, root, 0, "setup", "--yes", "--project-id", "pr-v2-demo")

	backendDir := testgit.Init(t, "sha1")
	workerDir := testgit.Init(t, "sha1")

	// Worker v1: no points_ledger reference.
	testgit.Write(t, workerDir, "jobs/other.sql", "SELECT 1;\n")
	workerV1 := commit(t, workerDir, "worker v1")

	// Worker v2: references points_ledger.
	testgit.Write(t, workerDir, "jobs/points.sql", "SELECT user_id FROM points_ledger;\n")
	workerV2 := commit(t, workerDir, "worker v2")

	// Backend base commit.
	testgit.Write(t, backendDir, "points/calc.go", "package points\n// base\n")
	testgit.Write(t, backendDir, "db/migrations/001_points.sql", "CREATE TABLE points_ledger (id BIGINT);\n")
	base := commit(t, backendDir, "backend base")

	// Backend PR head commit: modifies points/calc.go, adds migration for points_ledger + unextractable migration.
	testgit.Write(t, backendDir, "points/calc.go", "package points\n// pr change\n")
	testgit.Write(t, backendDir, "db/migrations/002_points_note.sql", "ALTER TABLE points_ledger ADD COLUMN note TEXT;\n")
	testgit.Write(t, backendDir, "db/migrations/003_comment.sql", "-- comment only\nSELECT 1;\n")
	head := commit(t, backendDir, "backend pr head")

	// Move backend HEAD past PR head to verify PR staleness compares against --head, not worktree HEAD!
	testgit.Write(t, backendDir, "billing/extra.go", "package billing\n// future commit\n")
	commit(t, backendDir, "backend future commit after PR head")

	// Configure governance baseline with scan.table_sources, impact_rules, policy.ci, capability rule, and data contract.
	editJSON(t, root, configFile, func(c map[string]any) {
		c["capabilities"] = []map[string]any{
			{"id": "points", "owners": []string{"@points-owner"}},
		}
		c["repositories"] = []map[string]any{
			{"id": "backend", "role": "service", "location": "external", "delivery": true},
			{"id": "worker", "role": "worker", "location": "external", "delivery": true},
		}
		c["impact_rules"] = []map[string]any{
			{
				"id":           "points-code",
				"repository":   "backend",
				"glob":         "points/**",
				"capabilities": []string{"points"},
				"contracts":    []string{},
				"reason":       "points logic",
			},
			{
				"id":           "points-migrations",
				"repository":   "backend",
				"glob":         "db/migrations/**",
				"capabilities": []string{},
				"contracts":    []string{"points_ledger"},
				"reason":       "points ledger schema",
			},
		}
		c["scan"] = map[string]any{
			"table_sources": []map[string]any{
				{"repository": "backend", "globs": []string{"db/migrations/**"}},
			},
		}
		c["policy"].(map[string]any)["ci"] = map[string]any{
			"declaration_required_paths": []map[string]any{
				{"repository": "backend", "glob": "points/**"},
			},
		}
	})

	writeCapabilityRule(t, root, "points", "rules", map[string]any{
		"schema_version": 1,
		"document":       "rules.md",
		"capability":     "points",
		"owners":         []string{"@points-owner"},
		"status":         "recorded",
		"provenance":     "written",
		"sources":        []map[string]any{{"type": "doc", "ref": "PRD-1"}},
		"verified_against": []map[string]any{
			{"repository_id": "backend", "revision": base, "verified_on": "2026-11-01"},
		},
	}, "# Points Rules\n")

	writeContract(t, root, "knowledge/contracts/data", "points_ledger", map[string]any{
		"schema_version":   1,
		"contract_id":      "points_ledger",
		"document":         "points_ledger.md",
		"kind":             "data_table",
		"status":           "recorded",
		"provenance":       "written",
		"tables":           []map[string]any{{"name": "points_ledger"}},
		"owner_repository": "backend",
		"owners":           []string{"@alice"},
		"declared_writers": []map[string]any{{"repository_id": "backend"}},
		"declared_readers": []map[string]any{{"repository_id": "worker"}},
		"capabilities":     []string{"points"},
		"change_rules":     "Additive only.",
		"verified_against": []map[string]any{
			{"repository_id": "backend", "revision": base, "verified_on": "2026-11-01"},
		},
	}, "# Points Ledger\n")

	governance := commit(t, root, "governance baseline v2")

	run(t, root, 0, "repo", "bind", "backend", backendDir, "--json")
	run(t, root, 0, "repo", "bind", "worker", workerDir, "--json")

	// A. Without --change-declaration: v1 gate MUST still exit 1 with KET_CHANGE_DECLARATION_REQUIRED,
	// while still enriching table_impact, stale hints, and review_items.
	baseArgs := []string{"validate", "--repo", "backend", "--base", base, "--head", head,
		"--governance-baseline", governance, "--json"}
	rFail, _ := run(t, root, 1, baseArgs...)
	expectDiagnostic(t, rFail, "KET_CHANGE_DECLARATION_REQUIRED")
	expectDiagnostic(t, rFail, "KET_IMPACT_TABLE_UNKNOWN")
	expectDiagnostic(t, rFail, "KET_PR_TABLE_IMPACT")
	expectDiagnostic(t, rFail, "KET_STALE_CANDIDATE")

	// B. With valid --change-declaration: v1 PR gate PASSES (exit 0 — stale & table hints MUST NOT flip to exit 1!).
	decl := map[string]any{
		"schema_version":        1,
		"repository_id":         "backend",
		"base_revision":         base,
		"head_revision":         head,
		"governance_revision":   governance,
		"change_kind":           "ordinary",
		"impact_assessment":     "confirmed",
		"knowledge_action":      "deferred",
		"affected_capabilities": []string{"points"},
		"deferred": map[string]any{
			"issue_ref": "ISSUE-42",
			"owner":     "@points-owner",
			"target":    map[string]string{"type": "milestone", "value": "next"},
		},
	}
	declPath := filepath.Join(t.TempDir(), "decl.json")
	declBytes, err := json.Marshal(decl)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(declPath, declBytes, 0o600); err != nil {
		t.Fatal(err)
	}

	passArgs := append(slices.Clone(baseArgs), "--change-declaration", declPath)
	rPass, rawPass1 := run(t, root, 0, passArgs...)
	if rPass.Status != "completed_with_issues" {
		t.Fatalf("expected completed_with_issues, got %q", rPass.Status)
	}

	// Verify table_impact inside result["impact"].
	impactRes := rPass.Result["impact"].(map[string]any)
	ti, ok := impactRes["table_impact"].(map[string]any)
	if !ok {
		t.Fatalf("expected result.impact.table_impact, got %+v", impactRes)
	}
	ptsTbl := findImpactTable(t, ti, "points_ledger")
	if ptsTbl["contract_id"] != "points_ledger" || !slices.Equal(ptsTbl["repositories"].([]any), []any{"worker"}) || ptsTbl["match_count"].(float64) != 1 {
		t.Fatalf("unexpected PR table_impact entry: %+v", ptsTbl)
	}
	if w := findImpactRepo(t, ti, "worker"); w["revision"] != workerV2 {
		t.Fatalf("expected worker at workerV2: %+v", w)
	}
	if len(ti["unknown_tables"].([]any)) != 1 {
		t.Fatalf("expected 1 unknown_tables entry: %+v", ti["unknown_tables"])
	}

	// Verify stale hints in result["stale"] (comparing against PR --head, NOT backend's newer HEAD!).
	staleRes, ok := rPass.Result["stale"].(map[string]any)
	if !ok {
		t.Fatalf("expected result.stale in PR validation result: %+v", rPass.Result)
	}
	if staleRes["staleness_enabled"] != true || staleRes["knowledge_revision"] != governance {
		t.Fatalf("unexpected stale metadata: %+v", staleRes)
	}
	candidates := staleRes["stale_candidates"].([]any)
	if len(candidates) != 2 {
		t.Fatalf("expected 2 stale_candidates (points rule + points_ledger contract), got %+v", candidates)
	}
	for _, rawObj := range candidates {
		obj := rawObj.(map[string]any)
		comp := findStaleComparison(t, obj, "backend")
		if comp["verdict"] != "STALE_CANDIDATE" || comp["target_revision"] != head {
			t.Fatalf("PR stale must compare against PR head %s, got %+v", head, comp)
		}
	}

	// Verify review_items contains table impact, unknown table, and stale candidate entries.
	reviews := rPass.Result["review_items"].([]any)
	reviewCodes := map[string]bool{}
	for _, raw := range reviews {
		reviewCodes[raw.(map[string]any)["code"].(string)] = true
	}
	for _, code := range []string{"KET_PR_TABLE_IMPACT", "KET_IMPACT_TABLE_UNKNOWN", "KET_STALE_CANDIDATE"} {
		if !reviewCodes[code] {
			t.Fatalf("missing %s in review_items: %+v", code, reviews)
		}
	}

	// Determinism check on repeated PR validation run.
	_, rawPass2 := run(t, root, 0, passArgs...)
	if rawPass1 != rawPass2 {
		t.Fatalf("PR validate --json not deterministic:\nrun1=%s\nrun2=%s", rawPass1, rawPass2)
	}

	// C. --rev worker=workerV1 pins worker scan in PR mode (0 matches for points_ledger at workerV1).
	rPin, _ := run(t, root, 0, append(slices.Clone(passArgs), "--rev", "worker="+workerV1)...)
	tiPin := rPin.Result["impact"].(map[string]any)["table_impact"].(map[string]any)
	ptsPin := findImpactTable(t, tiPin, "points_ledger")
	if ptsPin["match_count"].(float64) != 0 {
		t.Fatalf("expected 0 matches at workerV1, got %+v", ptsPin)
	}

	// D. --no-table-impact disables table impact while preserving path-level impact & stale hints.
	rNoTbl, _ := run(t, root, 0, append(slices.Clone(passArgs), "--no-table-impact")...)
	if _, exists := rNoTbl.Result["impact"].(map[string]any)["table_impact"]; exists {
		t.Fatalf("--no-table-impact must omit table_impact")
	}
	expectDiagnostic(t, rNoTbl, "KET_STALE_CANDIDATE")
	for _, d := range rNoTbl.Diagnostics {
		if d.Code == "KET_PR_TABLE_IMPACT" || d.Code == "KET_IMPACT_TABLE_UNKNOWN" {
			t.Fatalf("unexpected table diagnostic with --no-table-impact: %+v", d)
		}
	}

	// E. staleness.enabled=false on governance baseline suppresses STALE_CANDIDATE hints in PR mode.
	editJSON(t, root, configFile, func(c map[string]any) {
		c["staleness"] = map[string]any{"enabled": false}
	})
	govDisabled := commit(t, root, "governance with staleness disabled")
	decl["governance_revision"] = govDisabled
	declBytes, _ = json.Marshal(decl)
	if err := os.WriteFile(declPath, declBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	rDisabled, _ := run(t, root, 0, "validate", "--repo", "backend", "--base", base, "--head", head,
		"--governance-baseline", govDisabled, "--change-declaration", declPath, "--json")
	for _, d := range rDisabled.Diagnostics {
		if d.Code == "KET_STALE_CANDIDATE" {
			t.Fatalf("unexpected KET_STALE_CANDIDATE when staleness.enabled=false: %+v", d)
		}
	}
	if sr, ok := rDisabled.Result["stale"].(map[string]any); !ok || sr["staleness_enabled"] != false || len(sr["stale_candidates"].([]any)) != 0 {
		t.Fatalf("expected disabled stale report in PR result, got %+v", rDisabled.Result["stale"])
	}
}

func TestStaleRenameDetectionAndUnbornKnowledgeRepo(t *testing.T) {
	// 1. Unborn knowledge repo exits 2 with KET_CONFIG_MISSING.
	unbornRoot := testgit.Init(t, "sha1")
	rUnborn, _ := run(t, unbornRoot, 2, "stale", "--json")
	expectDiagnostic(t, rUnborn, "KET_CONFIG_MISSING")

	// 2. Moving a file out of a mapped glob via git mv triggers STALE_CANDIDATE (both OldPath and Path checked).
	temporaryConfig(t, t.TempDir())
	root := testgit.Init(t, "sha1")
	run(t, root, 0, "setup", "--yes", "--project-id", "rename-stale")
	codeDir := testgit.Init(t, "sha1")
	testgit.Write(t, codeDir, "api/handler.go", "package api\nfunc Handle() int { return 42 }\n")
	v1SHA := commit(t, codeDir, "v1")
	if err := os.MkdirAll(filepath.Join(codeDir, "internal"), 0o755); err != nil {
		t.Fatal(err)
	}
	testgit.Run(t, codeDir, "mv", "api/handler.go", "internal/handler.go")
	v2SHA := commit(t, codeDir, "mv out of api")

	editJSON(t, root, configFile, func(c map[string]any) {
		c["capabilities"] = []map[string]any{{"id": "api", "owners": []string{"@api-owner"}}}
		c["repositories"] = []map[string]any{{"id": "backend", "role": "service", "location": "external", "delivery": true}}
		c["impact_rules"] = []map[string]any{{
			"id": "api-glob", "repository": "backend", "glob": "api/**",
			"capabilities": []string{"api"}, "contracts": []string{}, "reason": "api handlers",
		}}
	})
	writeCapabilityRule(t, root, "api", "rules", map[string]any{
		"schema_version": 1, "document": "rules.md", "capability": "api",
		"owners": []string{"@api-owner"}, "status": "recorded", "provenance": "written",
		"sources": []map[string]any{{"type": "doc", "ref": "PRD-API"}},
		"verified_against": []map[string]any{
			{"repository_id": "backend", "revision": v1SHA, "verified_on": "2026-11-01"},
		},
	}, "# API Rules\n")
	commit(t, root, "knowledge")

	r, _ := run(t, root, 0, "stale", "--repo-path", "backend="+codeDir, "--json")
	apiObj := findStaleObject(t, r, "capability_rule", "api", "knowledge/references/api/rules.md")
	comp := findStaleComparison(t, apiObj, "backend")
	if comp["verdict"] != "STALE_CANDIDATE" || comp["target_revision"] != v2SHA {
		t.Fatalf("expected STALE_CANDIDATE for renamed file leaving mapped glob: %+v", comp)
	}
	if !slices.Equal(comp["sample_paths"].([]any), []any{"api/handler.go"}) {
		t.Fatalf("expected old path api/handler.go in sample_paths: %+v", comp["sample_paths"])
	}
}
