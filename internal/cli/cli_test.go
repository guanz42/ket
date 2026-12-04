package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"ket/internal/testgit"
	"ket/schemas/v2"
)

func run(t *testing.T, root string, want int, args ...string) (v2.Response, string) {
	t.Helper()
	var out, errOut bytes.Buffer
	args = append([]string{"--root", root}, args...)
	code := Run(t.Context(), args, strings.NewReader(""), &out, &errOut)
	if code != want {
		t.Fatalf("ket %v exit %d, want %d\n%s\n%s", args, code, want, out.String(), errOut.String())
	}
	if !slices.Contains(args, "--json") {
		return v2.Response{}, out.String()
	}
	contracts, err := v2.Compile()
	if err != nil {
		t.Fatal(err)
	}
	if err := contracts.Validate(v2.Envelope, out.Bytes()); err != nil {
		t.Fatalf("invalid CLI envelope: %v\n%s", err, out.String())
	}
	var result v2.Response
	if err := json.Unmarshal(out.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	return result, out.String()
}

func read(t *testing.T, root, path string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(root, path))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func commit(t *testing.T, root, message string) string {
	t.Helper()
	testgit.Run(t, root, "add", "-A")
	testgit.Run(t, root, "commit", "-qm", message)
	return testgit.Run(t, root, "rev-parse", "HEAD")
}

func editJSON(t *testing.T, root, name string, edit func(map[string]any)) {
	t.Helper()
	var value map[string]any
	if err := json.Unmarshal([]byte(read(t, root, name)), &value); err != nil {
		t.Fatal(err)
	}
	edit(value)
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	testgit.Write(t, root, name, string(data))
}

func expectDiagnostic(t *testing.T, result v2.Response, code string) {
	t.Helper()
	if !slices.ContainsFunc(result.Diagnostics, func(d v2.Diagnostic) bool { return d.Code == code }) {
		t.Fatalf("missing %s in %+v", code, result.Diagnostics)
	}
}

func resultField(t *testing.T, response v2.Response, key string, want any) {
	t.Helper()
	if got := response.Result[key]; got != want {
		t.Fatalf("%s = %v, want %v", key, got, want)
	}
}

func TestSetupTaskAndDiscovery(t *testing.T) {
	root := testgit.Init(t, "sha1")
	testgit.Write(t, root, "design/drafts/readme.txt", "existing data")
	testgit.Write(t, root, "design/skills/knowledge/SKILL.md", "# User's knowledge playbook\n")
	scope := filepath.Join(root, "design")

	r, _ := run(t, scope, 0, "doctor", "--json")
	resultField(t, r, "environment_state", "NOT_INITIALIZED")
	r, _ = run(t, scope, 0, "setup", "--yes", "--dry-run", "--json")
	resultField(t, r, "outcome", "planned")
	r, _ = run(t, scope, 2, "setup", "--json")
	expectDiagnostic(t, r, "KET_INPUT_REQUIRED")
	if _, err := os.Stat(filepath.Join(scope, configFile)); !os.IsNotExist(err) {
		t.Fatalf("preview or unauthorized setup wrote configuration: %v", err)
	}
	r, _ = run(t, scope, 0, "setup", "--yes", "--project-id", "design", "--json")
	resultField(t, r, "outcome", "created")
	resultField(t, r, "knowledge_prefix", "design")
	resultField(t, r, "head_revision", nil)
	r, _ = run(t, scope, 0, "setup", "--yes", "--json")
	resultField(t, r, "outcome", "already_configured")
	if read(t, scope, "skills/knowledge/SKILL.md") != "# User's knowledge playbook\n" {
		t.Fatal("setup overwrote existing skill")
	}

	t.Chdir(filepath.Join(scope, "drafts"))
	t.Setenv("KET_ROOT", scope)
	r, _ = run(t, scope, 0, "task", "init", "001-alpha", "--json", "--title", "Alpha")
	resultField(t, r, "head_revision", nil)
	record := r.Result["iteration"].(map[string]any)
	for _, field := range []string{"owner", "source", "knowledge_base_sha"} {
		if record[field] != nil {
			t.Fatalf("unexpected field inference: %v", record)
		}
	}
	var out, errOut bytes.Buffer
	t.Setenv("KET_ROOT", root)
	if err := os.Unsetenv("KET_ROOT"); err != nil {
		t.Fatal(err)
	}
	if code := Run(t.Context(), []string{"doctor", "--json"}, os.Stdin, &out, &errOut); code != 0 {
		t.Fatalf("ancestor discovery failed (%d): %s %s", code, &out, &errOut)
	}
	if !strings.Contains(out.String(), "CONFIG_WORKTREE_ONLY") {
		t.Fatalf("wrong state from subdirectory: %s", &out)
	}
	r, _ = run(t, scope, 1, "task", "init", "001-alpha", "--json")
	expectDiagnostic(t, r, "KET_TASK_EXISTS")
	_, text := run(t, scope, 2, "context", "--task", "001-alpha", "--format", "markdown")
	if !strings.Contains(text, "# 001-alpha") || !strings.Contains(text, "Content commit: unavailable") {
		t.Fatalf("missing unborn context provenance: %s", text)
	}
	run(t, scope, 0, "validate", "--json")
	commit(t, root, "setup project")
	r, _ = run(t, scope, 0, "doctor", "--json")
	resultField(t, r, "environment_state", "READY")
	resultField(t, r, "knowledge_readiness", "EMPTY")
}

func TestNumberedTaskSlugRequired(t *testing.T) {
	root := testgit.Init(t, "sha1")
	run(t, root, 0, "setup", "--yes")
	for _, args := range [][]string{
		{"task", "init", ""},
		{"task", "init", "sample"},
		{"task", "init", "000-sample"},
		{"task", "init", "1000-sample"},
		{"task", "status", "sample"},
		{"context", "--task", "sample"},
		{"validate", "--task", "sample"},
		{"question", "init", "--task", "sample"},
	} {
		response, _ := run(t, root, 2, append(args, "--json")...)
		expectDiagnostic(t, response, "KET_INPUT_REQUIRED")
	}
	run(t, root, 0, "task", "init", "999-sample")
	taskParent := filepath.Join(root, defaultKnowledgeDir, "iterations")
	if err := os.Rename(filepath.Join(taskParent, "999-sample"), filepath.Join(taskParent, "sample")); err != nil {
		t.Fatal(err)
	}
	response, _ := run(t, root, 1, "validate", "--json")
	expectDiagnostic(t, response, "KET_TASK_METADATA_INVALID")
}

func TestPinnedContextAndTrust(t *testing.T) {
	root := testgit.Init(t, "sha256")
	testgit.Run(t, root, "symbolic-ref", "HEAD", "refs/heads/main")
	run(t, root, 0, "setup", "--yes", "--json")
	run(t, root, 0, "task", "init", "002-first", "--json")
	run(t, root, 0, "task", "init", "003-other", "--json")
	ket := filepath.Join(root, defaultKnowledgeDir)
	const first = "iterations/002-first/"
	const rules = "references/pin/rules.md"
	const index = "references/pin/index.md"
	const adr = "decisions/ADR-001.md"
	editJSON(t, ket, first+taskMetadata, func(record map[string]any) {
		record["related_capabilities"] = []string{"pin"}
	})
	testgit.Write(t, ket, "iterations/003-other/00-index.md", "# OTHER DRAFT MUST NOT LEAK")
	testgit.Write(t, ket, index, "[Pinning rules][rules]\n\n[rules]: rules.md\n")
	testgit.Write(t, ket, rules, "FIXED ELIGIBLE BODY\n\nSource: git sha and path.\n")
	testgit.Write(t, ket, "references/pin/rules.meta.json",
		`{"schema_version":2,"document":"rules.md","capability":"pin","owners":["reviewer"],"status":"recorded","provenance":"written","sources":[{"type":"doc","ref":"SPEC-1"}]}`)
	testgit.Write(t, ket, adr, "ADR BODY\n")
	testgit.Write(t, ket, "decisions/ADR-001.meta.json",
		`{"schema_version":2,"decision_id":"ADR-001","document":"ADR-001.md","status":"accepted","decision_kind":"technical","provenance":"written","capabilities":["pin"],"contracts":[],"review_evidence":[{"system":"git-pr","reference":"PR-1"}],"supersedes":[]}`)
	baseline := commit(t, root, "recorded knowledge baseline")
	r, _ := run(t, root, 0, "doctor", "--json")
	resultField(t, r, "knowledge_readiness", "USABLE")
	testgit.Run(t, root, "switch", "-qc", "iterate")
	testgit.Write(t, ket, index, "[Pinning rules](rules.md)\n\nChanged index\n")
	head := commit(t, root, "change index after baseline")
	testgit.Write(t, ket, rules, "WORKTREE LONG-TERM BODY MUST NOT LEAK\n")
	testgit.Write(t, ket, first+taskIndex, "# FIRST WORKTREE TASK\n")
	testgit.Write(t, ket, "archive/history.md", "# ARCHIVE BODY MUST NOT LEAK\n")
	r, got := run(t, root, 0, "context", "--task", "002-first", "--json")
	resultField(t, r, "resolved_revision", head)
	resultField(t, r, "snapshot_consistency", "best_effort")
	found := map[string]string{}
	for _, s := range r.Result["items"].([]any) {
		item := s.(map[string]any)
		found[item["path"].(string)] = item["eligibility"].(string)
		if item["source_kind"] == "task_worktree" && (item["content_sha256"] == nil || item["revision"] != nil) {
			t.Fatalf("missing draft fingerprint: %s", got)
		}
		if item["governance_status"] != "UNVERIFIED" {
			t.Fatalf("incorrect governance proof: %s", got)
		}
	}
	if found[rules] != "AUTHORITATIVE" || found[adr] != "AUTHORITATIVE" {
		t.Fatalf("wrong trust classifications: %s", got)
	}
	_, markdown := run(t, root, 0, "context", "--task", "002-first", "--format", "markdown")
	for _, forbidden := range []string{"WORKTREE LONG-TERM BODY", "OTHER DRAFT", "ARCHIVE BODY"} {
		if strings.Contains(markdown, forbidden) {
			t.Fatalf("context exposed %q:\n%s", forbidden, markdown)
		}
	}
	if !strings.Contains(markdown, "ADR BODY") || !strings.Contains(markdown, "FIRST WORKTREE TASK") || !strings.Contains(markdown, "FIXED ELIGIBLE BODY") {
		t.Fatalf("missing allowed body: %s", markdown)
	}
	_, markdown = run(t, root, 0, "context", "--task", "002-first", "--knowledge-rev", baseline, "--format", "markdown")
	if !strings.Contains(markdown, "FIXED ELIGIBLE BODY") || strings.Contains(markdown, "FIRST WORKTREE TASK") {
		t.Fatalf("wrong historical selection: %s", markdown)
	}
	r, got = run(t, root, 0, "context", "--task", "002-first", "--knowledge-rev", baseline, "--json")
	resultField(t, r, "snapshot_consistency", "fixed_git_commits")
	_, repeated := run(t, root, 0, "context", "--task", "002-first", "--knowledge-rev", baseline, "--json")
	if got != repeated {
		t.Fatal("fixed context response changed for identical inputs")
	}
	r, _ = run(t, root, 0, "context", "--task", "002-first", "--knowledge-rev", baseline, "--include-worktree", "--json")
	resultField(t, r, "snapshot_consistency", "best_effort")
	run(t, root, 2, "context", "--task", "002-first", "--knowledge-rev", strings.Repeat("a", 64), "--json")
	testgit.Write(t, ket, "decisions/ADR-002.md", "Updated decision")
	testgit.Write(t, ket, "decisions/ADR-002.meta.json",
		`{"schema_version":2,"decision_id":"ADR-002","document":"ADR-002.md","status":"accepted","decision_kind":"technical","provenance":"written","capabilities":["pin"],"contracts":[],"review_evidence":[],"supersedes":["ADR-001"]}`)
	newer := commit(t, root, "supersede original decision")
	_, markdown = run(t, root, 0, "context", "--task", "002-first", "--knowledge-rev", newer, "--format", "markdown")
	if strings.Contains(markdown, "ADR BODY") || !strings.Contains(markdown, "Updated decision") {
		t.Fatalf("context did not use the superseding decision:\n%s", markdown)
	}
}

func TestScopeAndContextBudgets(t *testing.T) {
	root := testgit.Init(t, "sha1")
	run(t, root, 0, "setup", "--yes")
	run(t, root, 0, "task", "init", "004-sample")
	run(t, root, 0, "task", "init", "005-hidden")
	ket := filepath.Join(root, defaultKnowledgeDir)
	const sample = "iterations/004-sample/"
	const hidden = "iterations/005-hidden/"
	const docs = "references/selection/"
	editJSON(t, ket, sample+taskMetadata, func(r map[string]any) {
		r["related_capabilities"] = []string{"selection"}
		r["knowledge_refs"] = []string{"archive/old.md"}
	})
	testgit.Write(t, ket, "archive/old.md", "ARCHIVE BODY")
	testgit.Write(t, ket, hidden+taskIndex, "OTHER TASK BODY")
	testgit.Write(t, ket, docs+"index.md",
		"[oversize](oversize.md) [cycle](cycle.md) [other](../../iterations/005-hidden/00-index.md) "+
			"[secret](secrets/token.md) [external](https://example.com/review?token=do-not-store)")
	testgit.Write(t, ket, docs+"cycle.md", "[back](index.md)\n\n```\n[example](never-read.md)\n```")
	testgit.Write(t, ket, docs+"oversize.md", strings.Repeat("x", contextFileSize+1))
	testgit.Write(t, ket, docs+"secrets/token.md", "SECRET BODY")
	sha := commit(t, root, "scope fixture")
	r, raw := run(t, root, 1, "context", "--task", "004-sample", "--knowledge-rev", sha, "--include-worktree", "--json")
	for _, code := range []string{"KET_CONTEXT_SCOPE", "KET_CONTEXT_LIMIT", "KET_LINK_CYCLE"} {
		expectDiagnostic(t, r, code)
	}
	resultField(t, r, "discovery_status", "LIMITED")
	if !strings.Contains(raw, `"eligibility":"HISTORICAL"`) || strings.Contains(raw, "do-not-store") {
		t.Fatalf("unexpected historical or external reference metadata: %s", raw)
	}
	_, md := run(t, root, 1, "context", "--task", "004-sample", "--knowledge-rev", sha, "--include-worktree", "--format", "markdown", "--include-candidates")
	for _, forbidden := range []string{"OTHER TASK BODY", "SECRET BODY", "ARCHIVE BODY", strings.Repeat("x", 50)} {
		if strings.Contains(md, forbidden) {
			t.Fatalf("context breached bounds: %s", md)
		}
	}
	if len(md) > contextBodySize || !strings.Contains(md, "Known omissions: 1") {
		t.Fatalf("unexpected render budget: %d bytes\n%s", len(md), md)
	}
}

func TestValidationClosureAndSelectedTask(t *testing.T) {
	root := testgit.Init(t, "sha1")
	run(t, root, 0, "setup", "--yes")
	run(t, root, 0, "task", "init", "002-first")
	run(t, root, 0, "task", "init", "006-second")
	ket := filepath.Join(root, defaultKnowledgeDir)
	const first = "iterations/002-first/iteration.json"
	const second = "iterations/006-second/iteration.json"
	const knowledge = "references/closure/saved.md"
	testgit.Write(t, ket, "references/closure/index.md", "[Saved](saved.md)\n")
	testgit.Write(t, ket, knowledge, "A reusable invariant")
	sha := commit(t, root, "long-term knowledge")
	update := func(file, revision, name string) {
		editJSON(t, ket, file, func(r map[string]any) {
			r["status"] = "closed"
			r["closure"] = map[string]any{
				"disposition": "updated", "summary": "Saved the invariant",
				"knowledge_refs": []map[string]string{{"knowledge_revision": revision, "path": name}},
			}
		})
	}
	update(first, sha, knowledge)
	run(t, root, 0, "validate", "--task", "002-first", "--json")
	update(first, sha, "references/closure/missing.md")
	r, _ := run(t, root, 1, "validate", "--task", "002-first", "--json")
	expectDiagnostic(t, r, "KET_TASK_CLOSURE_INVALID")
	update(first, strings.Repeat("a", 40), knowledge)
	testgit.Write(t, ket, second, `{"schema_version":2,"schema_version":2}`)
	r, _ = run(t, root, 2, "validate", "--task", "002-first", "--json")
	expectDiagnostic(t, r, "KET_GIT_REV_UNAVAILABLE")
	expectDiagnostic(t, r, "KET_TASK_METADATA_INVALID")
	r, _ = run(t, root, 0, "validate", "--scope", "baseline", "--knowledge-rev", sha, "--json")
	resultField(t, r, "knowledge_revision", sha)
}

func TestMarkdownBudgetOmitsWholeDocuments(t *testing.T) {
	root := testgit.Init(t, "sha1")
	run(t, root, 0, "setup", "--yes")
	run(t, root, 0, "task", "init", "004-sample")
	ket := filepath.Join(root, defaultKnowledgeDir)
	testgit.Write(t, ket, "iterations/004-sample/01-first.md", "FIRST WHOLE DOCUMENT\n"+strings.Repeat("a", 160<<10))
	testgit.Write(t, ket, "iterations/004-sample/02-second.md", "SECOND WHOLE DOCUMENT\n"+strings.Repeat("b", 160<<10))
	commit(t, root, "create two large task documents")
	_, md := run(t, root, 0, "context", "--task", "004-sample", "--format", "markdown")
	if len(md) > contextBodySize || !strings.Contains(md, "FIRST WHOLE DOCUMENT") ||
		strings.Contains(md, "SECOND WHOLE DOCUMENT") || !strings.Contains(md, "Known omissions:") {
		t.Fatalf("unexpected Markdown selection (%d bytes)", len(md))
	}
}

func TestLinkedWorktreeAndUnsafePublication(t *testing.T) {
	root := testgit.Init(t, "sha1")
	testgit.Write(t, root, "README.md", "# Repo")
	commit(t, root, "initial")
	linked := filepath.Join(t.TempDir(), "linked")
	testgit.Run(t, root, "worktree", "add", "-qb", "pilot", linked)
	run(t, linked, 0, "setup", "--yes")
	run(t, linked, 0, "task", "init", "002-first", "--json")
	if _, err := os.Stat(filepath.Join(root, defaultKnowledgeDir, configFile)); !os.IsNotExist(err) {
		t.Fatalf("linked setup wrote to the primary worktree: %v", err)
	}
	taskDir := filepath.Join(defaultKnowledgeDir, "iterations")
	if err := os.Rename(filepath.Join(linked, taskDir), filepath.Join(linked, "saved")); err != nil {
		t.Fatal(err)
	}
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(linked, taskDir)); err != nil {
		t.Fatal(err)
	}
	r, _ := run(t, linked, 1, "task", "init", "007-outside", "--json")
	expectDiagnostic(t, r, "KET_PATH_UNSAFE")
	if _, err := os.Stat(filepath.Join(outside, "007-outside")); !os.IsNotExist(err) {
		t.Fatalf("wrote through directory symlink: %v", err)
	}
	run(t, filepath.Join(root, ".git", "objects"), 2, "setup", "--yes", "--json")
}

func TestContextWithholdsDraftWhenTaskIdentityDoesNotMatch(t *testing.T) {
	root := testgit.Init(t, "sha1")
	run(t, root, 0, "setup", "--yes")
	run(t, root, 0, "task", "init", "008-selected")
	ket := filepath.Join(root, defaultKnowledgeDir)
	const taskDir = "iterations/008-selected/"
	testgit.Write(t, ket, taskDir+taskIndex, "# SELECTED FIXED TASK")
	commit(t, root, "establish selected task")
	editJSON(t, ket, taskDir+taskMetadata, func(record map[string]any) {
		record["task_slug"] = "003-other"
	})
	testgit.Write(t, ket, taskDir+taskIndex, "# OTHER TASK DRAFT")
	testgit.Write(t, ket, taskDir+"notes.md", "# OTHER TASK NOTES")

	_, md := run(t, root, 1, "context", "--task", "008-selected", "--format", "markdown")
	if !strings.Contains(md, "SELECTED FIXED TASK") || strings.Contains(md, "OTHER TASK") {
		t.Fatalf("context mixed an unverified draft with the selected task:\n%s", md)
	}
}

func TestSetupRejectsConflictingGeneratedNavigation(t *testing.T) {
	root := testgit.Init(t, "sha1")
	run(t, root, 0, "setup", "--yes", "--project-id", "original")
	ket := filepath.Join(root, defaultKnowledgeDir)
	original := read(t, ket, "README.md")
	if err := os.Remove(filepath.Join(ket, configFile)); err != nil {
		t.Fatal(err)
	}

	result, _ := run(t, root, 1, "setup", "--yes", "--project-id", "different", "--json")
	expectDiagnostic(t, result, "KET_SETUP_CONFLICT")
	if _, err := os.Stat(filepath.Join(ket, configFile)); !os.IsNotExist(err) {
		t.Fatalf("setup persisted a conflicting configuration: %v", err)
	}
	if got := read(t, ket, "README.md"); got != original {
		t.Fatal("setup rewrote the existing navigation file")
	}
	run(t, root, 0, "setup", "--yes", "--project-id", "original")
}

func TestValidationRejectsKnowledgeReferencesOutsideContextScope(t *testing.T) {
	root := testgit.Init(t, "sha1")
	run(t, root, 0, "setup", "--yes")
	run(t, root, 0, "task", "init", "008-selected")
	ket := filepath.Join(root, defaultKnowledgeDir)
	testgit.Write(t, ket, "notes.md", "# Project")
	editJSON(t, ket, "iterations/008-selected/iteration.json", func(record map[string]any) {
		record["knowledge_refs"] = []string{"notes.md"}
	})
	r, _ := run(t, root, 1, "validate", "--task", "008-selected", "--json")
	expectDiagnostic(t, r, "KET_CONTEXT_SCOPE")
}
