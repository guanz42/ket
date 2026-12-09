package doc

import (
	"reflect"
	"strings"
	"testing"
)

func TestFrontmatter(t *testing.T) {
	input := `---
status: active # reviewed
paths: ["src/**", 'tests/[a-z]*.go', "docs/with,comma.md"]
verified_at: a1b2c3d
tags:
  - source
  - docs-2 # annotation
summary: 'Owner''s note: code and docs'
---
# Heading

---
Markdown after a horizontal rule.
`
	d, err := Parse("rules/example.md", Rule, input, "git_tree")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(d.Paths, []string{"src/**", "tests/[a-z]*.go", "docs/with,comma.md"}) ||
		!reflect.DeepEqual(d.Tags, []string{"source", "docs-2"}) {
		t.Fatalf("incorrect lists: %+v", d)
	}
	if d.Summary != "Owner's note: code and docs" || d.VerifiedAt != "a1b2c3d" ||
		!strings.Contains(d.Body, "---\nMarkdown") {
		t.Fatalf("incorrect scalar or body: %+v", d)
	}

	d, err = Parse("questions/Q-001-example.md", Question, "---\r\nstatus: open\r\n---\r\nA question", "worktree")
	if err != nil || d.Body != "A question" || !d.Matches("src/example.go") {
		t.Fatalf("pathless question = %+v, %v", d, err)
	}
}

func TestMalformedFrontmatter(t *testing.T) {
	for _, tc := range []struct {
		name, input, want string
	}{
		{name: "no frontmatter", input: "# Body", want: ":1: expected opening"},
		{name: "no delimiter", input: "---\nstatus: active\n", want: ":1: missing closing"},
		{name: "unknown", input: "status: active\npath: [src/**]\n", want: ":3: unknown field"},
		{name: "duplicate", input: "status: active\nstatus: draft\n", want: ":3: duplicate field"},
		{name: "indent", input: "status: active\npaths:\n  - src/**\n   - lib/**\n", want: ":5: invalid indentation"},
		{name: "tab", input: "status: active\npaths:\n\t- src/**\n", want: ":4:"},
		{
			name:  "anchor",
			input: "status: active\npaths: &scope [src/**]\n",
			want:  ":3: paths: expected a string list",
		},
		{
			name:  "alias",
			input: "status: &state active\npaths: [*state]\n",
			want:  ":2: status: expected a simple scalar",
		},
		{
			name:  "explicit tag",
			input: "status: active\npaths: [!!str src/**]\n",
			want:  ":3: paths: expected a simple scalar",
		},
		{
			name:  "folded summary",
			input: "status: active\npaths: [src/**]\nsummary: >\n  description\n",
			want:  ":4: summary: expected a simple scalar",
		},
		{name: "empty list", input: "status: active\npaths: []\n", want: ":3: paths"},
		{name: "missing paths", input: "status: active\n", want: ":1: paths"},
		{name: "status", input: "status: open\npaths: [src/**]\n", want: ":2: status"},
		{name: "file escape", input: "status: active\npaths: ['src/../secret']\n", want: ":3: paths"},
		{name: "bad glob", input: "status: active\npaths: ['src/[oops']\n", want: ":3: paths"},
		{name: "nested list", input: "status: active\npaths: [[src/**]]\n", want: ":3: paths"},
		{name: "empty sha", input: "status: active\npaths: ['**']\nverified_at: ''\n", want: ":4: verified_at"},
		{name: "bad sha", input: "status: active\npaths: ['**']\nverified_at: dead\n", want: ":4: verified_at"},
		{name: "bad tag", input: "status: active\npaths: ['**']\ntags: [Unicode]\n", want: ":4: tags"},
		{name: "long summary", input: "status: active\npaths: ['**']\nsummary: " + strings.Repeat("文", 161) + "\n", want: ":4: summary"},
		{name: "multiline summary", input: "status: active\npaths: ['**']\nsummary: \"a\\nb\"\n", want: ":4: summary"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			input := tc.input
			if !strings.HasPrefix(input, "---") && tc.name != "no frontmatter" {
				input = "---\n" + input + "---\n"
			}
			_, err := Parse("rule.md", Rule, input, "git_tree")
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("Parse() = %v, want %q", err, tc.want)
			}
		})
	}
}

func TestPlainScalarsKeepTheirText(t *testing.T) {
	fields := "status: active\npaths: [src/**]\nverified_at: 0012345\ntags: [2026]\n"
	d, err := Parse("rule.md", Rule, "---\n"+fields+"---\n", "git_tree")
	if err != nil || d.VerifiedAt != "0012345" || !reflect.DeepEqual(d.Tags, []string{"2026"}) {
		t.Fatalf("Parse() = %+v, %v", d, err)
	}
}

func TestConfig(t *testing.T) {
	got, err := ParseConfig("config.yaml", "default_max_bytes: 2048\nignore_paths: [docs/**, '**/*_test.go']\n")
	if err != nil || got.MaxBytes != 2048 || !reflect.DeepEqual(got.IgnorePaths, []string{"docs/**", "**/*_test.go"}) {
		t.Fatalf("ParseConfig() = %+v, %v", got, err)
	}
	for _, input := range []string{
		"default_max_bytes: 1023",
		"default_max_bytes: 262145",
		"ignore_paths: [/etc/**]",
		"root: other",
		"default_max_bytes: 2048\n---\nignore_paths: [docs/**]",
	} {
		if _, err := ParseConfig("config.yaml", input); err == nil {
			t.Errorf("ParseConfig(%q) accepted invalid config", input)
		}
	}
}
