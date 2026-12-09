package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"

	"ket/internal/doc"
	"ket/internal/testgit"
)

func invoke(t *testing.T, root string, code int, args ...string) string {
	t.Helper()
	var stdout, stderr bytes.Buffer
	args = append([]string{"--root", root}, args...)
	if got := Run(
		t.Context(),
		args,
		nil,
		&stdout,
		&stderr,
	); got != code {
		t.Fatalf("ket %v = %d, want %d\nstdout: %s\nstderr: %s", args, got, code, &stdout, &stderr)
	}
	return stdout.String()
}

func decode[T any](t *testing.T, output string) T {
	t.Helper()
	var result T
	if err := json.Unmarshal([]byte(output), &result); err != nil {
		t.Fatalf("decode %s: %v", output, err)
	}
	return result
}

func commit(t *testing.T, root string) string {
	t.Helper()
	testgit.Run(t, root, "add", "-A")
	testgit.Run(t, root, "commit", "--quiet", "-m", "fixture")
	return testgit.Run(t, root, "rev-parse", "HEAD")
}

func writeDoc(t *testing.T, root, name, fields, body string) {
	t.Helper()
	testgit.Write(
		t,
		root,
		".ket/"+name,
		"---\n"+fields+"\n---\n"+body+"\n",
	)
}

func TestInitAndAdd(t *testing.T) {
	root := testgit.Init(t, "sha1")
	initial := decode[initResult](t, invoke(t, root, 0, "init", "--json"))
	const example = ".ket/rules/00-global-conventions.md"
	if initial.Created != example {
		t.Fatalf("init result = %+v", initial)
	}
	testgit.Write(t, root, example, "custom document\n")
	invoke(t, root, 0, "init", "--force")
	body, err := os.ReadFile(filepath.Join(root, example))
	if err != nil || string(body) != "custom document\n" {
		t.Fatalf("init changed existing file: %q, %v", body, err)
	}
	if err := os.Remove(filepath.Join(root, example)); err != nil {
		t.Fatal(err)
	}

	created := decode[doc.Doc](t, invoke(t, root, 0, "add", "rule", "explicit", "--draft", "--summary", "中文摘要", "--json"))
	data, err := os.ReadFile(filepath.Join(root, created.Path))
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := doc.Parse(created.Path, doc.Rule, string(data), "worktree")
	if err != nil || parsed.Status != "draft" || parsed.Summary != "中文摘要" || !reflect.DeepEqual(parsed.Paths, []string{"**"}) {
		t.Fatalf("created document = %+v, %v", parsed, err)
	}
	invoke(t, root, 2, "add", "rule", "explicit")
	invoke(t, root, 2, "add", "rule", "outside", "--paths", "../**")
	invoke(t, root, 2, "add", "rule", "../../outside")
	const nestedPath = ".ket/rules/engine/state-atomicity.md"
	if nested := invoke(t, root, 0, "add", "rule", "engine/state-atomicity"); nested != nestedPath+"\n" {
		t.Fatalf("nested rule = %q", nested)
	}
	if _, err := os.Stat(filepath.Join(root, nestedPath)); err != nil {
		t.Fatal(err)
	}
	invoke(t, root, 2, "add", "rule", "engine/state-atomicity")
	invoke(t, root, 2, "add", "rule", "engine/state/deep")
	invoke(t, root, 2, "add", "adr", "engine/nested")
	invoke(t, root, 2, "add", "q", "engine/nested")
	if got := invoke(t, root, 0, "add", "adr", "first"); got != ".ket/decisions/001-first.md\n" {
		t.Fatalf("first ADR = %q", got)
	}
	writeDoc(t, root, "decisions/009.md", "status: superseded\npaths: ['**']", "Old decision")
	if got := invoke(t, root, 0, "add", "adr", "new", "--paths=src/**"); got != ".ket/decisions/010-new.md\n" {
		t.Fatalf("second ADR = %q", got)
	}
	invoke(t, root, 2, "add", "adr", "new")
	q := decode[doc.Doc](t, invoke(t, root, 0, "--json", "add", "q", "resolve"))
	if q.Path != ".ket/questions/Q-001-resolve.md" || q.Status != "open" {
		t.Fatalf("question = %+v", q)
	}
	invoke(t, root, 2, "add", "q", "resolve")
	invoke(t, root, 0, "check")
	invoke(t, root, 1, "check", "--strict")
	if status := testgit.Run(t, root, "status", "--short"); status != "?? .ket/" {
		t.Fatalf("the CLI staged files: %q", status)
	}
}

func TestConcurrentNumbering(t *testing.T) {
	root := testgit.Init(t, "sha1")
	invoke(t, root, 0, "init")
	var writers sync.WaitGroup
	for _, slug := range []string{"one", "two", "duplicate", "duplicate"} {
		writers.Go(func() {
			var stdout, stderr bytes.Buffer
			args := []string{"--root", root, "add", "adr", slug}
			code := Run(t.Context(), args, nil, &stdout, &stderr)
			if code != 0 && !(slug == "duplicate" && code == 2 && strings.Contains(stderr.String(), "already exists")) {
				t.Errorf("ket add %s = %d: %s", slug, code, &stderr)
			}
		})
	}
	writers.Wait()
	listed := decode[struct {
		Docs []listedDoc
	}](t, invoke(t, root, 0, "ls", "--status", "active", "--json"))
	if len(listed.Docs) != 3 {
		t.Fatalf("expected three distinct ADRs, got %+v", listed.Docs)
	}
	invoke(t, root, 0, "check")
}

func TestContextModesAndAuthority(t *testing.T) {
	root := testgit.Init(t, "sha1")
	writeDoc(t, root, "rules/z-specific.md", "status: active\npaths: [src/original.go]", "PINNED_SPECIFIC")
	writeDoc(t, root, "rules/a-global.md", "status: active\npaths: ['**']", "PINNED_GLOBAL")
	writeDoc(t, root, "rules/archived.md", "status: archived\npaths: ['**']", "ARCHIVED")
	writeDoc(t, root, "rules/draft.md", "status: draft\npaths: ['**']", "COMMITTED_DRAFT")
	writeDoc(t, root, "decisions/001-src.md", "status: active\npaths: [src/**]", "PINNED_ADR")
	writeDoc(t, root, "questions/Q-001-open.md", "status: open\npaths: [src/**]", "PINNED_QUESTION")
	writeDoc(t, root, "questions/Q-002-resolved.md", "status: resolved", "RESOLVED")
	testgit.Write(t, root, "src/original.go", "original")
	base := commit(t, root)
	testgit.Run(t, root, "mv", "src/original.go", "src/renamed.go")
	writeDoc(t, root, "rules/late.md", "status: active\npaths: [src/**]", "LATER_COMMIT")
	head := commit(t, root)
	writeDoc(t, root, "rules/a-global.md", "status: active\npaths: ['**']", "MODIFIED_GLOBAL")
	writeDoc(t, root, "questions/Q-003-new.md", "status: open", "UNCOMMITTED_QUESTION")
	testgit.Write(t, root, "src/index.go", "staged")
	testgit.Run(t, root, "add", "src/index.go")
	testgit.Write(t, root, "src/untracked.go", "untracked")

	rangeResult := decode[contextResult](t, invoke(t, root, 0, "context", "--base", base, "--head", head, "--json"))
	if rangeResult.KnowledgeRev != head ||
		!reflect.DeepEqual(rangeResult.TargetFiles, []string{".ket/rules/late.md", "src/original.go", "src/renamed.go"}) {
		t.Fatalf("commit range = %+v", rangeResult)
	}
	order := []string{"PINNED_SPECIFIC", "PINNED_GLOBAL", "PINNED_ADR", "OPEN_QUESTIONS", "PINNED_QUESTION"}
	last := -1
	for _, marker := range order {
		next := strings.Index(rangeResult.Markdown, marker)
		if next <= last {
			t.Fatalf("marker %s out of order in:\n%s", marker, rangeResult.Markdown)
		}
		last = next
	}
	for _, excluded := range []string{"MODIFIED_GLOBAL", "COMMITTED_DRAFT", "UNCOMMITTED_QUESTION", "ARCHIVED", "RESOLVED"} {
		if strings.Contains(rangeResult.Markdown, excluded) {
			t.Fatalf("ineligible %s leaked:\n%s", excluded, rangeResult.Markdown)
		}
	}

	working := decode[contextResult](t, invoke(t, root, 0, "context", "--worktree", "--json"))
	for _, name := range []string{"src/index.go", "src/untracked.go", ".ket/rules/a-global.md"} {
		if !strings.Contains("\n"+strings.Join(working.TargetFiles, "\n")+"\n", "\n"+name+"\n") {
			t.Fatalf("worktree missing %q: %v", name, working.TargetFiles)
		}
	}
	withDrafts := decode[contextResult](t, invoke(t, root, 0,
		"context", "--files", "src/renamed.go,src/renamed.go", "--rev", base, "--include-drafts", "--json"))
	before, after, found := strings.Cut(withDrafts.Markdown, "## DRAFT")
	if !found || !strings.Contains(before, "PINNED_GLOBAL") ||
		!strings.Contains(after, "MODIFIED_GLOBAL") || !strings.Contains(after, "(worktree)") ||
		!strings.Contains(after, "COMMITTED_DRAFT") || !strings.Contains(after, "UNCOMMITTED_QUESTION") ||
		strings.Contains(before, "MODIFIED_GLOBAL") || strings.Contains(withDrafts.Markdown, "LATER_COMMIT") ||
		len(withDrafts.OpenQuestions) != 1 ||
		!reflect.DeepEqual(withDrafts.TargetFiles, []string{"src/renamed.go"}) {
		t.Fatalf("draft isolation = %+v", withDrafts)
	}
	sources := []string{}
	for _, d := range withDrafts.MatchedDocs {
		if d.Path == ".ket/rules/a-global.md" {
			sources = append(sources, d.Source)
		}
	}
	if !reflect.DeepEqual(sources, []string{"git_tree", "worktree"}) {
		t.Fatalf("global rule sources = %v", sources)
	}
	global := invoke(t, root, 0, "context", "--files", "**")
	if !strings.Contains(global, "PINNED_GLOBAL") || strings.Contains(global, "PINNED_SPECIFIC") {
		t.Fatalf("global selector:\n%s", global)
	}
	invoke(t, root, 2, "context", "--worktree", "--files", "**")
	invoke(t, root, 2, "context", "--head", head, "--files", "**")
	invoke(t, root, 2, "context", "--files", "../secret")
	invoke(t, root, 2, "context", "--files", "**", "--rev", "missing")
}

func TestContextByteBudget(t *testing.T) {
	root := testgit.Init(t, "sha1")
	writeDoc(t, root, "rules/oversized.md",
		"status: active\npaths: [src/main.go]\nsummary: 过大的规则", strings.Repeat("文", 1100))
	writeDoc(t, root, "rules/global.md", "status: active\npaths: ['**']", "SMALL_BODY")
	testgit.Write(t, root, ".ket/config.yaml", "default_max_bytes: 1024\n")
	commit(t, root)
	result := decode[contextResult](t, invoke(t, root, 0, "context", "--files", "src/main.go", "--json"))
	if len(result.Markdown) > 1024 || !strings.Contains(result.Markdown, "SMALL_BODY") ||
		!strings.Contains(result.Markdown, "Omitted (budget)") ||
		!strings.Contains(result.Markdown, "过大的规则") || len(result.OmittedDocs) != 1 ||
		result.OmittedDocs[0].Path != ".ket/rules/oversized.md" || len(result.MatchedDocs) != 2 {
		t.Fatalf("budget result = %+v", result)
	}
	text := invoke(t, root, 0, "context", "--files", "src/main.go", "--max-bytes", "1024")
	if text != result.Markdown {
		t.Fatalf("text and JSON Markdown differ")
	}
	invoke(t, root, 2, "context", "--files", "**", "--max-bytes", "0")
}

func TestCheckAndList(t *testing.T) {
	root := testgit.Init(t, "sha1")
	testgit.Write(t, root, "src/main.go", "original")
	base := commit(t, root)
	writeDoc(t, root, "rules/src.md",
		"status: active\npaths: [src/**]\ntags: [core]\nverified_at: "+base[:10], "Rule")
	writeDoc(t, root, "decisions/001-docs.md", "status: active\npaths: [docs/**]\nverified_at: "+base, "Decision")
	testgit.Write(t, root, ".ket/config.yaml", "ignore_paths: [docs/**, .ket/**]\n")
	rulesRev := commit(t, root)
	testgit.Write(t, root, "src/main.go", "updated")
	head := commit(t, root)
	result := decode[checkResult](t, invoke(t, root, 0, "check", "--json"))
	if len(result.StaleDocs) != 1 || result.StaleDocs[0].Path != ".ket/rules/src.md" {
		t.Fatalf("check staleness = %+v", result)
	}
	beforeChange := decode[checkResult](t, invoke(t, root, 0, "check", "--rev", rulesRev, "--strict", "--json"))
	if beforeChange.KnowledgeRev != rulesRev || len(beforeChange.StaleDocs) != 0 {
		t.Fatalf("check before the code change = %+v", beforeChange)
	}
	staleContext := decode[contextResult](t, invoke(t, root, 0, "context", "--files=src/main.go", "--json"))
	if len(staleContext.StaleDocs) != 1 {
		t.Fatalf("context staleness = %+v", staleContext)
	}
	invoke(t, root, 1, "check", "--strict")
	listed := invoke(t, root, 0, "ls", "--status=active", "--tag=core", "--stale")
	if !strings.Contains(listed, "rules/src.md") || !strings.Contains(listed, "(stale)") || strings.Contains(listed, "001-docs") {
		t.Fatalf("ls = %q", listed)
	}

	testgit.Write(t, root, "src/extra.go", "working")
	testgit.Write(t, root, "docs/guide.md", "ignored")
	testgit.Write(t, root, "extra.txt", "unmapped")
	writeDoc(t, root, "questions/Q-001-open.md", "status: open\npaths: [src/**]", "Question")
	impact := decode[checkResult](t, invoke(t, root, 0, "check", "--worktree", "--json"))
	if !reflect.DeepEqual(impact.UnmappedFiles, []string{"extra.txt"}) ||
		len(impact.OpenQuestions) != 1 || len(impact.AffectedDocs) != 2 {
		t.Fatalf("check impact = %+v", impact)
	}
	writeDoc(t, root, "rules/src.md", "status: active\npaths: [src/**]\nverified_at: "+head, "Reverified in worktree")
	fixed := decode[checkResult](t, invoke(t, root, 0, "check",
		"--base", base, "--head", head, "--rev", head, "--json"))
	if fixed.KnowledgeRev != head || len(fixed.AffectedDocs) != 1 ||
		len(fixed.StaleDocs) != 1 || fixed.StaleDocs[0].Source != "git_tree" {
		t.Fatalf("check with revisions = %+v", fixed)
	}
	writeDoc(t, root, "decisions/001-duplicate.md", "status: active\npaths: [docs/**]", "Duplicate")
	writeDoc(t, root, "rules/typo.md", "status: active\npath: [src/**]", "Invalid")
	bad := decode[checkResult](t, invoke(t, root, 1, "check", "--json"))
	errors := strings.Join(bad.Errors, "\n")
	if !strings.Contains(errors, ":3: unknown") || !strings.Contains(errors, "duplicate number") {
		t.Fatalf("check structural errors = %+v", bad)
	}
}

func TestWorktreeBoundaries(t *testing.T) {
	root := testgit.Init(t, "sha1")
	external := t.TempDir()
	testgit.Write(t, external, "outside.md", "external content")
	knowledge := filepath.Join(root, ".ket")
	if err := os.Symlink(external, knowledge); err != nil {
		t.Fatal(err)
	}
	invoke(t, root, 2, "init")
	invoke(t, root, 2, "add", "rule", "outside")
	invoke(t, root, 2, "check")
	if err := os.Remove(knowledge); err != nil {
		t.Fatal(err)
	}
	invoke(t, root, 0, "init")
	module := filepath.Join(knowledge, "rules", "module")
	if err := os.Symlink(external, module); err != nil {
		t.Fatal(err)
	}
	invoke(t, root, 2, "add", "rule", "module/outside")
	if err := os.Remove(module); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(external, "outside.md"), filepath.Join(knowledge, "rules", "link.md")); err != nil {
		t.Fatal(err)
	}
	invoke(t, root, 1, "check")
	commit(t, root)
	invoke(t, root, 2, "context", "--files=**")
}

func TestRootAndHelp(t *testing.T) {
	root := testgit.Init(t, "sha1")
	t.Setenv("KET_ROOT", root)
	var stdout, stderr bytes.Buffer
	code := Run(t.Context(), []string{"init"}, nil, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("KET_ROOT init = %d: %s", code, &stderr)
	}
	if _, err := os.Stat(filepath.Join(root, ".ket", "rules")); err != nil {
		t.Fatal(err)
	}
	if got := invoke(t, root, 0, "--version"); got != "ket 0.3.0\n" {
		t.Fatalf("--version = %q", got)
	}
	if got := invoke(t, root, 0, "context", "--help"); !strings.Contains(got, "--include-drafts") {
		t.Fatalf("context --help = %q", got)
	}
	invoke(t, root, 2, "doctor")
}
