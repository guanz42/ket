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
	testgit.Run(t, clone, "--no-lazy-fetch", "cat-file", "-t", "HEAD")
	packsBefore := packNames(t, clone)

	r, err := Open(t.Context(), testgit.Path(t), clone)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := r.Resolve(t.Context(), ""); err != nil {
		t.Fatalf("commit exists locally: %v", err)
	}
	_, err = r.Blob(t.Context(), oid, 1024)
	if !errors.Is(err, ErrUnavailable) {
		t.Fatalf("missing blob: %v", err)
	}
	t.Logf("missing object failed locally: %v", err)
	if n := hits.Load(); n != 0 || packsBefore != packNames(t, clone) {
		t.Fatalf("lazy fetch side effects: HTTP requests=%d, before=%s after=%s", n, packsBefore, packNames(t, clone))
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
	testgit.Write(t, root, ".gitattributes", "*.txt filter=probe\n")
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

	for _, mode := range []string{"clean", "process"} {
		key := "filter.probe." + mode
		testgit.Run(t, root, "config", key, shellQuote(script))
		if _, err := r.WorktreeStatus(t.Context()); !errors.Is(err, ErrUnsafe) {
			t.Fatalf("configured %s: expected refusal, got %v", mode, err)
		}
		_, _, err := r.Resolve(t.Context(), "")
		if err != nil {
			t.Fatalf("a fixed tree remains usable: %v", err)
		}
		testgit.Run(t, root, "config", "--unset", key)
	}
	if _, err := os.Stat(canary); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("an external program may have run: %v", err)
	}
}

func TestFailClosedOnUnsupportedGitAndLayout(t *testing.T) {
	root := testgit.Init(t, "sha1")
	if _, _, err := mustOpen(t, root).Resolve(t.Context(), ""); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("unborn HEAD: %v", err)
	}

	script := filepath.Join(t.TempDir(), "git")
	body := "#!/bin/sh\nif [ \"$1\" = --version ]; then echo 'git version 2.44.0'; else exit 129; fi\n"
	if err := os.WriteFile(script, []byte(body), 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(t.Context(), script, root); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("Git lacking offline option: %v", err)
	}
	testgit.Run(t, root, "config", "include.path", "elsewhere")
	if _, err := Open(t.Context(), testgit.Path(t), root); !errors.Is(err, ErrUnsafe) {
		t.Fatalf("config include: %v", err)
	}
	testgit.Run(t, root, "config", "--unset", "include.path")
	testgit.Write(t, root, ".git/objects/info/alternates", "/different/objects\n")
	if _, err := Open(t.Context(), testgit.Path(t), root); !errors.Is(err, ErrUnsafe) {
		t.Fatalf("object alternates: %v", err)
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
