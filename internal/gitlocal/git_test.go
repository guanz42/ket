package gitlocal

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"ket/internal/testgit"
)

func TestMissingPromisorObjectStaysOffline(t *testing.T) {
	origin := testgit.Init(t, "sha1")
	testgit.Write(t, origin, "knowledge.md", "only in origin")
	testgit.Run(t, origin, "add", ".")
	testgit.Run(t, origin, "commit", "--quiet", "-m", "knowledge")
	oid := testgit.Run(t, origin, "rev-parse", "HEAD:knowledge.md")
	testgit.Run(t, origin, "config", "uploadpack.allowFilter", "true")
	clone := filepath.Join(t.TempDir(), "clone")
	testgit.Run(t, origin, "clone", "--quiet", "--no-local", "--no-checkout", "--filter=blob:none", origin, clone)
	var hits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusNotFound)
	}))
	t.Cleanup(server.Close)
	testgit.Run(t, clone, "remote", "set-url", "origin", server.URL)
	packsBefore := packNames(t, clone)

	for _, tc := range []struct{ name, git string }{
		{name: "installed", git: testgit.Path(t)},
		{name: "without offline flag", git: gitWithoutNoLazyFetch(t)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, err := Open(t.Context(), tc.git, clone)
			if err != nil {
				t.Fatal(err)
			}
			if tc.name == "without offline flag" && r.supportsNoLazyFetch {
				t.Fatal("expected offline option to be unavailable")
			}
			if _, _, err := r.Resolve(t.Context(), ""); err != nil {
				t.Fatalf("commit exists locally: %v", err)
			}
			if _, err := r.Blob(t.Context(), oid, 1024); !errors.Is(err, ErrUnavailable) {
				t.Fatalf("missing blob: %v", err)
			}
			if n := hits.Load(); n != 0 || packsBefore != packNames(t, clone) {
				t.Fatalf("lazy fetch side effects: HTTP requests=%d, before=%s after=%s", n, packsBefore, packNames(t, clone))
			}
		})
	}
}

func gitWithoutNoLazyFetch(t *testing.T) string {
	t.Helper()
	script := filepath.Join(t.TempDir(), "git")
	// Exercise the protocol allowlist even if the installed Git supports the newer environment guard.
	body := "#!/bin/sh\nfor arg do\n  [ \"$arg\" != --no-lazy-fetch ] || exit 129\ndone\nunset GIT_NO_LAZY_FETCH\nexec " +
		shellQuote(testgit.Path(t)) + " \"$@\"\n"
	if err := os.WriteFile(script, []byte(body), 0o700); err != nil {
		t.Fatal(err)
	}
	return script
}

func TestGitCapabilityProbeCache(t *testing.T) {
	dir := t.TempDir()
	repo := Repository{git: filepath.Join(dir, "git")}
	log := filepath.Join(dir, "probes")
	ready := filepath.Join(dir, "ready")
	writeProbe := func(version string) {
		t.Helper()
		body := "#!/bin/sh\nprintf 'probe\\n' >> " + shellQuote(log) +
			"\n[ -f " + shellQuote(ready) + " ] || exit 1\nprintf '%s\\n' " + shellQuote(version) + "\n"
		if err := os.WriteFile(repo.git, []byte(body), 0o700); err != nil {
			t.Fatal(err)
		}
	}

	writeProbe("git version 2.40.1")
	if _, err := repo.probeGit(t.Context()); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("expected the first probe to fail: %v", err)
	}
	testgit.Write(t, dir, "ready", "")
	for range 2 {
		got, err := repo.probeGit(t.Context())
		if err != nil || got.version != "git version 2.40.1" || !got.supportsNoLazyFetch {
			t.Fatalf("expected a successful probe after failure: %+v, %v", got, err)
		}
	}
	writeProbe("git version 2.50.1 (updated)")
	got, err := repo.probeGit(t.Context())
	if err != nil || got.version != "git version 2.50.1 (updated)" {
		t.Fatalf("expected re-probe after executable replacement: %+v, %v", got, err)
	}
	data, err := os.ReadFile(log)
	if err != nil || string(data) != strings.Repeat("probe\n", 5) {
		t.Fatalf("expected one failed command and two successful probe pairs, got %q, %v", data, err)
	}
}

func TestEnvironmentAndReplaceRefsAreIgnored(t *testing.T) {
	root := testgit.Init(t, "sha1")
	testgit.Write(t, root, "file", "original")
	testgit.Run(t, root, "add", ".")
	testgit.Run(t, root, "commit", "--quiet", "-m", "original")
	head := testgit.Run(t, root, "rev-parse", "HEAD")
	oid := testgit.Run(t, root, "rev-parse", "HEAD:file")
	testgit.Write(t, root, "replacement", "replacement")
	replacement := testgit.Run(t, root, "hash-object", "-w", "replacement")
	testgit.Run(t, root, "replace", oid, replacement)
	other := testgit.Init(t, "sha256")

	for key, value := range map[string]string{
		"GIT_DIR":                          filepath.Join(other, ".git"),
		"GIT_COMMON_DIR":                   filepath.Join(other, ".git"),
		"GIT_WORK_TREE":                    other,
		"GIT_INDEX_FILE":                   filepath.Join(other, ".git/index"),
		"GIT_OBJECT_DIRECTORY":             filepath.Join(other, ".git/objects"),
		"GIT_ALTERNATE_OBJECT_DIRECTORIES": filepath.Join(other, ".git/objects"),
		"GIT_CONFIG_COUNT":                 "1",
		"GIT_CONFIG_KEY_0":                 "include.path",
		"GIT_CONFIG_VALUE_0":               filepath.Join(other, ".git/config"),
		"GIT_NO_LAZY_FETCH":                "0",
		"GIT_NO_REPLACE_OBJECTS":           "0",
	} {
		t.Setenv(key, value)
	}
	r, err := Open(t.Context(), testgit.Path(t), root)
	if err != nil {
		t.Fatal(err)
	}
	got, _, err := r.Resolve(t.Context(), "")
	if err != nil || got != head || r.Format != "sha1" {
		t.Fatalf("resolve after env injection = %q, %q, %v", got, r.Format, err)
	}
	content, err := r.Blob(t.Context(), oid, 1024)
	if err != nil || string(content) != "original" {
		t.Fatalf("replace ref was not ignored: %q, %v", content, err)
	}
}

func TestGuardedWorktreeStatus(t *testing.T) {
	root := testgit.Init(t, "sha1")
	testgit.Write(t, root, "file.txt", "committed")
	testgit.Run(t, root, "add", ".")
	testgit.Run(t, root, "commit", "--quiet", "-m", "initial")
	testgit.Write(t, root, "file.txt", "dirty content with a new size")
	testgit.Write(t, root, ".gitattributes", "*.txt filter=Probe\n")
	canary := filepath.Join(t.TempDir(), "observable")
	script := filepath.Join(t.TempDir(), "canary")
	body := "#!/bin/sh\nprintf 'executed\\n' > " + shellQuote(canary) + "\n"
	if err := os.WriteFile(script, []byte(body), 0o700); err != nil {
		t.Fatal(err)
	}
	testgit.Run(t, root, "config", "core.fsmonitor", script)
	testgit.Run(t, root, "config", "diff.external", script)

	r, err := Open(t.Context(), testgit.Path(t), root)
	if err != nil {
		t.Fatal(err)
	}
	index := filepath.Join(root, ".git/index")
	before, err := os.ReadFile(index)
	if err != nil {
		t.Fatal(err)
	}
	status, err := r.WorktreeStatus(t.Context())
	if err != nil || !bytes.Contains(status, []byte("file.txt\x00")) {
		t.Fatalf("expected dirty path in NUL-delimited status: %q, %v", status, err)
	}
	after, err := os.ReadFile(index)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatalf("status changed the index: %v", err)
	}

	testgit.Write(t, root, ".git/filters.conf", "[filter \"Probe\"]\n\tclean = "+shellQuote(script)+"\n")
	testgit.Run(t, root, "config", "include.path", "filters.conf")
	testgit.Run(t, root, "config", "includeIf.onbranch:*.path", "filters.conf")
	testgit.Run(t, root, "config", "extensions.worktreeConfig", "true")
	testgit.Run(t, root, "config", "--worktree", "filter.Probe.process", shellQuote(script))
	testgit.Run(t, root, "config", "--worktree", "filter.Probe.required", "true")
	r = mustOpen(t, root)
	status, err = r.WorktreeStatus(t.Context())
	if err != nil || !bytes.Contains(status, []byte("file.txt\x00")) {
		t.Fatalf("expected dirty path with configured filters: %q, %v", status, err)
	}
	head, err := r.ResolveCode(t.Context(), "")
	if err != nil {
		t.Fatal(err)
	}
	if changes, err := r.Changes(t.Context(), head, head, true); err != nil || len(changes) == 0 {
		t.Fatalf("expected worktree changes with configured filters: %v, %v", changes, err)
	}
	if _, err := os.Stat(canary); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("an external program may have run: %v", err)
	}
}

func TestSharedAlternatesAndUnsupportedGrafts(t *testing.T) {
	root := testgit.Init(t, "sha1")
	if _, _, err := mustOpen(t, root).Resolve(t.Context(), ""); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("unborn HEAD: %v", err)
	}

	testgit.Write(t, root, "file", "shared object")
	testgit.Run(t, root, "add", ".")
	testgit.Run(t, root, "commit", "-qm", "initial")
	oid := testgit.Run(t, root, "rev-parse", "HEAD:file")
	clone := filepath.Join(t.TempDir(), "clone")
	testgit.Run(t, root, "clone", "--shared", "--quiet", root, clone)
	r := mustOpen(t, clone)
	if got, err := r.Blob(t.Context(), oid, 1024); err != nil || string(got) != "shared object" {
		t.Fatalf("read alternate object: %q, %v", got, err)
	}
	testgit.Write(t, clone, ".git/info/grafts", "")
	if _, err := Open(t.Context(), testgit.Path(t), clone); !errors.Is(err, ErrUnsafe) {
		t.Fatalf("history grafts must remain disabled: %v", err)
	}
}

func mustOpen(t *testing.T, root string) *Repository {
	t.Helper()
	r, err := Open(t.Context(), testgit.Path(t), root)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func packNames(t *testing.T, root string) string {
	t.Helper()
	packs, err := os.ReadDir(filepath.Join(root, ".git/objects/pack"))
	if err != nil {
		t.Fatal(err)
	}
	return fmt.Sprint(packs)
}

func shellQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", "'\\''") + "'" }
