package snapshot

import (
	"context"
	"crypto/sha256"
	"errors"
	"io/fs"
	"path"
	"strings"

	"ket/internal/pathguard"
)

const (
	maxFileBytes = 4 << 20
	maxTreeBytes = 8 << 20
	maxEntries   = 20_000
	maxDepth     = 32
)

var (
	ErrLimit    = errors.New("snapshot resource limit exceeded")
	ErrNotFile  = errors.New("snapshot entry is not a regular file")
	ErrBoundary = errors.New("snapshot path crosses a link or repository boundary")
)

type Kind string

const (
	File             Kind = "file"
	Directory        Kind = "directory"
	Symlink          Kind = "symlink"
	Gitlink          Kind = "gitlink"
	NestedRepository Kind = "nested_repository"
	Special          Kind = "special"
)

type Entry struct {
	Path string
	Kind Kind
	OID  string
}

type Identity struct {
	Repository   string
	Source       string
	Revision     string
	WorktreeRoot string
	Prefix       string
	ObjectFormat string
	BestEffort   bool
}

type SnapshotReader interface {
	ReadFile(ctx context.Context, name string) (Content, error)
	ReadFileLimit(ctx context.Context, name string, limit int) (Content, error)
	Stat(ctx context.Context, name string) (Entry, error)
	Walk(ctx context.Context, root string, visit func(Entry) error) error
	Identity() Identity
}

type Content struct {
	Bytes  []byte
	SHA256 [sha256.Size]byte
}

func checkPath(ctx context.Context, op, name string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if !pathguard.Valid(name) {
		return &fs.PathError{Op: op, Path: name, Err: fs.ErrInvalid}
	}
	return nil
}

func walk(
	ctx context.Context,
	root Entry,
	list func(context.Context, Entry) ([]Entry, error),
	visit func(Entry) error,
) error {
	count := 0
	var descend func(Entry) error
	descend = func(entry Entry) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		count++
		if count > maxEntries || exceedsDepth(entry.Path) {
			return ErrLimit
		}
		if err := visit(entry); err != nil {
			if err == fs.SkipDir && entry.Kind == Directory {
				return nil
			}
			return err
		}
		if entry.Kind != Directory {
			return nil
		}
		children, err := list(ctx, entry)
		if err != nil {
			return err
		}
		for _, child := range children {
			if err := descend(child); err != nil {
				return err
			}
		}
		return nil
	}
	return descend(root)
}

func entryPath(parent, name string) (string, error) {
	if !pathguard.Valid(name) || path.Base(name) != name || name == "." {
		return "", &fs.PathError{Op: "list", Path: name, Err: fs.ErrInvalid}
	}
	return path.Join(parent, name), nil
}

func exceedsDepth(name string) bool { return strings.Count(name, "/") >= maxDepth }
