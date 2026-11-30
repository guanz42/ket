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
	run(t, root, 0, "setup", "--yes")
	commit(t, root, "setup with empty managed directories")
	run(t, root, 0, "validate", "--scope", "baseline", "--json")
	name := "knowledge/versions/releases"
	if err := os.Remove(filepath.Join(root, name)); err != nil {
		t.Fatal(err)
	}
	testgit.Write(t, root, name, "regular file at a managed directory")
	r, _ := run(t, root, 1, "validate", "--json")
	expectDiagnostic(t, r, "KET_PATH_UNSAFE")
	sha := commit(t, root, "replace configured directory with a file")
	r, _ = run(t, root, 1, "validate", "--scope", "baseline", "--knowledge-rev", sha, "--json")
	expectDiagnostic(t, r, "KET_PATH_UNSAFE")
}

func TestDoctorNeedsEntrypointsInWorktreeAndBaseline(t *testing.T) {
	root := testgit.Init(t, "sha1")
	run(t, root, 0, "setup", "--yes")
	commit(t, root, "commit valid setup")
	const entry = "development/SKILL.md"
	original := read(t, root, entry)
	if err := os.Remove(filepath.Join(root, entry)); err != nil {
		t.Fatal(err)
	}
	r, _ := run(t, root, 2, "doctor", "--json")
	resultField(t, r, "environment_state", "CONFIG_CONFLICT")
	expectDiagnostic(t, r, "KET_ENTRY_MISSING")

	commit(t, root, "remove entrypoint from baseline")
	testgit.Write(t, root, entry, original)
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
	if !strings.Contains(read(t, module, configFile), `"id": "child"`) {
		t.Fatal("setup did not use the submodule as its own project")
	}
	run(t, module, 0, "task", "init", "submodule-task", "--json")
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
	if codes := runInParallel([]string{"task", "init", "once", "--json"}); !slices.Equal(codes, []int{0, 1, 1, 1}) {
		t.Fatalf("init exit codes %v", codes)
	}
	run(t, root, 0, "validate", "--task", "once", "--json")
}
