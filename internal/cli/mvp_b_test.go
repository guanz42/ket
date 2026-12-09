package cli

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"

	"ket/internal/testgit"
)

func temporaryConfig(t *testing.T, base string) {
	t.Helper()
	if runtime.GOOS == "darwin" {
		t.Setenv("HOME", base)
		return
	}
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(base, "config"))
}

func declareExternal(t *testing.T, root string) {
	t.Helper()
	editJSON(t, filepath.Join(root, defaultKnowledgeDir), configFile, func(cfg map[string]any) {
		cfg["repositories"] = append(cfg["repositories"].([]any),
			map[string]any{"id": "backend", "role": "service", "location": "external"},
			map[string]any{"id": "worker", "role": "service", "location": "external"},
		)
	})
}

func externalRepoProject(t *testing.T) string {
	t.Helper()
	root := testgit.Init(t, "sha1")
	run(t, root, 0, "setup", "--yes", "--project-id", "shared")
	declareExternal(t, root)
	return root
}

func TestRepoBindingsIsolationAndPrecedence(t *testing.T) {
	base := t.TempDir()
	temporaryConfig(t, base)
	root := externalRepoProject(t)
	backend, worker := testgit.Init(t, "sha1"), testgit.Init(t, "sha1")
	commit(t, root, "knowledge")
	r, _ := run(t, root, 0, "doctor", "--json")
	resultField(t, r, "environment_state", "NEEDS_MAPPING")

	var wg sync.WaitGroup
	for id, dir := range map[string]string{"backend": backend, "worker": worker} {
		wg.Go(func() {
			run(t, root, 0, "repo", "bind", id, dir, "--json")
		})
	}
	wg.Wait()
	alias := filepath.Join(t.TempDir(), "linked")
	if err := os.Symlink(root, alias); err != nil {
		t.Fatal(err)
	}
	r, _ = run(t, alias, 0, "repo", "bind", "backend", backend, "--json")
	resultField(t, r, "outcome", "already_bound")
	r, _ = run(t, root, 0, "doctor", "--json")
	resultField(t, r, "environment_state", "READY")

	_, listed := run(t, root, 0, "repo", "list", "--repo-path", "backend="+worker)
	if !strings.Contains(listed, "backend\toverride\t") || !strings.Contains(listed, "worker\tbinding\t") {
		t.Fatal(listed)
	}
	_, original := run(t, root, 0, "repo", "list")
	if !strings.Contains(original, "backend\tbinding\t") {
		t.Fatal(original)
	}
	run(t, root, 2, "repo", "bind", "backend", worker, "--json")
	run(t, root, 0, "repo", "bind", "backend", worker, "--replace", "--json")
	r, _ = run(t, root, 0, "repo", "unbind", "backend", "--json")
	resultField(t, r, "outcome", "unbound")
	r, _ = run(t, root, 0, "repo", "unbind", "backend", "--json")
	resultField(t, r, "outcome", "not_bound")
	run(t, root, 1, "repo", "bind", "unregistered", worker)
	run(t, root, 2, "repo", "bind", "backend", filepath.Join(worker, ".git"))
	run(t, root, 2, "repo", "list", "--repo-path", "worker="+worker, "--repo-path", "worker="+worker)
	if dirty := testgit.Run(t, root, "status", "--porcelain"); dirty != "" {
		t.Fatalf("repo commands changed knowledge worktree: %s", dirty)
	}
	clone := filepath.Join(t.TempDir(), "clone")
	testgit.Run(t, root, "clone", "--quiet", "--local", root, clone)
	r, _ = run(t, clone, 0, "repo", "list", "--json")
	expectDiagnostic(t, r, "KET_REPOSITORY_MAPPING_REQUIRED")

	var binding string
	err := filepath.WalkDir(base, func(name string, d fs.DirEntry, err error) error {
		if err == nil && d.Name() == bindingsFile {
			binding = name
		}
		return err
	})
	if err != nil || binding == "" {
		t.Fatalf("binding file: %v", err)
	}
	info, err := os.Stat(binding)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("binding permission: %v, %v", info, err)
	}
	if err := os.Chmod(binding, 0o644); err != nil {
		t.Fatal(err)
	}
	run(t, root, 0, "repo", "list", "--json")
	if err := os.Chmod(binding, 0o666); err != nil {
		t.Fatal(err)
	}
	r, _ = run(t, root, 2, "repo", "list", "--json")
	expectDiagnostic(t, r, "KET_REPOSITORY_MAPPING_INVALID")
	temporaryConfig(t, root)
	run(t, root, 2, "repo", "bind", "backend", backend)
	dir, _ := os.UserConfigDir()
	if _, err := os.Stat(dir); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("wrote user configuration into the Git worktree: %v", err)
	}
}

func addImpactRule(t *testing.T, root, repository, glob string) {
	t.Helper()
	editJSON(t, filepath.Join(root, defaultKnowledgeDir), configFile, func(cfg map[string]any) {
		cfg["impact_rules"] = []any{
			map[string]any{
				"id": "points", "repository": repository, "glob": glob,
				"capabilities": []string{"points"}, "contracts": []string{"points-api"}, "reason": "test mapping",
			},
		}
	})
}

func TestImpactPinnedRulesAndRename(t *testing.T) {
	t.Parallel()
	root := externalRepoProject(t)
	addImpactRule(t, root, "backend", "旧目录/**/*.go")
	rules := commit(t, root, "rules")
	editJSON(t, filepath.Join(root, defaultKnowledgeDir), configFile, func(cfg map[string]any) { cfg["impact_rules"] = []any{} })
	commit(t, root, "remove rule")

	code := testgit.Init(t, "sha1")
	old, renamed := "旧目录/含 空格\n\t.go", "new/place.go"
	testgit.Write(t, code, old, "source\n")
	base := commit(t, code, "source")
	if err := os.Mkdir(filepath.Join(code, "new"), 0o755); err != nil {
		t.Fatal(err)
	}
	testgit.Run(t, code, "mv", old, renamed)
	head := commit(t, code, "rename")
	args := []string{"impact", "--repo", "backend", "--repo-path", "backend=" + code,
		"--base", "HEAD~1", "--knowledge-rev", rules, "--json"}
	r, raw := run(t, root, 0, args...)
	resultField(t, r, "mapping_coverage", "PARTIAL")
	resultField(t, r, "base_revision", base)
	resultField(t, r, "head_revision", head)
	resultField(t, r, "rules_revision", rules)
	files := r.Result["changed_files"].([]any)
	change := files[0].(map[string]any)
	if len(files) != 1 || change["old_path"] != old || change["path"] != renamed || change["mapped"] != false {
		t.Fatalf("unexpected changed files: %#v", files)
	}
	if candidates := r.Result["candidate_impacts"].([]any); len(candidates) != 2 {
		t.Fatalf("unexpected candidates: %v", candidates)
	}
	_, repeat := run(t, root, 0, args...)
	if repeat != raw {
		t.Fatal("fixed impact changed between invocations")
	}
	r, _ = run(t, root, 0, "impact", "--repo", "backend", "--repo-path", "backend="+code,
		"--base", base, "--head", head, "--json")
	resultField(t, r, "mapping_coverage", "NONE")
	run(t, root, 2, "impact", "--base", base, "--json")
	run(t, root, 2, "impact", "--repo", "backend", "--base", base, "--json")
}

func TestWorktreeImpactPreservesLayersAndGitlinks(t *testing.T) {
	t.Parallel()
	root := testgit.Init(t, "sha1")

	run(t, root, 0, "setup", "--yes")
	addImpactRule(t, root, "main", "**")
	testgit.Write(t, root, ".gitignore", "ignored.txt\n")
	testgit.Write(t, root, "points.go", "original\n")
	base := commit(t, root, "base")
	testgit.Run(t, root, "update-index", "--add", "--cacheinfo", "160000,"+base+",submodule")
	testgit.Run(t, root, "commit", "-qm", "gitlink")
	head := testgit.Run(t, root, "rev-parse", "HEAD")
	testgit.Write(t, root, "points.go", "staged\n")
	testgit.Run(t, root, "add", "points.go")
	testgit.Write(t, root, "points.go", "original\n")
	testgit.Write(t, root, "new.txt", "untracked")
	testgit.Write(t, root, "ignored.txt", "ignored")
	r, _ := run(t, root, 0, "impact", "--base", base, "--worktree", "--json")
	resultField(t, r, "head_revision", nil)
	resultField(t, r, "worktree_head_revision", head)
	resultField(t, r, "snapshot_consistency", "best_effort")
	resultField(t, r, "mapping_coverage", "FULL")
	expectDiagnostic(t, r, "KET_IMPACT_SUBMODULE")
	files := r.Result["changed_files"].([]any)
	if len(files) != 3 {
		t.Fatalf("unexpected files: %v", files)
	}
	point := files[1].(map[string]any)
	sources := point["sources"].([]any)
	if point["path"] != "points.go" || !slices.Equal(sources, []any{"index", "unstaged"}) {
		t.Fatalf("cancelled change lost its sources: %v", point)
	}
	testgit.Run(t, root, "config", "filter.blocked.clean", "false")
	r, _ = run(t, root, 0, "impact", "--base", base, "--worktree", "--json")
	resultField(t, r, "mapping_coverage", "FULL")
	r, _ = run(t, root, 0, "impact", "--base", head, "--json")
	resultField(t, r, "mapping_coverage", "NO_CHANGES")
}

func TestWorktreeImpactDoesNotCreditConflictedScan(t *testing.T) {
	t.Parallel()
	root := testgit.Init(t, "sha1")

	run(t, root, 0, "setup", "--yes")
	testgit.Write(t, root, "point.go", "base\n")
	base := commit(t, root, "base")
	testgit.Write(t, root, "point.go", "first change\n")
	ours := commit(t, root, "first change")
	testgit.Run(t, root, "checkout", "--quiet", "--detach", base)
	testgit.Write(t, root, "point.go", "different change\n")
	theirs := commit(t, root, "different change")
	testgit.Run(t, root, "read-tree", "-m", "-i", base, theirs, ours)
	r, _ := run(t, root, 2, "impact", "--base", base, "--worktree", "--json")
	expectDiagnostic(t, r, "KET_IMPACT_INCOMPLETE")
	resultField(t, r, "mapping_coverage", nil)
	changes := r.Result["changed_files"].([]any)
	if len(changes) != 1 {
		t.Fatalf("missing conflict path: %v", changes)
	}
	item := changes[0].(map[string]any)
	if item["path"] != "point.go" || !slices.ContainsFunc(item["observations"].([]any), func(obs any) bool {
		return obs.(map[string]any)["change"] == "U"
	}) {
		t.Fatalf("missing conflict observation: %v", changes)
	}
}

func TestRepoBindRejectsInvalidUTF8AfterResolvingSymlink(t *testing.T) {
	temporaryConfig(t, t.TempDir())
	if runtime.GOOS != "linux" {
		t.Skip("requires a filesystem that permits non-UTF-8 names")
	}
	root := externalRepoProject(t)
	parent := t.TempDir()
	target := filepath.Join(parent, "checkout-\xff")
	testgit.Run(t, parent, "init", "--quiet", target)
	alias := filepath.Join(parent, "checkout")
	if err := os.Symlink(target, alias); err != nil {
		t.Fatal(err)
	}
	result, _ := run(t, root, 2, "repo", "bind", "backend", alias, "--json")
	expectDiagnostic(t, result, "KET_REPOSITORY_BINDING_INVALID")
	result, _ = run(t, root, 0, "repo", "list", "--json")
	expectDiagnostic(t, result, "KET_REPOSITORY_MAPPING_REQUIRED")
}

func TestImpactBoundsRepeatedRuleEvidence(t *testing.T) {
	t.Parallel()
	paths := sortedKeys(map[string]bool{"one.go": false, "two.go": false, "three.go": false})
	mapped := map[string]bool{}
	rule := impactRule{
		ID: "rule", Repository: "main", Glob: "*.go",
		Capabilities: []string{"one", "two", "three"}, Contracts: []string{},
		Reason: strings.Repeat("r", 1<<20),
	}
	_, err := matchImpacts("main", []impactRule{rule}, paths, mapped)
	if err == nil || !strings.Contains(err.Error(), "evidence size limit") {
		t.Fatalf("large rule evidence was accepted: %v", err)
	}
}
