package v1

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
				SchemaVersion: 1, TaskSlug: "fix-points", Title: "fix-points",
				SourceType: "unspecified", Status: "in_progress", Stages: []string{}, Repositories: []TaskRepository{},
			},
		},
		{
			name: Bindings,
			record: &LocalBindings{
				SchemaVersion: 1, ProjectID: "example-project", KnowledgeRoot: "/absolute/canonical/knowledge-root",
				RepositoryPaths: map[string]string{"backend": "/absolute/canonical/backend"},
			},
		},
		{
			name: Envelope,
			record: &Response{
				SchemaVersion: 1, Command: "validate", Status: "incomplete",
				Diagnostics: []Diagnostic{{
					Code: "KET_OBJECT_UNAVAILABLE", Severity: "ERROR",
					Message: "The required object is missing locally",
					File:    "knowledge/iterations/fix-points/iteration.json", Location: ptr("/knowledge_base_sha"),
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
		SchemaVersion: 1, Command: "task init", Status: "completed",
		Result: map[string]any{"slug": "fix-points"}, Diagnostics: []Diagnostic{},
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
		{name: "duplicate version", data: []byte(`{"schema_version":1,"schema_version":2}`), loc: "/schema_version"},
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
		{name: "unknown version", schema: Iteration, before: `"schema_version": 1`, after: `"schema_version": 2`},
		{name: "unknown nested field", schema: Config, before: `"delivery": false`, after: `"delivery": false, "token": "invalid"`},
		{name: "invalid slug", schema: Iteration, before: `"task_slug": "fix-points"`, after: `"task_slug": "a--b"`},
		{name: "reserved slug", schema: Iteration, before: `"task_slug": "fix-points"`, after: `"task_slug": "con"`},
		{name: "closed without closure", schema: Iteration, before: `"in_progress"`, after: `"closed"`},
		{name: "wrong enum", schema: Iteration, before: `"unspecified"`, after: `"manual"`},
		{name: "invalid SHA", schema: Iteration, before: `"knowledge_base_sha": null`, after: `"knowledge_base_sha":"abcd"`},
		{name: "absolute shared path", schema: Config, before: `"knowledge/iterations"`, after: `"/tmp/iterations"`},
		{name: "parent traversal", schema: Config, before: `"knowledge/iterations"`, after: `"knowledge/../iterations"`},
		{name: "noncanonical shared path", schema: Config, before: `"knowledge/iterations"`, after: `"knowledge//iterations"`},
		{name: "ref expression", schema: Config, before: `"public_ref": null`, after: `"public_ref": "refs/heads/main~1"`},
		{name: "relative binding", schema: Bindings, before: `"/absolute/canonical/backend"`, after: `"relative/backend"`},
		{
			name: "range expression", schema: Config,
			before: `"public_ref": null`, after: `"public_ref": "refs/heads/main..other"`,
		},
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
	noDiagnostics := []byte(`{"schema_version":1,"command":"validate","status":"completed","result":{},"diagnostics":null}`)
	if err := contracts.Validate(Envelope, noDiagnostics); err == nil {
		t.Fatal("accepted null diagnostics")
	}
	localRef := change(t, Config, `"public_ref": null`, `"public_ref": "refs/remotes/origin/main"`)
	if err := contracts.Validate(Config, localRef); err != nil {
		t.Fatalf("valid local public ref: %v", err)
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
	for _, closure := range []string{deferred, updated, `{"disposition":"no_update_needed","summary":"Reviewed"}`} {
		data := change(t, Iteration, `"status": "in_progress"`, prefix+closure)
		if err := contracts.Validate(Iteration, data); err != nil {
			t.Fatalf("valid closure: %v", err)
		}
	}
	noOwner := strings.Replace(deferred, `"owner":"team-a",`, "", 1)
	noRefs := `{"disposition":"updated","summary":"Published","knowledge_refs":[]}`
	for _, closure := range []string{noOwner, noRefs, "null"} {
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
