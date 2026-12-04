package cli

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"ket/internal/testgit"
)

func TestManagedDirectoriesInBothValidationScopes(t *testing.T) {
	root := testgit.Init(t, "sha1")
	ket := filepath.Join(root, defaultKnowledgeDir)
	run(t, root, 0, "setup", "--yes")
	commit(t, root, "setup with empty managed directories")
	run(t, root, 0, "validate", "--scope", "baseline", "--json")
	name := "contracts/data"
	if err := os.Remove(filepath.Join(ket, name)); err != nil {
		t.Fatal(err)
	}
	testgit.Write(t, ket, name, "regular file at a managed directory")
	r, _ := run(t, root, 1, "validate", "--json")
	expectDiagnostic(t, r, "KET_PATH_UNSAFE")
	sha := commit(t, root, "replace configured directory with a file")
	r, _ = run(t, root, 1, "validate", "--scope", "baseline", "--knowledge-rev", sha, "--json")
	expectDiagnostic(t, r, "KET_PATH_UNSAFE")
}

func TestDoctorNeedsEntrypointsInWorktreeAndBaseline(t *testing.T) {
	root := testgit.Init(t, "sha1")
	ket := filepath.Join(root, defaultKnowledgeDir)
	run(t, root, 0, "setup", "--yes")
	commit(t, root, "commit valid setup")
	const entry = "skills/development/SKILL.md"
	original := read(t, ket, entry)
	if err := os.Remove(filepath.Join(ket, entry)); err != nil {
		t.Fatal(err)
	}
	r, _ := run(t, root, 2, "doctor", "--json")
	resultField(t, r, "environment_state", "CONFIG_CONFLICT")
	expectDiagnostic(t, r, "KET_ENTRY_MISSING")

	commit(t, root, "remove entrypoint from baseline")
	testgit.Write(t, ket, entry, original)
	r, _ = run(t, root, 0, "doctor", "--json")
	resultField(t, r, "environment_state", "CONFIG_WORKTREE_ONLY")
	expectDiagnostic(t, r, "KET_CONFIG_BASELINE_UNAVAILABLE")
}

func TestSubmoduleDiscoveryKeepsKnowledgeInsideTheSubmodule(t *testing.T) {
	child := testgit.Init(t, "sha1")
	testgit.Write(t, child, "README.md", "# Child\n")
	commit(t, child, "initial child")
	parent := testgit.Init(t, "sha1")
	run(t, parent, 0, "setup", "--yes")
	testgit.Run(t, parent, "-c", "protocol.file.allow=always", "submodule", "add", child, "module")
	commit(t, parent, "parent project")

	module := filepath.Join(parent, "module")
	t.Chdir(module)
	var out, stderr bytes.Buffer
	t.Setenv("KET_ROOT", "")
	if err := os.Unsetenv("KET_ROOT"); err != nil {
		t.Fatal(err)
	}
	if code := Run(t.Context(), []string{"setup", "--yes", "--project-id", "child", "--json"}, os.Stdin, &out, &stderr); code != 0 {
		t.Fatalf("submodule setup exit %d: %s %s", code, &out, &stderr)
	}
	if !strings.Contains(read(t, filepath.Join(module, defaultKnowledgeDir), configFile), `"id": "child"`) {
		t.Fatal("setup did not use the submodule as its own project")
	}
	run(t, module, 0, "task", "init", "001-submodule-task", "--json")
}

func TestUnifiedDotKetDiscoveryCompatibilityAndSafety(t *testing.T) {
	t.Run("auto-discovers .ket/ket.json from repo root and nested subdirectories", func(t *testing.T) {
		root := testgit.Init(t, "sha1")
		testgit.Write(t, root, "src/pkg/app.go", "package pkg\n")
		t.Setenv("KET_ROOT", "")
		if err := os.Unsetenv("KET_ROOT"); err != nil {
			t.Fatal(err)
		}

		// Setup from a nested code directory creates <repo>/.ket/ cleanly.
		nested := filepath.Join(root, "src", "pkg")
		t.Chdir(nested)
		var out, errOut bytes.Buffer
		if code := Run(t.Context(), []string{"setup", "--yes", "--project-id", "dotket-app", "--json"}, strings.NewReader(""), &out, &errOut); code != 0 {
			t.Fatalf("setup from subdir exit %d: %s %s", code, &out, &errOut)
		}
		if !strings.Contains(out.String(), `"knowledge_prefix":".ket"`) {
			t.Fatalf("expected knowledge_prefix .ket, got: %s", out.String())
		}
		commit(t, root, "commit dotket")

		// Running doctor without --root from repo root, nested subdir, and inside .ket all resolve .ket/.
		for _, dir := range []string{root, nested, filepath.Join(root, defaultKnowledgeDir)} {
			t.Chdir(dir)
			out.Reset()
			errOut.Reset()
			if code := Run(t.Context(), []string{"doctor", "--json"}, strings.NewReader(""), &out, &errOut); code != 0 {
				t.Fatalf("doctor from %s exit %d: %s %s", dir, code, &out, &errOut)
			}
			if !strings.Contains(out.String(), `"environment_state":"READY"`) || !strings.Contains(out.String(), `"knowledge_prefix":".ket"`) {
				t.Fatalf("doctor from %s did not discover .ket: %s", dir, out.String())
			}
		}

		// Explicit --root <repo>/.ket also resolves cleanly.
		r, _ := run(t, filepath.Join(root, defaultKnowledgeDir), 0, "doctor", "--json")
		resultField(t, r, "environment_state", "READY")
		resultField(t, r, "knowledge_prefix", ".ket")
	})

	t.Run("rejects ambiguous root ket.json and .ket/ket.json in auto-discovery and allows --root to select either", func(t *testing.T) {
		root := testgit.Init(t, "sha1")
		run(t, root, 0, "setup", "--yes", "--project-id", "ambig", "--json")
		testgit.Write(t, root, configFile, read(t, filepath.Join(root, defaultKnowledgeDir), configFile))

		// Auto-discovery without --root / KET_ROOT rejects ambiguity with exit 2.
		t.Chdir(root)
		t.Setenv("KET_ROOT", "")
		if err := os.Unsetenv("KET_ROOT"); err != nil {
			t.Fatal(err)
		}
		var out, errOut bytes.Buffer
		if code := Run(t.Context(), []string{"doctor", "--json"}, strings.NewReader(""), &out, &errOut); code != 2 {
			t.Fatalf("auto-discovery with dual configs exit %d, want 2: %s %s", code, &out, &errOut)
		}
		if !strings.Contains(out.String(), "KET_ROOT_UNAVAILABLE") {
			t.Fatalf("expected KET_ROOT_UNAVAILABLE on ambiguity, got: %s", out.String())
		}

		// Explicitly targeting <repo> selects direct root ket.json.
		r, _ := run(t, root, 2, "doctor", "--json")
		resultField(t, r, "knowledge_prefix", ".")
		expectDiagnostic(t, r, "KET_ENTRY_MISSING")

		// Explicitly targeting <repo>/.ket selects .ket/ket.json cleanly.
		r, _ = run(t, filepath.Join(root, defaultKnowledgeDir), 0, "doctor", "--json")
		resultField(t, r, "knowledge_prefix", ".ket")
	})

	t.Run("rejects non-directory or symlink .ket via default, --root, and KET_ROOT", func(t *testing.T) {
		rootFile := testgit.Init(t, "sha1")
		testgit.Write(t, rootFile, defaultKnowledgeDir, "not a directory\n")
		r, _ := run(t, rootFile, 1, "setup", "--yes", "--json")
		expectDiagnostic(t, r, "KET_PATH_UNSAFE")
		r, _ = run(t, filepath.Join(rootFile, defaultKnowledgeDir), 1, "setup", "--yes", "--json")
		expectDiagnostic(t, r, "KET_PATH_UNSAFE")

		// Symlink pointing to another directory inside the same repo must be rejected by default, --root, and KET_ROOT.
		rootSym := testgit.Init(t, "sha1")
		target := filepath.Join(rootSym, "target")
		if err := os.MkdirAll(target, 0o755); err != nil {
			t.Fatal(err)
		}
		dotKet := filepath.Join(rootSym, defaultKnowledgeDir)
		if err := os.Symlink(target, dotKet); err != nil {
			t.Fatal(err)
		}

		// 1. Default setup via repo root.
		r, _ = run(t, rootSym, 1, "setup", "--yes", "--json")
		expectDiagnostic(t, r, "KET_PATH_UNSAFE")

		// 2. Explicit --root <repo>/.ket.
		r, _ = run(t, dotKet, 1, "setup", "--yes", "--json")
		expectDiagnostic(t, r, "KET_PATH_UNSAFE")

		// 3. Explicit KET_ROOT=<repo>/.ket.
		t.Setenv("KET_ROOT", dotKet)
		var out, errOut bytes.Buffer
		if code := Run(t.Context(), []string{"setup", "--yes", "--json"}, strings.NewReader(""), &out, &errOut); code != 1 {
			t.Fatalf("KET_ROOT=.ket symlink setup exit %d, want 1: %s %s", code, &out, &errOut)
		}
		if !strings.Contains(out.String(), "KET_PATH_UNSAFE") {
			t.Fatalf("expected KET_PATH_UNSAFE for KET_ROOT=.ket symlink, got: %s", out.String())
		}
		if err := os.Unsetenv("KET_ROOT"); err != nil {
			t.Fatal(err)
		}

		// Nothing may have been written to the symlink target.
		if _, err := os.Stat(filepath.Join(target, configFile)); !os.IsNotExist(err) {
			t.Fatalf("setup wrote through .ket symlink into target: %v", err)
		}

		// Read-only commands with explicit --root <repo>/.ket also reject the symlink.
		r, _ = run(t, dotKet, 2, "doctor", "--json")
		expectDiagnostic(t, r, "KET_ROOT_UNAVAILABLE")
	})

	t.Run("reopens .ket cleanly when created concurrently during first-time setup", func(t *testing.T) {
		root := testgit.Init(t, "sha1")
		a := testInvocation(t)
		a.root = root
		a.response.Command = "setup"
		p := a.discover()
		if p == nil || p.prefix != defaultKnowledgeDir {
			t.Fatalf("unexpected project discovery: %+v (diagnostics: %+v)", p, a.response.Diagnostics)
		}
		w, ok := a.openSetupWorktree(p, func() {
			// Simulate a second process completing setup between OpenWorktree(ENOENT) and repoW.Stat.
			run(t, root, 0, "setup", "--yes", "--project-id", "race-demo", "--json")
		})
		if !ok || w == nil || a.code != 0 {
			t.Fatalf("openSetupWorktree failed on concurrent directory creation: ok=%v w=%v code=%d diags=%+v",
				ok, w, a.code, a.response.Diagnostics)
		}
		defer w.Close()
		cfg, err := a.loadConfig(w)
		if err != nil || cfg.Project.ID != "race-demo" {
			t.Fatalf("reopened worktree could not load config: cfg=%+v err=%v", cfg, err)
		}
	})

	t.Run("resolves knowledge root per fixed Git commit across root-to-.ket migration", func(t *testing.T) {
		root := testgit.Init(t, "sha1")
		temporaryConfig(t, t.TempDir())
		// Commit 1: pre-migration root ket.json + knowledge/* layout.
		testgit.Write(t, root, configFile, `{
  "schema_version": 2,
  "project": {"id": "migrate-demo"},
  "knowledge": {
    "task_directory": "knowledge/iterations",
    "references_directory": "knowledge/references",
    "decisions_directory": "knowledge/decisions",
    "questions_directory": "knowledge/questions",
    "contracts_directory": "knowledge/contracts/data",
    "archive_directory": "knowledge/archive",
    "entrypoints": ["SKILL.md", "knowledge/SKILL.md", "development/SKILL.md", "review/SKILL.md"]
  },
  "capabilities": [{"id": "core", "owners": ["@alice"]}],
  "repositories": [{"id": "main", "role": "cli", "location": "self"}],
  "impact_rules": [
    {"id": "src", "repository": "main", "glob": "src/**", "capabilities": ["core"], "contracts": [], "reason": "Core source"}
  ],
  "staleness": {"enabled": true},
  "policy": {"require_git_isolation": false, "legacy_paths": ["knowledge/archive/**"]}
}
`)
		testgit.Write(t, root, "SKILL.md", "# root\n")
		testgit.Write(t, root, "knowledge/SKILL.md", "# knowledge\n")
		testgit.Write(t, root, "development/SKILL.md", "# dev\n")
		testgit.Write(t, root, "review/SKILL.md", "# review\n")
		testgit.Write(t, root, "knowledge/references/core/index.md", "[Rules](rules.md)\n")
		testgit.Write(t, root, "knowledge/references/core/rules.md", "# Core Rules\n\nOLD COMMIT RULE BODY.\n")
		testgit.Write(t, root, "knowledge/references/core/rules.meta.json", `{
  "schema_version": 2,
  "document": "rules.md",
  "capability": "core",
  "owners": ["@alice"],
  "status": "recorded",
  "provenance": "written",
  "sources": [{"type": "doc", "ref": "docs/core.md"}],
  "verified_against": [{"repository_id": "main", "verified_on": "2026-12-03"}],
  "coverage_check": true,
  "dimensions": {"a": ["x"], "b": ["y"]},
  "scenarios": [{"id": "s1", "status": "defined", "when": {"a": "x", "b": "y"}, "sources": [{"type": "doc", "ref": "docs/core.md"}]}]
}
`)
		testgit.Write(t, root, "knowledge/iterations/003-old-task/00-index.md", "# 003-old-task\n")
		testgit.Write(t, root, "knowledge/iterations/003-old-task/00-knowledge-changes.md", "# changes\n")
		testgit.Write(t, root, "knowledge/iterations/003-old-task/iteration.json", `{
  "schema_version": 2,
  "task_slug": "003-old-task",
  "title": "Old task",
  "source_type": "self_driven",
  "source": null,
  "owner": "@alice",
  "status": "in_progress",
  "stages": [],
  "knowledge_base_sha": null,
  "repositories": [{"id": "main"}],
  "related_capabilities": ["core"]
}
`)
		testgit.Write(t, root, "src/app.go", "package src\n")
		oldSHA := commit(t, root, "old root layout")

		// Migrate worktree to .ket/ layout (uncommitted first).
		for _, old := range []string{configFile, "SKILL.md", "knowledge", "development", "review"} {
			if err := os.RemoveAll(filepath.Join(root, old)); err != nil {
				t.Fatal(err)
			}
		}
		run(t, root, 0, "setup", "--yes", "--project-id", "migrate-demo", "--json")
		ket := filepath.Join(root, defaultKnowledgeDir)
		editJSON(t, ket, configFile, func(c map[string]any) {
			c["capabilities"] = []map[string]any{{"id": "core", "owners": []string{"@alice"}}}
			c["impact_rules"] = []map[string]any{
				{"id": "src", "repository": "main", "glob": "src/**", "capabilities": []string{"core"}, "contracts": []string{}, "reason": "Core source"},
			}
			c["staleness"] = map[string]any{"enabled": true}
		})
		testgit.Write(t, ket, "references/core/index.md", "[Rules](rules.md)\n")
		testgit.Write(t, ket, "references/core/rules.md", "# Core Rules\n\nMIGRATED RULE BODY.\n")
		testgit.Write(t, ket, "references/core/rules.meta.json", `{
  "schema_version": 2,
  "document": "rules.md",
  "capability": "core",
  "owners": ["@alice"],
  "status": "recorded",
  "provenance": "written",
  "sources": [{"type": "doc", "ref": "docs/core.md"}],
  "verified_against": [{"repository_id": "main", "verified_on": "2026-12-04"}],
  "coverage_check": true,
  "dimensions": {"a": ["x"], "b": ["y"]},
  "scenarios": [{"id": "s1", "status": "defined", "when": {"a": "x", "b": "y"}, "sources": [{"type": "doc", "ref": "docs/core.md"}]}]
}
`)

		// Before committing .ket/: doctor, context replay of oldSHA, impact, and stale all work against oldSHA.
		doc, _ := run(t, root, 0, "doctor", "--json")
		resultField(t, doc, "environment_state", "READY")
		resultField(t, doc, "knowledge_readiness", "USABLE")
		resultField(t, doc, "knowledge_prefix", ".ket")

		_, oldMD := run(t, root, 0, "context", "--task", "003-old-task", "--knowledge-rev", oldSHA, "--format", "markdown")
		if !strings.Contains(oldMD, "OLD COMMIT RULE BODY.") {
			t.Fatalf("historical replay of oldSHA missing old rule body:\n%s", oldMD)
		}
		run(t, root, 0, "stale", "--json")
		run(t, root, 0, "impact", "--base", "HEAD", "--worktree", "--json")

		// Commit .ket/ migration (newSHA).
		newSHA := commit(t, root, "migrate to .ket layout")

		// Historical replay of oldSHA still works from migrated .ket/ repo.
		_, oldMD = run(t, root, 0, "context", "--task", "003-old-task", "--knowledge-rev", oldSHA, "--format", "markdown")
		if !strings.Contains(oldMD, "OLD COMMIT RULE BODY.") {
			t.Fatalf("post-commit replay of oldSHA missing old rule body:\n%s", oldMD)
		}
		run(t, root, 0, "validate", "--scope", "baseline", "--knowledge-rev", oldSHA, "--json")

		// Old-base / new-head PR validation (checked out at oldSHA, validating newSHA with governance-baseline oldSHA).
		baseCheckout := filepath.Join(t.TempDir(), "base-checkout")
		testgit.Run(t, root, "clone", "-q", root, baseCheckout)
		testgit.Run(t, baseCheckout, "checkout", "-q", oldSHA)
		prResp, _ := run(t, baseCheckout, 0, "validate", "--scope", "baseline", "--knowledge-rev", newSHA,
			"--repo", "main", "--repo-path", "main="+baseCheckout,
			"--base", oldSHA, "--head", newSHA, "--governance-baseline", oldSHA, "--json")
		resultField(t, prResp, "knowledge_revision", newSHA)
		resultField(t, prResp, "governance_revision", oldSHA)
	})
}

func TestConcurrentSetupAndTaskInit(t *testing.T) {
	root := testgit.Init(t, "sha1")
	runInParallel := func(args []string) []int {
		results := make(chan int, 4)
		for range cap(results) {
			go func() {
				results <- Run(t.Context(), append([]string{"--root", root}, args...), strings.NewReader(""), io.Discard, io.Discard)
			}()
		}
		codes := make([]int, 0, cap(results))
		for range cap(results) {
			codes = append(codes, <-results)
		}
		slices.Sort(codes)
		return codes
	}
	if codes := runInParallel([]string{"setup", "--yes", "--json"}); !slices.Equal(codes, []int{0, 0, 0, 0}) {
		t.Fatalf("setup exit codes %v", codes)
	}
	if codes := runInParallel([]string{"task", "init", "002-once", "--json"}); !slices.Equal(codes, []int{0, 1, 1, 1}) {
		t.Fatalf("init exit codes %v", codes)
	}
	run(t, root, 0, "validate", "--task", "002-once", "--json")
}
