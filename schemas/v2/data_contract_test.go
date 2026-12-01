package v2

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

func TestDataContractSchemaValidation(t *testing.T) {
	contracts := mustCompile(t)
	base := fixture(t, Contract)
	if err := contracts.Validate(Contract, base); err != nil {
		t.Fatalf("valid contract fixture rejected: %v", err)
	}

	validCases := []struct {
		name, before, after string
	}{
		{
			name:   "recorded oral_recorded provenance",
			before: `"provenance": "written"`,
			after:  `"provenance": "oral_recorded"`,
		},
		{
			name:   "draft code_derived with empty owners",
			before: `"status": "recorded",` + "\n" + `  "provenance": "written",`,
			after:  `"status": "draft",` + "\n" + `  "provenance": "code_derived",`,
		},
		{
			name:   "draft ai_draft",
			before: `"status": "recorded",` + "\n" + `  "provenance": "written",`,
			after:  `"status": "draft",` + "\n" + `  "provenance": "ai_draft",`,
		},
		{
			name:   "sha256 verified_against revision",
			before: strings.Repeat("a", 40),
			after:  strings.Repeat("b", 64),
		},
	}

	for _, tc := range validCases {
		t.Run("valid/"+tc.name, func(t *testing.T) {
			data := change(t, Contract, tc.before, tc.after)
			if err := contracts.Validate(Contract, data); err != nil {
				t.Fatalf("expected valid contract for %s, got: %v", tc.name, err)
			}
		})
	}

	// Minimal draft contract: empty owners, empty writers/readers, empty capabilities, no verified_against.
	minimalDraft := []byte(`{
		"schema_version": 2,
		"contract_id": "orders",
		"document": "orders.md",
		"kind": "data_table",
		"status": "draft",
		"provenance": "code_derived",
		"tables": [{"name": "orders"}],
		"owner_repository": "main",
		"owners": [],
		"declared_writers": [],
		"declared_readers": [],
		"capabilities": [],
		"change_rules": "Draft rules pending review."
	}`)
	if err := contracts.Validate(Contract, minimalDraft); err != nil {
		t.Fatalf("minimal draft contract rejected: %v", err)
	}

	invalidCases := []struct {
		name, before, after string
	}{
		{name: "unknown schema_version", before: `"schema_version": 2`, after: `"schema_version": 3`},
		{name: "unknown top-level field", before: `"kind": "data_table"`, after: `"kind": "data_table", "extra": true`},
		{name: "wrong kind", before: `"kind": "data_table"`, after: `"kind": "api"`},
		{name: "invalid status", before: `"status": "recorded"`, after: `"status": "accepted"`},
		{name: "invalid provenance", before: `"provenance": "written"`, after: `"provenance": "guessed"`},
		{name: "recorded with empty owners", before: `"owners": ["@alice", "@bob"]`, after: `"owners": []`},
		{name: "recorded with code_derived", before: `"provenance": "written"`, after: `"provenance": "code_derived"`},
		{name: "recorded with ai_draft", before: `"provenance": "written"`, after: `"provenance": "ai_draft"`},
		{name: "duplicate owners", before: `"owners": ["@alice", "@bob"]`, after: `"owners": ["@alice", "@alice"]`},
		{name: "document with slash", before: `"document": "points_ledger.md"`, after: `"document": "sub/points_ledger.md"`},
		{name: "document not markdown", before: `"document": "points_ledger.md"`, after: `"document": "points_ledger.txt"`},
		{name: "invalid contract_id", before: `"contract_id": "points_ledger"`, after: `"contract_id": "bad id!"`},
		{name: "empty tables", before: `"tables": [`, after: `"tables": []`},
		{name: "unknown table field", before: `"name": "points_balance"`, after: `"name": "points_balance", "extra": 1`},
		{name: "empty table name", before: `"name": "points_balance"`, after: `"name": ""`},
		{name: "unknown writer field", before: `"repository_id": "main",`, after: `"repository_id": "main", "extra": 1,`},
		{name: "absolute writer path", before: `"internal/points/store.go"`, after: `"/etc/passwd"`},
		{name: "traversal writer path", before: `"internal/points/store.go"`, after: `"../outside/store.go"`},
		{name: "empty change_rules", before: `"change_rules": "Additive columns only; breaking changes require 2-release deprecation and reporting owner sign-off."`, after: `"change_rules": ""`},
		{name: "malformed verified_against revision", before: strings.Repeat("a", 40), after: "deadbeef"},
		{name: "uppercase verified_against revision", before: strings.Repeat("a", 40), after: strings.Repeat("A", 40)},
		{name: "malformed verified_on format", before: `"verified_on": "2026-11-30"`, after: `"verified_on": "2026-1-3"`},
		{name: "unknown verified_against field", before: `"verified_on": "2026-11-30"`, after: `"verified_on": "2026-11-30", "extra": 1`},
	}

	for _, tc := range invalidCases {
		t.Run("invalid/"+tc.name, func(t *testing.T) {
			var data []byte
			if tc.name == "empty tables" {
				data = []byte(`{
					"schema_version": 2, "contract_id": "orders", "document": "orders.md",
					"kind": "data_table", "status": "draft", "provenance": "written",
					"tables": [], "owner_repository": "main", "owners": [],
					"declared_writers": [], "declared_readers": [], "capabilities": [],
					"change_rules": "Notify owners."
				}`)
			} else {
				data = change(t, Contract, tc.before, tc.after)
			}
			var invalid *jsonschema.ValidationError
			if err := contracts.Validate(Contract, data); !errors.As(err, &invalid) {
				t.Fatalf("expected schema error for %s, got %v", tc.name, err)
			}
		})
	}

	// Strict JSON checks: duplicate key, trailing object, invalid UTF-8.
	dupKey := change(t, Contract, `"kind": "data_table"`, `"kind": "data_table", "kind": "data_table"`)
	var parseErr *ParseError
	if err := contracts.Validate(Contract, dupKey); !errors.As(err, &parseErr) || parseErr.Location != "/kind" {
		t.Fatalf("expected duplicate key error at /kind, got %v", err)
	}
	trailing := append(bytes.Clone(base), []byte("{}")...)
	if err := contracts.Validate(Contract, trailing); !errors.As(err, &parseErr) {
		t.Fatalf("expected trailing data error, got %v", err)
	}
	badUTF8 := append(bytes.Clone(base[:10]), 0xff)
	if err := contracts.Validate(Contract, badUTF8); !errors.As(err, &parseErr) {
		t.Fatalf("expected invalid UTF-8 error, got %v", err)
	}
}
