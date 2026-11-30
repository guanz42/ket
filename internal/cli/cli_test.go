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
	"ket/schemas/v1"
)

func run(t *testing.T, root string, want int, args ...string) (v1.Response, string) {
	t.Helper()
	var out, errOut bytes.Buffer
	args = append([]string{"--root", root}, args...)
	code := Run(t.Context(), args, strings.NewReader(""), &out, &errOut)
	if code != want {
		t.Fatalf("ket %v exit %d, want %d\n%s\n%s", args, code, want, out.String(), errOut.String())
	}
	if !slices.Contains(args, "--json") {
		return v1.Response{}, out.String()
	}
	contracts, err := v1.Compile()
	if err != nil {
		t.Fatal(err)
	}
	if err := contracts.Validate(v1.Envelope, out.Bytes()); err != nil {
		t.Fatalf("invalid CLI envelope: %v\n%s", err, out.String())
	}
	var result v1.Response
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

func expectDiagnostic(t *testing.T, result v1.Response, code string) {
	t.Helper()
	if !slices.ContainsFunc(result.Diagnostics, func(d v1.Diagnostic) bool { return d.Code == code }) {
		t.Fatalf("missing %s in %+v", code, result.Diagnostics)
	}
}

func resultField(t *testing.T, response v1.Response, key string, want any) {
	t.Helper()
	if got := response.Result[key]; got != want {
		t.Fatalf("%s = %v, want %v", key, got, want)
	}
}

func TestSetupTaskAndDiscovery(t *testing.T) {
	root := testgit.Init(t, "sha1")
	testgit.Write(t, root, "design/drafts/readme.txt", "existing data")
	testgit.Write(t, root, "design/knowledge/SKILL.md", "# User's knowledge playbook\n")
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
	if read(t, scope, "knowledge/SKILL.md") != "# User's knowledge playbook\n" {
		t.Fatal("setup overwrote existing skill")
	}

	t.Chdir(filepath.Join(scope, "drafts"))
	t.Setenv("KET_ROOT", scope)
	r, _ = run(t, scope, 0, "task", "init", "alpha", "--json", "--title", "Alpha")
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
	r, _ = run(t, scope, 1, "task", "init", "alpha", "--json")
	expectDiagnostic(t, r, "KET_TASK_EXISTS")
	_, text := run(t, scope, 2, "context", "--task", "alpha", "--format", "markdown")
	if !strings.Contains(text, "# alpha") || !strings.Contains(text, "Content commit: unavailable") {
		t.Fatalf("missing unborn context provenance: %s", text)
	}
	run(t, scope, 0, "validate", "--json")
	commit(t, root, "setup project")
	r, _ = run(t, scope, 0, "doctor", "--json")
	resultField(t, r, "environment_state", "READY")
	resultField(t, r, "knowledge_readiness", "EMPTY")
}

func TestPinnedContextAndTrust(t *testing.T) {
	root := testgit.Init(t, "sha256")
	testgit.Run(t, root, "symbolic-ref", "HEAD", "refs/heads/main")
	run(t, root, 0, "setup", "--yes", "--json")
	editJSON(t, root, configFile, func(c map[string]any) {
		c["policy"].(map[string]any)["public_ref"] = "refs/heads/main"
	})
	run(t, root, 0, "task", "init", "first", "--json")
	run(t, root, 0, "task", "init", "other", "--json")
	const first = "knowledge/iterations/first/"
	const rules = "knowledge/references/pin/rules.md"
	const index = "knowledge/references/pin/index.md"
	const adr = "knowledge/decisions/ADR-001.md"
	editJSON(t, root, first+taskMetadata, func(record map[string]any) {
		record["related_capabilities"] = []string{"pin"}
	})
	testgit.Write(t, root, "knowledge/iterations/other/00-index.md", "# OTHER DRAFT MUST NOT LEAK")
	testgit.Write(t, root, index, "[Pinning rules][rules]\n\n[rules]: rules.md\n")
	testgit.Write(t, root, rules, "FIXED ELIGIBLE BODY\n\nSource: git sha and path.\n")
	testgit.Write(t, root, adr, "ADR BODY\n")
	testgit.Write(t, root, "knowledge/decisions/ADR-001.meta.json",
		`{"schema_version":1,"decision_id":"ADR-001","document":"ADR-001.md","status":"accepted","capabilities":["pin"],"contracts":[],"review_evidence":[{"system":"git-pr","reference":"PR-1"}],"supersedes":[]}`)
	anchor := commit(t, root, "reviewed local baseline")
	r, _ := run(t, root, 0, "doctor", "--json")
	resultField(t, r, "knowledge_readiness", "USABLE")
	resultField(t, r, "public_revision", anchor)
	testgit.Run(t, root, "switch", "-qc", "iterate")
	testgit.Write(t, root, index, "[Pinning rules](rules.md)\n\nChanged index\n")
	head := commit(t, root, "change index outside public anchor")
	testgit.Write(t, root, rules, "WORKTREE LONG-TERM BODY MUST NOT LEAK\n")
	testgit.Write(t, root, first+taskIndex, "# FIRST WORKTREE TASK\n")
	testgit.Write(t, root, "knowledge/archive/history.md", "# ARCHIVE BODY MUST NOT LEAK\n")
	r, got := run(t, root, 0, "context", "--task", "first", "--json")
	resultField(t, r, "content_revision", head)
	resultField(t, r, "public_revision", anchor)
	resultField(t, r, "snapshot_consistency", "best_effort")
	found := map[string]string{}
	for _, s := range r.Result["items"].([]any) {
		item := s.(map[string]any)
		found[item["path"].(string)] = item["public_eligibility"].(string)
		if item["source_kind"] == "task_worktree" && (item["content_sha256"] == nil || item["revision"] != nil) {
			t.Fatalf("missing draft fingerprint: %s", got)
		}
		if item["governance_status"] != "UNVERIFIED" {
			t.Fatalf("incorrect governance proof: %s", got)
		}
	}
	if found[rules] != "CANDIDATE" || found[adr] != "PUBLIC_ELIGIBLE" {
		t.Fatalf("wrong trust classifications: %s", got)
	}
	_, markdown := run(t, root, 0, "context", "--task", "first", "--format", "markdown")
	for _, forbidden := range []string{"FIXED ELIGIBLE BODY", "WORKTREE LONG-TERM BODY", "OTHER DRAFT", "ARCHIVE BODY"} {
		if strings.Contains(markdown, forbidden) {
			t.Fatalf("context exposed %q:\n%s", forbidden, markdown)
		}
	}
	if !strings.Contains(markdown, "ADR BODY") || !strings.Contains(markdown, "FIRST WORKTREE TASK") {
		t.Fatalf("missing allowed body: %s", markdown)
	}
	_, markdown = run(t, root, 0, "context", "--task", "first", "--format", "markdown", "--include-candidates")
	if !strings.Contains(markdown, "FIXED ELIGIBLE BODY") || strings.Contains(markdown, "WORKTREE LONG-TERM BODY") {
		t.Fatalf("wrong candidate bytes: %s", markdown)
	}
	_, markdown = run(t, root, 0, "context", "--task", "first", "--knowledge-rev", anchor, "--public-rev", anchor, "--format", "markdown")
	if !strings.Contains(markdown, "FIXED ELIGIBLE BODY") || strings.Contains(markdown, "FIRST WORKTREE TASK") {
		t.Fatalf("wrong historical selection: %s", markdown)
	}
	r, got = run(t, root, 0, "context", "--task", "first", "--knowledge-rev", anchor, "--json")
	resultField(t, r, "snapshot_consistency", "fixed_git_commits")
	resultField(t, r, "public_revision", nil)
	_, repeated := run(t, root, 0, "context", "--task", "first", "--knowledge-rev", anchor, "--json")
	if got != repeated {
		t.Fatal("fixed context response changed for identical inputs")
	}
	r, _ = run(t, root, 0, "context", "--task", "first", "--knowledge-rev", anchor, "--include-worktree", "--json")
	resultField(t, r, "snapshot_consistency", "best_effort")
	run(t, root, 2, "context", "--task", "first", "--knowledge-rev", strings.Repeat("a", 64), "--json")
	run(t, root, 2, "context", "--task", "first", "--public-rev", strings.Repeat("a", 64), "--json")
	testgit.Write(t, root, "knowledge/decisions/ADR-002.md", "Updated decision")
	testgit.Write(t, root, "knowledge/decisions/ADR-002.meta.json",
		`{"schema_version":1,"decision_id":"ADR-002","document":"ADR-002.md","status":"accepted","capabilities":["pin"],"contracts":[],"review_evidence":[],"supersedes":["ADR-001"]}`)
	newer := commit(t, root, "supersede original decision")
	_, markdown = run(t, root, 0, "context", "--task", "first", "--knowledge-rev", anchor,
		"--public-rev", newer, "--format", "markdown")
	if strings.Contains(markdown, "ADR BODY") || strings.Contains(markdown, "Updated decision") {
		t.Fatalf("context replaced or promoted a historical decision:\n%s", markdown)
	}
}

func TestScopeAndContextBudgets(t *testing.T) {
	root := testgit.Init(t, "sha1")
	run(t, root, 0, "setup", "--yes")
	run(t, root, 0, "task", "init", "sample")
	run(t, root, 0, "task", "init", "hidden")
	const sample = "knowledge/iterations/sample/"
	const hidden = "knowledge/iterations/hidden/"
	const docs = "knowledge/references/selection/"
	editJSON(t, root, sample+taskMetadata, func(r map[string]any) {
		r["related_capabilities"] = []string{"selection"}
		r["knowledge_refs"] = []string{"knowledge/archive/old.md"}
	})
	testgit.Write(t, root, "knowledge/archive/old.md", "ARCHIVE BODY")
	testgit.Write(t, root, hidden+taskIndex, "OTHER TASK BODY")
	testgit.Write(t, root, docs+"index.md",
		"[oversize](oversize.md) [cycle](cycle.md) [other](../../iterations/hidden/00-index.md) "+
			"[secret](secrets/token.md) [external](https://example.com/review?token=do-not-store)")
	testgit.Write(t, root, docs+"cycle.md", "[back](index.md)\n\n```\n[example](never-read.md)\n```")
	testgit.Write(t, root, docs+"oversize.md", strings.Repeat("x", contextFileSize+1))
	testgit.Write(t, root, docs+"secrets/token.md", "SECRET BODY")
	sha := commit(t, root, "scope fixture")
	r, raw := run(t, root, 1, "context", "--task", "sample", "--public-rev", sha, "--json")
	for _, code := range []string{"KET_CONTEXT_SCOPE", "KET_CONTEXT_LIMIT", "KET_LINK_CYCLE"} {
		expectDiagnostic(t, r, code)
	}
	resultField(t, r, "discovery_status", "LIMITED")
	if !strings.Contains(raw, `"public_eligibility":"HISTORICAL"`) || strings.Contains(raw, "do-not-store") {
		t.Fatalf("unexpected historical or external reference metadata: %s", raw)
	}
	_, md := run(t, root, 1, "context", "--task", "sample", "--public-rev", sha, "--format", "markdown", "--include-candidates")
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
	run(t, root, 0, "task", "init", "first")
	run(t, root, 0, "task", "init", "second")
	const first = "knowledge/iterations/first/iteration.json"
	const second = "knowledge/iterations/second/iteration.json"
	const knowledge = "knowledge/references/closure/saved.md"
	testgit.Write(t, root, "knowledge/references/closure/index.md", "[Saved](saved.md)\n")
	testgit.Write(t, root, knowledge, "A reusable invariant")
	sha := commit(t, root, "long-term knowledge")
	update := func(file, revision, name string) {
		editJSON(t, root, file, func(r map[string]any) {
			r["status"] = "closed"
			r["closure"] = map[string]any{
				"disposition": "updated", "summary": "Saved the invariant",
				"knowledge_refs": []map[string]string{{"knowledge_revision": revision, "path": name}},
			}
		})
	}
	update(first, sha, knowledge)
	run(t, root, 0, "validate", "--task", "first", "--json")
	update(first, sha, "knowledge/references/closure/missing.md")
	r, _ := run(t, root, 1, "validate", "--task", "first", "--json")
	expectDiagnostic(t, r, "KET_TASK_CLOSURE_INVALID")
	update(first, strings.Repeat("a", 40), knowledge)
	testgit.Write(t, root, second, `{"schema_version":1,"schema_version":1}`)
	r, _ = run(t, root, 2, "validate", "--task", "first", "--json")
	expectDiagnostic(t, r, "KET_GIT_REV_UNAVAILABLE")
	expectDiagnostic(t, r, "KET_TASK_METADATA_INVALID")
	r, _ = run(t, root, 0, "validate", "--scope", "baseline", "--knowledge-rev", sha, "--json")
	resultField(t, r, "knowledge_revision", sha)
}

func TestMarkdownBudgetOmitsWholeDocuments(t *testing.T) {
	root := testgit.Init(t, "sha1")
	run(t, root, 0, "setup", "--yes")
	run(t, root, 0, "task", "init", "sample")
	testgit.Write(t, root, "knowledge/iterations/sample/01-first.md", "FIRST WHOLE DOCUMENT\n"+strings.Repeat("a", 160<<10))
	testgit.Write(t, root, "knowledge/iterations/sample/02-second.md", "SECOND WHOLE DOCUMENT\n"+strings.Repeat("b", 160<<10))
	commit(t, root, "create two large task documents")
	_, md := run(t, root, 0, "context", "--task", "sample", "--format", "markdown")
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
	run(t, linked, 0, "task", "init", "first", "--json")
	if _, err := os.Stat(filepath.Join(root, configFile)); !os.IsNotExist(err) {
		t.Fatalf("linked setup wrote to the primary worktree: %v", err)
	}
	const taskDir = "knowledge/iterations"
	if err := os.Rename(filepath.Join(linked, taskDir), filepath.Join(linked, "saved")); err != nil {
		t.Fatal(err)
	}
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(linked, taskDir)); err != nil {
		t.Fatal(err)
	}
	r, _ := run(t, linked, 1, "task", "init", "outside", "--json")
	expectDiagnostic(t, r, "KET_PATH_UNSAFE")
	if _, err := os.Stat(filepath.Join(outside, "outside")); !os.IsNotExist(err) {
		t.Fatalf("wrote through directory symlink: %v", err)
	}
	run(t, filepath.Join(root, ".git", "objects"), 2, "setup", "--yes", "--json")
}

func TestContextWithholdsDraftWhenTaskIdentityDoesNotMatch(t *testing.T) {
	root := testgit.Init(t, "sha1")
	run(t, root, 0, "setup", "--yes")
	run(t, root, 0, "task", "init", "selected")
	const taskDir = "knowledge/iterations/selected/"
	testgit.Write(t, root, taskDir+taskIndex, "# SELECTED FIXED TASK")
	commit(t, root, "establish selected task")
	editJSON(t, root, taskDir+taskMetadata, func(record map[string]any) {
		record["task_slug"] = "other"
	})
	testgit.Write(t, root, taskDir+taskIndex, "# OTHER TASK DRAFT")
	testgit.Write(t, root, taskDir+"notes.md", "# OTHER TASK NOTES")

	_, md := run(t, root, 1, "context", "--task", "selected", "--format", "markdown")
	if !strings.Contains(md, "SELECTED FIXED TASK") || strings.Contains(md, "OTHER TASK") {
		t.Fatalf("context mixed an unverified draft with the selected task:\n%s", md)
	}
}

func TestSetupRejectsConflictingGeneratedNavigation(t *testing.T) {
	root := testgit.Init(t, "sha1")
	run(t, root, 0, "setup", "--yes", "--project-id", "original")
	original := read(t, root, "SKILL.md")
	if err := os.Remove(filepath.Join(root, configFile)); err != nil {
		t.Fatal(err)
	}

	result, _ := run(t, root, 1, "setup", "--yes", "--project-id", "different", "--json")
	expectDiagnostic(t, result, "KET_SETUP_CONFLICT")
	if _, err := os.Stat(filepath.Join(root, configFile)); !os.IsNotExist(err) {
		t.Fatalf("setup persisted a conflicting configuration: %v", err)
	}
	if got := read(t, root, "SKILL.md"); got != original {
		t.Fatal("setup rewrote the existing navigation file")
	}
	run(t, root, 0, "setup", "--yes", "--project-id", "original")
}

func TestValidationRejectsKnowledgeReferencesOutsideContextScope(t *testing.T) {
	root := testgit.Init(t, "sha1")
	run(t, root, 0, "setup", "--yes")
	run(t, root, 0, "task", "init", "selected")
	testgit.Write(t, root, "README.md", "# Project")
	editJSON(t, root, "knowledge/iterations/selected/iteration.json", func(record map[string]any) {
		record["knowledge_refs"] = []string{"README.md"}
	})
	r, _ := run(t, root, 1, "validate", "--task", "selected", "--json")
	expectDiagnostic(t, r, "KET_CONTEXT_SCOPE")
}
