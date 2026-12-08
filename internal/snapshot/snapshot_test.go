//go:build darwin || linux

package snapshot

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"ket/internal/atomicfs"
	"ket/internal/gitlocal"
	"ket/internal/testgit"
	"ket/schemas/v2"
)

func TestSnapshotSources(t *testing.T) {
	for _, format := range []string{"sha1", "sha256"} {
		t.Run(format, func(t *testing.T) {
			testSnapshotSources(t, format)
		})
	}
}

func testSnapshotSources(t *testing.T, format string) {
	ctx := t.Context()
	root := testgit.Init(t, format)
	name := "中文\tline\n.md"
	testgit.Write(t, root, "knowledge/"+name, "first committed bytes")
	testgit.Write(t, root, "knowledge/nested/z.md", "nested")
	testgit.Write(t, root, "outside-scope.md", "outside prefix")
	outside := t.TempDir()
	testgit.Write(t, outside, "private.md", "external")
	link := filepath.Join(root, "knowledge/link")
	if err := os.Symlink(outside, link); err != nil {
		t.Fatal(err)
	}
	testgit.Run(t, root, "add", ".")
	testgit.Run(t, root, "commit", "--quiet", "-m", "first")
	first := testgit.Run(t, root, "rev-parse", "HEAD")
	testgit.Run(t, root, "update-index", "--add", "--cacheinfo", "160000", first, "knowledge/module")
	testgit.Run(t, root, "commit", "--quiet", "-m", "add gitlink")
	second := testgit.Run(t, root, "rev-parse", "HEAD")
	testgit.Write(t, root, "knowledge/nested-repo/.git", "nested repository marker")
	testgit.Write(t, root, "knowledge/module/not-visible.md", "not in parent repository")

	repo, err := gitlocal.Open(ctx, testgit.Path(t), root)
	if err != nil {
		t.Fatal(err)
	}
	pinned, err := OpenGitTree(ctx, repo, "knowledge", "", "knowledge")
	if err != nil {
		t.Fatal(err)
	}
	if id := pinned.Identity(); id.Revision != second || id.ObjectFormat != format || id.Prefix != "knowledge" {
		t.Fatalf("fixed identity = %+v", id)
	}
	working, err := OpenWorktree(ctx, repo, "knowledge", "knowledge")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { working.Close() })
	if id := working.Identity(); !id.BestEffort || id.Revision != "" || id.Prefix != "knowledge" {
		t.Fatalf("worktree identity = %+v", id)
	}

	testgit.Write(t, root, "knowledge/"+name, "third commit")
	testgit.Run(t, root, "add", "--", "knowledge/"+name)
	testgit.Run(t, root, "commit", "--quiet", "-m", "advance HEAD")
	testgit.Write(t, root, "knowledge/"+name, "staged")
	testgit.Run(t, root, "add", "--", "knowledge/"+name)
	testgit.Write(t, root, "knowledge/"+name, "dirty")
	historical, err := OpenGitTree(ctx, repo, "knowledge", first, "knowledge")
	if err != nil {
		t.Fatal(err)
	}
	fresh, err := OpenGitTree(ctx, repo, "knowledge", "", "knowledge")
	if err != nil {
		t.Fatal(err)
	}
	for _, check := range []struct {
		reader SnapshotReader
		want   string
	}{
		{reader: pinned, want: "first committed bytes"},
		{reader: historical, want: "first committed bytes"},
		{reader: fresh, want: "third commit"},
		{reader: working, want: "dirty"},
	} {
		data, err := check.reader.ReadFile(ctx, name)
		if err != nil || string(data.Bytes) != check.want || data.SHA256 != sha256.Sum256([]byte(check.want)) {
			t.Fatalf("%+v file = %q, %x, %v", check.reader.Identity(), data.Bytes, data.SHA256, err)
		}
	}

	for _, rev := range []string{"HEAD~1", first[:8], strings.Repeat("1", len(first))} {
		if _, err := OpenGitTree(ctx, repo, "knowledge", rev, "."); !errors.Is(err, gitlocal.ErrUnavailable) {
			t.Fatalf("revision %q: expected fail closed, got %v", rev, err)
		}
	}
	if _, err := OpenGitTree(ctx, repo, "knowledge", "", "link"); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("missing prefix: %v", err)
	}
	for _, reader := range []SnapshotReader{pinned, working} {
		for _, unsafe := range []string{"../private.md", "/private.md", ".git/config", "nested/../file", "a\\b"} {
			if _, err := reader.ReadFile(ctx, unsafe); !errors.Is(err, fs.ErrInvalid) {
				t.Fatalf("unsafe %q: %v", unsafe, err)
			}
		}
		for _, check := range []struct {
			name string
			want error
		}{
			{name: "link", want: ErrNotFile},
			{name: "link/private.md", want: ErrBoundary},
			{name: "module/not-visible.md", want: ErrBoundary},
			{name: "outside-scope.md", want: fs.ErrNotExist},
		} {
			if _, err := reader.ReadFile(ctx, check.name); !errors.Is(err, check.want) {
				t.Fatalf("path %q: got %v, want %v", check.name, err, check.want)
			}
		}
		names := []string{}
		err := reader.Walk(ctx, ".", func(entry Entry) error {
			names = append(names, entry.Path)
			return nil
		})
		want := []string{".", "link", "module", "nested", "nested/z.md", name}
		if reader.Identity().BestEffort {
			want = []string{".", "link", "module", "nested", "nested/z.md", "nested-repo", name}
		}
		if err != nil || !slices.Equal(names, want) {
			t.Fatalf("walk = %q, %v, want %q", names, err, want)
		}
		canceled, cancel := context.WithCancel(ctx)
		cancel()
		if _, err := reader.Stat(canceled, "."); !errors.Is(err, context.Canceled) {
			t.Fatalf("canceled stat: %v", err)
		}
	}
	gitlink, err := pinned.Stat(ctx, "module")
	if err != nil || gitlink.Kind != Gitlink || gitlink.OID != first {
		t.Fatalf("gitlink = %+v, %v", gitlink, err)
	}
	indexed, err := working.Stat(ctx, "module")
	if err != nil || indexed.Kind != Gitlink || indexed.OID != first {
		t.Fatalf("tracked worktree gitlink = %+v, %v", indexed, err)
	}
	if _, err := os.Stat(filepath.Join(root, "knowledge/MODULE")); err == nil {
		if _, err := working.ReadFile(ctx, "MODULE/not-visible.md"); !errors.Is(err, ErrBoundary) {
			t.Fatalf("case-insensitive Gitlink alias: %v", err)
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		t.Fatal(err)
	}
	nested, err := working.Stat(ctx, "nested-repo")
	if err != nil || nested.Kind != NestedRepository {
		t.Fatalf("nested worktree = %+v, %v", nested, err)
	}
}

func TestSnapshotLimits(t *testing.T) {
	ctx := t.Context()
	root := testgit.Init(t, "sha1")
	data := bytes.Repeat([]byte{'x'}, maxFileBytes+1)
	testgit.Write(t, root, "large", string(data))
	deep := strings.Repeat("a/", maxDepth+1) + "file"
	testgit.Write(t, root, deep, "deep")
	testgit.Run(t, root, "add", ".")
	testgit.Run(t, root, "commit", "--quiet", "-m", "large and deep")
	repo, err := gitlocal.Open(ctx, testgit.Path(t), root)
	if err != nil {
		t.Fatal(err)
	}
	tree, err := OpenGitTree(ctx, repo, "knowledge", "", ".")
	if err != nil {
		t.Fatal(err)
	}
	working, err := OpenWorktree(ctx, repo, "knowledge", ".")
	if err != nil {
		t.Fatal(err)
	}
	defer working.Close()
	for _, reader := range []SnapshotReader{tree, working} {
		content, err := reader.ReadFile(ctx, "large")
		if !errors.Is(err, ErrLimit) || content.Bytes != nil {
			t.Fatalf("overlimit file returned len %d, %v", len(content.Bytes), err)
		}
		if err := reader.Walk(ctx, ".", func(Entry) error { return nil }); !errors.Is(err, ErrLimit) {
			t.Fatalf("overlimit depth: %v", err)
		}
	}
}

func TestStagedTaskAndSnapshotContracts(t *testing.T) {
	ctx := t.Context()
	root := testgit.Init(t, "sha1")
	testgit.Write(t, root, "readme.md", "fixture")
	testgit.Run(t, root, "add", ".")
	testgit.Run(t, root, "commit", "--quiet", "-m", "before task")
	repo, err := gitlocal.Open(ctx, testgit.Path(t), root)
	if err != nil {
		t.Fatal(err)
	}
	before, err := OpenGitTree(ctx, repo, "knowledge", "", ".")
	if err != nil {
		t.Fatal(err)
	}
	contracts, err := v2.Compile()
	if err != nil {
		t.Fatal(err)
	}
	record := v2.TaskInitRecord{
		SchemaVersion: v2.Version, TaskSlug: "001-fix-points", Title: "fix-points", SourceType: "unspecified",
		Status: "in_progress", Stages: []string{}, Repositories: []v2.TaskRepository{},
	}
	data, err := json.Marshal(record)
	if err != nil {
		t.Fatal(err)
	}
	if err := contracts.Validate(v2.Iteration, data); err != nil {
		t.Fatal(err)
	}
	parent, err := atomicfs.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	defer parent.Close()
	err = parent.PublishDirectory(record.TaskSlug, map[string][]byte{
		"iteration.json": data, "00-index.md": []byte("# Task"), "00-knowledge-changes.md": []byte("# Changes"),
	})
	if err != nil {
		t.Fatal(err)
	}
	const name = "001-fix-points/iteration.json"
	if _, err := before.ReadFile(ctx, name); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("uncommitted task appeared in old baseline: %v", err)
	}
	testgit.Run(t, root, "add", "--", record.TaskSlug)
	testgit.Run(t, root, "commit", "--quiet", "-m", "publish task")
	committed, err := OpenGitTree(ctx, repo, "knowledge", "", ".")
	if err != nil {
		t.Fatal(err)
	}
	working, err := OpenWorktree(ctx, repo, "knowledge", ".")
	if err != nil {
		t.Fatal(err)
	}
	defer working.Close()
	testgit.Write(t, root, name, strings.Replace(string(data), `"schema_version":2`, `"schema_version":3`, 1))
	valid, err := committed.ReadFile(ctx, name)
	if err != nil {
		t.Fatal(err)
	}
	if err := contracts.Validate(v2.Iteration, valid.Bytes); err != nil {
		t.Fatalf("committed snapshot task schema: %v", err)
	}
	dirty, err := working.ReadFile(ctx, name)
	if err != nil {
		t.Fatal(err)
	}
	if err := contracts.Validate(v2.Iteration, dirty.Bytes); err == nil {
		t.Fatal("worktree validation accepted a future schema version")
	}
}

func TestWorktreeWalkIgnoresVanishingEntriesAndKeepsBoundaries(t *testing.T) {
	ctx := t.Context()
	root := testgit.Init(t, "sha1")
	testgit.Write(t, root, "decisions/ADR-001.md", "# ADR-001\n")
	testgit.Write(t, root, "decisions/ADR-001.meta.json", "{}\n")
	testgit.Run(t, root, "add", ".")
	testgit.Run(t, root, "commit", "--quiet", "-m", "initial decisions")

	repo, err := gitlocal.Open(ctx, testgit.Path(t), root)
	if err != nil {
		t.Fatal(err)
	}
	working, err := OpenWorktree(ctx, repo, "knowledge", ".")
	if err != nil {
		t.Fatal(err)
	}
	defer working.Close()

	t.Run("tolerates concurrent ephemeral stage files disappearing during Walk", func(t *testing.T) {
		decisionsDir := filepath.Join(root, "decisions")
		stop := make(chan struct{})
		var wg sync.WaitGroup
		for worker := range 2 {
			wg.Add(1)
			go func(id int) {
				defer wg.Done()
				for seq := 0; ; seq++ {
					select {
					case <-stop:
						return
					default:
					}
					stage := filepath.Join(decisionsDir, fmt.Sprintf(".ket-stage-%02d-%06d", id, seq))
					if err := os.WriteFile(stage, []byte("tmp"), 0o600); err == nil {
						_ = os.Remove(stage)
					}
				}
			}(worker)
		}
		defer func() {
			close(stop)
			wg.Wait()
		}()

		for range 200 {
			seen := map[string]Kind{}
			err := working.Walk(ctx, "decisions", func(entry Entry) error {
				seen[entry.Path] = entry.Kind
				return nil
			})
			if err != nil {
				t.Fatalf("Walk failed under concurrent ephemeral files: %v", err)
			}
			if seen["decisions"] != Directory || seen["decisions/ADR-001.md"] != File || seen["decisions/ADR-001.meta.json"] != File {
				t.Fatalf("Walk missed stable entries: %+v", seen)
			}
		}
	})

	t.Run("preserves dangling symlinks and path boundary errors", func(t *testing.T) {
		outside := t.TempDir()
		dangling := filepath.Join(root, "decisions/dangling-link")
		if err := os.Symlink(filepath.Join(outside, "does-not-exist"), dangling); err != nil {
			t.Fatal(err)
		}
		defer os.Remove(dangling)

		linkDir := filepath.Join(root, "linked-dir")
		if err := os.Symlink(outside, linkDir); err != nil {
			t.Fatal(err)
		}
		defer os.Remove(linkDir)

		seen := map[string]Kind{}
		if err := working.Walk(ctx, "decisions", func(entry Entry) error {
			seen[entry.Path] = entry.Kind
			return nil
		}); err != nil {
			t.Fatalf("Walk with dangling symlink failed: %v", err)
		}
		if seen["decisions/dangling-link"] != Symlink {
			t.Fatalf("dangling symlink kind = %q, want %q", seen["decisions/dangling-link"], Symlink)
		}
		if err := working.Walk(ctx, "linked-dir/sub", func(Entry) error { return nil }); !errors.Is(err, ErrBoundary) {
			t.Fatalf("Walk across symlink dir = %v, want ErrBoundary", err)
		}
		if err := working.Walk(ctx, "missing-dir", func(Entry) error { return nil }); !errors.Is(err, fs.ErrNotExist) {
			t.Fatalf("Walk missing root = %v, want fs.ErrNotExist", err)
		}
	})
}

func BenchmarkSnapshotWalk(b *testing.B) {
	ctx := b.Context()
	root := testgit.Init(b, "sha1")
	for i := range 1000 {
		name := fmt.Sprintf("domain-%02d/doc-%03d.md", i/100, i)
		testgit.Write(b, root, name, "# Knowledge fixture\n")
	}
	testgit.Run(b, root, "add", ".")
	testgit.Run(b, root, "commit", "--quiet", "-m", "1000 fixture files")
	repo, err := gitlocal.Open(ctx, testgit.Path(b), root)
	if err != nil {
		b.Fatal(err)
	}
	b.Run("GitNewReader", func(b *testing.B) {
		for b.Loop() {
			reader, err := OpenGitTree(ctx, repo, "knowledge", "", ".")
			if err != nil {
				b.Fatal(err)
			}
			benchmarkWalk(b, reader)
		}
		b.ReportMetric(13, "git-procs/op")
	})
	b.Run("GitReusedReader", func(b *testing.B) {
		reader, err := OpenGitTree(ctx, repo, "knowledge", "", ".")
		if err != nil {
			b.Fatal(err)
		}
		benchmarkWalk(b, reader)
		for b.Loop() {
			benchmarkWalk(b, reader)
		}
		b.ReportMetric(11, "git-procs/op")
	})
	b.Run("WorktreeNewReader", func(b *testing.B) {
		for b.Loop() {
			reader, err := OpenWorktree(ctx, repo, "knowledge", ".")
			if err != nil {
				b.Fatal(err)
			}
			benchmarkWalk(b, reader)
			if err := reader.Close(); err != nil {
				b.Fatal(err)
			}
		}
		b.ReportMetric(1, "git-procs/op")
	})
	b.Run("WorktreeReusedReader", func(b *testing.B) {
		reader, err := OpenWorktree(ctx, repo, "knowledge", ".")
		if err != nil {
			b.Fatal(err)
		}
		defer reader.Close()
		benchmarkWalk(b, reader)
		for b.Loop() {
			benchmarkWalk(b, reader)
		}
		b.ReportMetric(0, "git-procs/op")
	})
}

func benchmarkWalk(b *testing.B, reader SnapshotReader) {
	b.Helper()
	files := 0
	err := reader.Walk(b.Context(), ".", func(entry Entry) error {
		if entry.Kind == File {
			files++
		}
		return nil
	})
	if err != nil || files != 1000 {
		b.Fatalf("walk visited %d files: %v", files, err)
	}
}
