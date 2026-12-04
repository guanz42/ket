package v2

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

func TestDesignFixturesAndGoWireTypes(t *testing.T) {
	contracts := mustCompile(t)
	for _, name := range []string{Config, Iteration, Bindings, Envelope} {
		if err := contracts.Validate(name, fixture(t, name)); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
	}

	for _, check := range []struct {
		name   string
		record any
	}{
		{
			name: Iteration,
			record: &TaskInitRecord{
				SchemaVersion: Version, TaskSlug: "001-fix-points", Title: "001-fix-points",
				SourceType: "unspecified", Status: "in_progress", Stages: []string{}, Repositories: []TaskRepository{},
			},
		},
		{
			name: Bindings,
			record: &LocalBindings{
				SchemaVersion: Version, ProjectID: "example-project", KnowledgeRoot: "/absolute/canonical/knowledge-root",
				RepositoryPaths: map[string]string{"backend": "/absolute/canonical/backend"},
			},
		},
		{
			name: Envelope,
			record: &Response{
				SchemaVersion: Version, Command: "validate", Status: "incomplete",
				Diagnostics: []Diagnostic{{
					Code: "KET_OBJECT_UNAVAILABLE", Severity: "ERROR",
					Message: "The required object is missing locally",
					File:    "knowledge/iterations/001-fix-points/iteration.json", Location: ptr("/knowledge_base_sha"),
				}},
			},
		},
	} {
		t.Run(check.name, func(t *testing.T) {
			data, err := json.Marshal(check.record)
			if err != nil {
				t.Fatal(err)
			}
			if err := contracts.Validate(check.name, data); err != nil {
				t.Fatalf("Go wire type emitted invalid data: %v", err)
			}
			got, err := decodeObject(data)
			if err != nil {
				t.Fatal(err)
			}
			wantData := fixture(t, check.name)
			want, err := decodeObject(wantData)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("Go output differs from fixture:\n%s\n%s", data, wantData)
			}
			decoded := reflect.New(reflect.TypeOf(check.record).Elem()).Interface()
			if err := json.Unmarshal(wantData, decoded); err != nil || !reflect.DeepEqual(decoded, check.record) {
				t.Fatalf("fixture did not round-trip: %+v, %v", decoded, err)
			}
		})
	}
	response := Response{
		SchemaVersion: Version, Command: "task init", Status: "completed",
		Result: map[string]any{"slug": "001-fix-points"}, Diagnostics: []Diagnostic{},
	}
	raw, err := json.Marshal(response)
	if err != nil {
		t.Fatal(err)
	}
	if err := contracts.Validate(Envelope, raw); err != nil {
		t.Fatalf("success envelope: %v", err)
	}
}

func TestStrictJSONParsing(t *testing.T) {
	contracts := mustCompile(t)
	for _, check := range []struct {
		name string
		data []byte
		loc  string
	}{
		{name: "duplicate version", data: []byte(`{"schema_version":2,"schema_version":3}`), loc: "/schema_version"},
		{
			name: "escaped nested duplicate",
			data: []byte(`{"outer":[{"a~/":1,"\u0061~/":2}]}`), loc: "/outer/0/a~0~1",
		},
		{name: "trailing object", data: append(fixture(t, Iteration), []byte(`{}`)...), loc: ""},
		{name: "invalid UTF8", data: []byte{'{', '"', 0xff, '"', '}'}, loc: ""},
		{name: "top-level array", data: []byte(`[]`), loc: ""},
		{name: "truncated", data: []byte(`{"a":`), loc: "/a"},
	} {
		t.Run(check.name, func(t *testing.T) {
			var parse *ParseError
			err := contracts.Validate(Iteration, check.data)
			if !errors.As(err, &parse) || parse.Location != check.loc {
				t.Fatalf("expected parse error %q, got %v", check.loc, err)
			}
		})
	}
	deep := []byte(`{"a":` + strings.Repeat("[", maxDepth+1) + strings.Repeat("]", maxDepth+1) + "}")
	if err := contracts.Validate(Iteration, deep); err == nil || !strings.Contains(err.Error(), "nesting limit") {
		t.Fatalf("deep input: %v", err)
	}
}

func TestStructuralConstraints(t *testing.T) {
	contracts := mustCompile(t)
	for _, check := range []struct {
		name, schema, before, after string
	}{
		{name: "retired schema version", schema: Config, before: `"schema_version": 2`, after: `"schema_version": 1`},
		{name: "retired public ref", schema: Config, before: `"require_git_isolation": false`, after: `"require_git_isolation": false, "public_ref": null`},
		{name: "unknown version", schema: Iteration, before: `"schema_version": 2`, after: `"schema_version": 3`},
		{name: "unknown nested field", schema: Config, before: `"location": "self"`, after: `"location": "self", "token": "invalid"`},
		{name: "invalid slug", schema: Iteration, before: `"task_slug": "001-fix-points"`, after: `"task_slug": "001-a--b"`},
		{name: "unnumbered slug", schema: Iteration, before: `"task_slug": "001-fix-points"`, after: `"task_slug": "fix-points"`},
		{name: "zero slug number", schema: Iteration, before: `"task_slug": "001-fix-points"`, after: `"task_slug": "000-fix-points"`},
		{name: "closed without closure", schema: Iteration, before: `"in_progress"`, after: `"closed"`},
		{name: "wrong enum", schema: Iteration, before: `"unspecified"`, after: `"manual"`},
		{name: "invalid SHA", schema: Iteration, before: `"knowledge_base_sha": null`, after: `"knowledge_base_sha":"abcd"`},
		{name: "absolute shared path", schema: Config, before: `"knowledge/iterations"`, after: `"/tmp/iterations"`},
		{name: "parent traversal", schema: Config, before: `"knowledge/iterations"`, after: `"knowledge/../iterations"`},
		{name: "noncanonical shared path", schema: Config, before: `"knowledge/iterations"`, after: `"knowledge//iterations"`},
		{name: "relative binding", schema: Bindings, before: `"/absolute/canonical/backend"`, after: `"relative/backend"`},
		{name: "bad pointer", schema: Envelope, before: `"/knowledge_base_sha"`, after: `"/bad~2"`},
	} {
		t.Run(check.name, func(t *testing.T) {
			data := change(t, check.schema, check.before, check.after)
			var invalid *jsonschema.ValidationError
			if err := contracts.Validate(check.schema, data); !errors.As(err, &invalid) {
				t.Fatalf("expected schema error, got %v", err)
			}
		})
	}
	noDiagnostics := []byte(`{"schema_version":2,"command":"validate","status":"completed","result":{},"diagnostics":null}`)
	if err := contracts.Validate(Envelope, noDiagnostics); err == nil {
		t.Fatal("accepted null diagnostics")
	}
	for _, length := range []int{40, 64} {
		sha := strings.Repeat("a", length)
		data := change(t, Iteration, `"knowledge_base_sha": null`, `"knowledge_base_sha":"`+sha+`"`)
		if err := contracts.Validate(Iteration, data); err != nil {
			t.Fatalf("%d-character OID should pass structural validation: %v", length, err)
		}
	}
}

func TestDeferredAndUpdatedClosure(t *testing.T) {
	contracts := mustCompile(t)
	prefix := `"status":"closed","closure":`
	deferred := `{"disposition":"deferred","summary":"Track work","knowledge_refs":[],"deferred":` +
		`{"issue_ref":"ISSUE-987","owner":"team-a","target":{"type":"milestone","value":"release-Q4"}}}`
	updated := `{"disposition":"updated","summary":"Published","knowledge_refs":[{"knowledge_revision":"` +
		strings.Repeat("a", 40) + `","path":"knowledge/points.md"}]}`
	updatedSameCommit := `{"disposition":"updated","summary":"Published in same commit","knowledge_refs":[{"path":"knowledge/points.md"}]}`
	updatedNullRev := `{"disposition":"updated","summary":"Published null rev","knowledge_refs":[{"knowledge_revision":null,"path":"knowledge/points.md"}]}`
	for _, closure := range []string{deferred, updated, updatedSameCommit, updatedNullRev, `{"disposition":"no_update_needed","summary":"Reviewed"}`} {
		data := change(t, Iteration, `"status": "in_progress"`, prefix+closure)
		if err := contracts.Validate(Iteration, data); err != nil {
			t.Fatalf("valid closure: %v", err)
		}
	}
	noOwner := strings.Replace(deferred, `"owner":"team-a",`, "", 1)
	noRefs := `{"disposition":"updated","summary":"Published","knowledge_refs":[]}`
	badRev := `{"disposition":"updated","summary":"Bad rev","knowledge_refs":[{"knowledge_revision":"same_commit","path":"knowledge/points.md"}]}`
	for _, closure := range []string{noOwner, noRefs, badRev, "null"} {
		data := change(t, Iteration, `"status": "in_progress"`, prefix+closure)
		if err := contracts.Validate(Iteration, data); err == nil {
			t.Fatalf("accepted invalid closure: %s", closure)
		}
	}
}

func TestUnbundledSchemaRefIsRefused(t *testing.T) {
	compiler := jsonschema.NewCompiler()
	compiler.UseLoader(embeddedOnly{})
	const url = "https://ket.invalid/fixture.json"
	doc := map[string]any{"$ref": "https://ket.invalid/missing.json"}
	if err := compiler.AddResource(url, doc); err != nil {
		t.Fatal(err)
	}
	if _, err := compiler.Compile(url); err == nil || !strings.Contains(err.Error(), "not bundled") {
		t.Fatalf("unregistered schema reference: %v", err)
	}
}

func TestConfigV2SchemaValidation(t *testing.T) {
	contracts := mustCompile(t)
	v2Data := fixture(t, "config-v2")
	if err := contracts.Validate(Config, v2Data); err != nil {
		t.Fatalf("valid v2 config rejected: %v", err)
	}

	// Minimal optional sections should also be accepted.
	for _, check := range []struct {
		name, before, after string
	}{
		{
			name:   "empty capabilities and empty scan/staleness",
			before: `"impact_rules": []`,
			after:  `"impact_rules": [], "capabilities": [], "scan": {}, "staleness": {}`,
		},
		{
			name:   "staleness disabled",
			before: `"impact_rules": []`,
			after:  `"impact_rules": [], "staleness": {"enabled": false}`,
		},
		{
			name:   "optional questions and contracts directories",
			before: `"decisions_directory": "knowledge/decisions"`,
			after:  `"decisions_directory": "knowledge/decisions", "questions_directory": "docs/questions", "contracts_directory": "docs/contracts"`,
		},
	} {
		t.Run("valid/"+check.name, func(t *testing.T) {
			data := change(t, Config, check.before, check.after)
			if err := contracts.Validate(Config, data); err != nil {
				t.Fatalf("expected valid config, got: %v", err)
			}
		})
	}

	for _, check := range []struct {
		name, before, after string
	}{
		{name: "unknown knowledge field", before: `"questions_directory": "knowledge/questions"`, after: `"questions_directory": "knowledge/questions", "extra": "x"`},
		{name: "absolute questions_directory", before: `"questions_directory": "knowledge/questions"`, after: `"questions_directory": "/tmp/questions"`},
		{name: "traversal contracts_directory", before: `"contracts_directory": "knowledge/contracts/data"`, after: `"contracts_directory": "knowledge/../contracts"`},
		{name: "unknown capability field", before: `"owners": ["@carol"]`, after: `"owners": ["@carol"], "extra": true`},
		{name: "empty capability owners", before: `"owners": ["@carol"]`, after: `"owners": []`},
		{name: "duplicate capability owners", before: `"owners": ["@alice", "@bob"]`, after: `"owners": ["@alice", "@alice"]`},
		{name: "unknown scan field", before: `"ignore_globs": ["vendor/**", "**/testdata/**"]`, after: `"ignore_globs": ["vendor/**"], "extra": true`},
		{name: "empty table_sources globs", before: `"globs": ["db/migrations/**/*.sql", "db/schema.sql"]`, after: `"globs": []`},
		{name: "unknown table_sources field", before: `"repository": "main",`, after: `"repository": "main", "extra": 1,`},
		{name: "extra_pattern group zero", before: `"group": 1`, after: `"group": 0`},
		{name: "extra_pattern group negative", before: `"group": 1`, after: `"group": -1`},
		{name: "extra_pattern group empty string", before: `"group": "table"`, after: `"group": ""`},
		{name: "extra_pattern group boolean", before: `"group": 1`, after: `"group": true`},
		{name: "unknown extra_pattern field", before: `"group": 1`, after: `"group": 1, "extra": "no"`},
		{name: "limits max_files zero", before: `"max_files": 50000`, after: `"max_files": 0`},
		{name: "limits max_file_bytes zero", before: `"max_file_bytes": 524288`, after: `"max_file_bytes": 0`},
		{name: "limits max_total_bytes negative", before: `"max_total_bytes": 134217728`, after: `"max_total_bytes": -5`},
		{name: "limits non-integer max_files", before: `"max_files": 50000`, after: `"max_files": 1.5`},
		{name: "unknown limits field", before: `"max_files": 50000`, after: `"max_files": 50000, "extra": 1`},
		{name: "staleness enabled string", before: `"enabled": true`, after: `"enabled": "true"`},
		{name: "staleness enabled null", before: `"enabled": true`, after: `"enabled": null`},
		{name: "unknown staleness field", before: `"enabled": true`, after: `"enabled": true, "extra": false`},
		{name: "unknown schema_version", before: `"schema_version": 2`, after: `"schema_version": 3`},
	} {
		t.Run("invalid/"+check.name, func(t *testing.T) {
			data := change(t, "config-v2", check.before, check.after)
			var invalid *jsonschema.ValidationError
			if err := contracts.Validate(Config, data); !errors.As(err, &invalid) {
				t.Fatalf("expected schema error for %s, got %v", check.name, err)
			}
		})
	}

	// Strict JSON parse checks on v2 config.
	dupStaleness := change(t, "config-v2", `"enabled": true`, `"enabled": true, "enabled": false`)
	var parseErr *ParseError
	if err := contracts.Validate(Config, dupStaleness); !errors.As(err, &parseErr) || parseErr.Location != "/staleness/enabled" {
		t.Fatalf("expected duplicate key parse error at /staleness/enabled, got %v", err)
	}
	trailing := append(bytes.Clone(v2Data), []byte("{}")...)
	if err := contracts.Validate(Config, trailing); !errors.As(err, &parseErr) {
		t.Fatalf("expected trailing data parse error, got %v", err)
	}
	badUTF8 := append(bytes.Clone(v2Data[:10]), 0xff)
	if err := contracts.Validate(Config, badUTF8); !errors.As(err, &parseErr) {
		t.Fatalf("expected invalid UTF-8 parse error, got %v", err)
	}
}

func TestCommonV2Definitions(t *testing.T) {
	commonRaw, err := documents.ReadFile("common.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	commonObj, err := decodeObject(commonRaw)
	if err != nil {
		t.Fatal(err)
	}
	compiler := jsonschema.NewCompiler()
	compiler.UseLoader(embeddedOnly{})
	if err := compiler.AddResource(baseURL+"common.schema.json", commonObj); err != nil {
		t.Fatal(err)
	}
	harness := map[string]any{
		"$schema":              "https://json-schema.org/draft/2020-12/schema",
		"type":                 "object",
		"additionalProperties": false,
		"properties": map[string]any{
			"date":             map[string]any{"$ref": "common.schema.json#/$defs/date"},
			"question_id":      map[string]any{"$ref": "common.schema.json#/$defs/questionId"},
			"question_id_list": map[string]any{"$ref": "common.schema.json#/$defs/questionIdList"},
			"provenance":       map[string]any{"$ref": "common.schema.json#/$defs/provenance"},
			"verified_against": map[string]any{"$ref": "common.schema.json#/$defs/verifiedAgainst"},
			"source_ref":       map[string]any{"$ref": "common.schema.json#/$defs/sourceRef"},
		},
	}
	if err := compiler.AddResource(baseURL+"harness.schema.json", harness); err != nil {
		t.Fatal(err)
	}
	schema, err := compiler.Compile(baseURL + "harness.schema.json")
	if err != nil {
		t.Fatalf("compile common v2 $defs harness: %v", err)
	}

	validCases := []string{
		`{"date":"2026-11-30"}`,
		`{"question_id":"Q-001"}`,
		`{"question_id":"Q-1234"}`,
		`{"question_id_list":["Q-001","Q-002"]}`,
		`{"provenance":"written"}`,
		`{"provenance":"oral_recorded"}`,
		`{"provenance":"code_derived"}`,
		`{"provenance":"ai_draft"}`,
		`{"verified_against":{"repository_id":"main","revision":"` + strings.Repeat("a", 40) + `","verified_on":"2026-11-30"}}`,
		`{"verified_against":{"repository_id":"main","verified_on":"2026-11-30"}}`,
		`{"verified_against":{"repository_id":"main","revision":null,"verified_on":"2026-11-30"}}`,
		`{"source_ref":{"type":"doc","ref":"docs/spec.md"}}`,
		`{"source_ref":{"type":"question","ref":"Q-001","note":"Clarified in review"}}`,
	}
	for _, raw := range validCases {
		obj, err := decodeObject([]byte(raw))
		if err != nil {
			t.Fatalf("decode %s: %v", raw, err)
		}
		if err := schema.Validate(obj); err != nil {
			t.Fatalf("expected valid common v2 payload %s, got: %v", raw, err)
		}
	}

	invalidCases := []string{
		`{"date":"2026-1-30"}`,
		`{"date":"2026/11/30"}`,
		`{"question_id":"Q-01"}`,
		`{"question_id":"q-001"}`,
		`{"question_id_list":["Q-001","Q-001"]}`,
		`{"provenance":"inferred"}`,
		`{"verified_against":{"repository_id":"main","revision":"short","verified_on":"2026-11-30"}}`,
		`{"verified_against":{"repository_id":"main","revision":"` + strings.Repeat("a", 40) + `","verified_on":"2026-11-30","extra":1}}`,
		`{"source_ref":{"type":"unknown","ref":"x"}}`,
		`{"source_ref":{"type":"doc","ref":"x","extra":1}}`,
	}
	for _, raw := range invalidCases {
		obj, err := decodeObject([]byte(raw))
		if err != nil {
			t.Fatalf("decode %s: %v", raw, err)
		}
		if err := schema.Validate(obj); err == nil {
			t.Fatalf("expected invalid common v2 payload %s to fail", raw)
		}
	}
}

func TestRulesSchemaValidation(t *testing.T) {
	contracts := mustCompile(t)
	rulesData := fixture(t, "rules")
	if err := contracts.Validate(Rules, rulesData); err != nil {
		t.Fatalf("valid rules fixture rejected: %v", err)
	}

	validVariants := []struct {
		name, before, after string
	}{
		{
			name:   "topic rule with oral_recorded",
			before: `"document": "rules.md"`,
			after:  `"document": "rules-short-month.md"`,
		},
		{
			name:   "oral_recorded recorded rule",
			before: `"provenance": "written"`,
			after:  `"provenance": "oral_recorded"`,
		},
	}
	for _, tc := range validVariants {
		t.Run("valid/"+tc.name, func(t *testing.T) {
			data := change(t, "rules", tc.before, tc.after)
			if err := contracts.Validate(Rules, data); err != nil {
				t.Fatalf("expected valid rules variant %s, got: %v", tc.name, err)
			}
		})
	}

	minimalDrafts := []string{
		`{"schema_version":2,"document":"rules.md","capability":"points","owners":[],"status":"draft","provenance":"code_derived"}`,
		`{"schema_version":2,"document":"rules-edge_1.md","capability":"points","owners":[],"status":"draft","provenance":"ai_draft"}`,
		`{"schema_version":2,"document":"rules.md","capability":"points","owners":["@alice"],"status":"draft","provenance":"written"}`,
	}
	for i, raw := range minimalDrafts {
		if err := contracts.Validate(Rules, []byte(raw)); err != nil {
			t.Fatalf("minimal draft %d rejected: %v", i, err)
		}
	}

	invalidCases := []struct {
		name, before, after string
	}{
		{name: "unknown schema_version", before: `"schema_version": 2`, after: `"schema_version": 3`},
		{name: "unknown top-level field", before: `"coverage_check": true`, after: `"coverage_check": true, "extra": 1`},
		{name: "non-rule document filename", before: `"document": "rules.md"`, after: `"document": "guide.md"`},
		{name: "dangling hyphen topic filename", before: `"document": "rules.md"`, after: `"document": "rules-.md"`},
		{name: "recorded empty owners", before: `"owners": ["@alice", "@bob"]`, after: `"owners": []`},
		{name: "recorded duplicate owners", before: `"owners": ["@alice", "@bob"]`, after: `"owners": ["@alice", "@alice"]`},
		{name: "recorded with code_derived", before: `"provenance": "written"`, after: `"provenance": "code_derived"`},
		{name: "recorded with ai_draft", before: `"provenance": "written"`, after: `"provenance": "ai_draft"`},
		{name: "dimension wildcard value", before: `"channel": ["app", "web"]`, after: `"channel": ["app", "*"]`},
		{name: "dimension empty values", before: `"channel": ["app", "web"]`, after: `"channel": []`},
		{name: "dimension duplicate values", before: `"channel": ["app", "web"]`, after: `"channel": ["app", "app"]`},
		{name: "scenario invalid status", before: `"status": "undefined"`, after: `"status": "pending"`},
		{name: "defined scenario empty sources", before: `"sources": [{"type": "doc", "ref": "docs/prd-points.md#normal"}]`, after: `"sources": []`},
		{name: "open scenario bad question_id", before: `"question_id": "Q-002"`, after: `"question_id": "Q-12"`},
		{name: "scenario unknown field", before: `"summary": "Deferred until web subscription launch"`, after: `"summary": "Deferred", "extra": true`},
		{name: "verified_against short oid", before: `"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"`, after: `"abcd"`},
		{name: "verified_against bad date", before: `"2026-11-30"`, after: `"2026/11/30"`},
	}
	for _, tc := range invalidCases {
		t.Run("invalid/"+tc.name, func(t *testing.T) {
			data := change(t, "rules", tc.before, tc.after)
			var invalid *jsonschema.ValidationError
			if err := contracts.Validate(Rules, data); !errors.As(err, &invalid) {
				t.Fatalf("expected schema error for %s, got %v", tc.name, err)
			}
		})
	}

	// Recorded without sources key, defined scenario without sources key, open scenario without question_id key.
	missingRequired := []string{
		`{"schema_version":2,"document":"rules.md","capability":"points","owners":["@alice"],"status":"recorded","provenance":"written"}`,
		`{"schema_version":2,"document":"rules.md","capability":"points","owners":["@alice"],"status":"recorded","provenance":"written","sources":[]}`,
		`{"schema_version":2,"document":"rules.md","capability":"points","owners":[],"status":"draft","provenance":"written","dimensions":{"c":["a"]},"scenarios":[{"id":"s1","status":"defined","when":{"c":"a"}}]}`,
		`{"schema_version":2,"document":"rules.md","capability":"points","owners":[],"status":"draft","provenance":"written","dimensions":{"c":["a"]},"scenarios":[{"id":"s1","status":"open","when":{"c":"a"}}]}`,
	}
	for i, raw := range missingRequired {
		var invalid *jsonschema.ValidationError
		if err := contracts.Validate(Rules, []byte(raw)); !errors.As(err, &invalid) {
			t.Fatalf("missing required case %d: expected schema error, got %v", i, err)
		}
	}

	// Strict JSON parsing checks on rules schema.
	dupKey := change(t, "rules", `"status": "recorded"`, `"status": "recorded", "status": "draft"`)
	var parseErr *ParseError
	if err := contracts.Validate(Rules, dupKey); !errors.As(err, &parseErr) || parseErr.Location != "/status" {
		t.Fatalf("expected duplicate key error at /status, got %v", err)
	}
	trailing := append(bytes.Clone(rulesData), []byte("{}")...)
	if err := contracts.Validate(Rules, trailing); !errors.As(err, &parseErr) {
		t.Fatalf("expected trailing data parse error, got %v", err)
	}
}

func ptr(s string) *string { return &s }

func mustCompile(t *testing.T) *Contracts {
	t.Helper()
	contracts, err := Compile()
	if err != nil {
		t.Fatal(err)
	}
	return contracts
}

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", name+".json"))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func change(t *testing.T, schema, before, after string) []byte {
	t.Helper()
	data := fixture(t, schema)
	if !bytes.Contains(data, []byte(before)) {
		t.Fatalf("fixture %s does not contain %s", schema, before)
	}
	return bytes.Replace(data, []byte(before), []byte(after), 1)
}
