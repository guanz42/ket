package gitlocal

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"ket/internal/testgit"
)

func TestListTreeFilesAndReadBlobs(t *testing.T) {
	dir := testgit.Init(t, "sha1")
	testgit.Write(t, dir, "a/hello.sql", "CREATE TABLE points_ledger (id INT);\n")
	testgit.Write(t, dir, "b/with space.go", "package b\n")
	testgit.Write(t, dir, "c/large.txt", string(bytes.Repeat([]byte("x"), 1024)))
	if err := os.Symlink("a/hello.sql", filepath.Join(dir, "link.sql")); err != nil {
		t.Fatal(err)
	}
	testgit.Run(t, dir, "add", "-A")
	testgit.Run(t, dir, "commit", "-qm", "initial")
	head := testgit.Run(t, dir, "rev-parse", "HEAD")
	// Add a gitlink entry in a second commit to verify gitlinks are skipped.
	testgit.Run(t, dir, "update-index", "--add", "--cacheinfo", "160000,"+head+",submod")
	testgit.Run(t, dir, "commit", "-qm", "with gitlink")

	repo, err := Open(t.Context(), testgit.Path(t), dir)
	if err != nil {
		t.Fatal(err)
	}
	commit, tree, err := repo.Resolve(t.Context(), "")
	if err != nil {
		t.Fatal(err)
	}
	if commit == "" || tree == "" {
		t.Fatalf("empty commit/tree: %q %q", commit, tree)
	}

	var blobs []TreeBlob
	err = repo.ListTreeFiles(t.Context(), tree, func(b TreeBlob) error {
		blobs = append(blobs, b)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(blobs) != 3 {
		t.Fatalf("got %d regular blobs, want 3 (symlinks/gitlinks must be skipped): %+v", len(blobs), blobs)
	}
	if blobs[0].Path != "a/hello.sql" || blobs[1].Path != "b/with space.go" || blobs[2].Path != "c/large.txt" {
		t.Fatalf("unexpected blob order/paths: %+v", blobs)
	}
	if blobs[2].Size != 1024 {
		t.Fatalf("large.txt size = %d, want 1024", blobs[2].Size)
	}

	read := map[string]string{}
	err = repo.ReadBlobs(t.Context(), blobs[:2], 512, func(b TreeBlob, data []byte) error {
		read[b.Path] = string(data)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if read["a/hello.sql"] != "CREATE TABLE points_ledger (id INT);\n" {
		t.Fatalf("unexpected hello.sql content: %q", read["a/hello.sql"])
	}
	if read["b/with space.go"] != "package b\n" {
		t.Fatalf("unexpected with space.go content: %q", read["b/with space.go"])
	}

	// Exceeding maxFileBytes in ReadBlobs must return ErrLimit.
	err = repo.ReadBlobs(t.Context(), blobs[2:], 512, func(b TreeBlob, data []byte) error {
		return nil
	})
	if err == nil {
		t.Fatal("expected error when blob exceeds maxFileBytes")
	}
}
