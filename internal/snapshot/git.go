package snapshot

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"slices"
	"strings"
	"sync"

	"ket/internal/gitlocal"
)

var _ SnapshotReader = (*GitTreeReader)(nil)

type GitTreeReader struct {
	repo     *gitlocal.Repository
	identity Identity
	root     Entry
	cache    *treeCache
}

type treeCache struct {
	mu      sync.Mutex
	entries int
	lists   map[Entry][]Entry
}

func OpenGitTree(ctx context.Context, repo *gitlocal.Repository, repoID, rev, prefix string) (*GitTreeReader, error) {
	if err := checkPath(ctx, "open Git prefix", prefix); err != nil {
		return nil, err
	}
	commit, tree, err := repo.Resolve(ctx, rev)
	if err != nil {
		return nil, err
	}
	reader := &GitTreeReader{
		repo: repo,
		identity: Identity{
			Repository: repoID, Source: "git_tree", Revision: commit, Prefix: ".", ObjectFormat: repo.Format,
		},
		root:  Entry{Path: ".", Kind: Directory, OID: tree},
		cache: &treeCache{lists: map[Entry][]Entry{}},
	}
	if prefix == "." {
		return reader, nil
	}
	return reader.Subtree(ctx, prefix)
}

func (r *GitTreeReader) Subtree(ctx context.Context, prefix string) (*GitTreeReader, error) {
	root, err := r.Stat(ctx, prefix)
	if err != nil {
		return nil, err
	}
	if root.Kind != Directory {
		return nil, &fs.PathError{Op: "open Git prefix", Path: prefix, Err: ErrBoundary}
	}
	child := *r
	if prefix != "." {
		if child.identity.Prefix == "." {
			child.identity.Prefix = prefix
		} else {
			child.identity.Prefix += "/" + prefix
		}
	}
	child.root = Entry{Path: ".", Kind: Directory, OID: root.OID}
	return &child, nil
}

func (r *GitTreeReader) Identity() Identity { return r.identity }

func (r *GitTreeReader) ReadFile(ctx context.Context, name string) (Content, error) {
	return r.ReadFileLimit(ctx, name, maxFileBytes)
}

func (r *GitTreeReader) ReadFileLimit(ctx context.Context, name string, limit int) (Content, error) {
	entry, err := r.Stat(ctx, name)
	if err != nil {
		return Content{}, err
	}
	if entry.Kind != File {
		return Content{}, &fs.PathError{Op: "read", Path: name, Err: ErrNotFile}
	}
	data, err := r.repo.Blob(ctx, entry.OID, min(limit, maxFileBytes))
	if errors.Is(err, gitlocal.ErrLimit) {
		err = ErrLimit
	}
	if err != nil {
		return Content{}, &fs.PathError{Op: "read", Path: name, Err: err}
	}
	return Content{Bytes: data, SHA256: sha256.Sum256(data)}, nil
}

func (r *GitTreeReader) Stat(ctx context.Context, name string) (Entry, error) {
	if err := checkPath(ctx, "stat", name); err != nil {
		return Entry{}, err
	}
	if exceedsDepth(name) {
		return Entry{}, ErrLimit
	}
	current := r.root
	if name == "." {
		return current, nil
	}
	for part := range strings.SplitSeq(name, "/") {
		if current.Kind != Directory {
			return Entry{}, &fs.PathError{Op: "stat", Path: name, Err: ErrBoundary}
		}
		children, err := r.list(ctx, current)
		if err != nil {
			return Entry{}, err
		}
		want, err := entryPath(current.Path, part)
		if err != nil {
			return Entry{}, err
		}
		i, found := slices.BinarySearchFunc(children, want, func(entry Entry, name string) int {
			return strings.Compare(entry.Path, name)
		})
		if !found {
			return Entry{}, &fs.PathError{Op: "stat", Path: name, Err: fs.ErrNotExist}
		}
		current = children[i]
	}
	return current, nil
}

func (r *GitTreeReader) Walk(ctx context.Context, root string, visit func(Entry) error) error {
	entry, err := r.Stat(ctx, root)
	if err != nil {
		return err
	}
	return walk(ctx, entry, r.list, visit)
}

func (r *GitTreeReader) list(ctx context.Context, parent Entry) ([]Entry, error) {
	r.cache.mu.Lock()
	cached, ok := r.cache.lists[parent]
	r.cache.mu.Unlock()
	if ok {
		return cached, nil
	}
	entries, err := r.loadTree(ctx, parent)
	if err != nil {
		return nil, err
	}
	r.cache.mu.Lock()
	defer r.cache.mu.Unlock()
	// Bound memory even when callers ask for many independent subtrees.
	if _, exists := r.cache.lists[parent]; !exists && r.cache.entries+len(entries)+1 <= maxEntries {
		r.cache.entries += len(entries) + 1
		r.cache.lists[parent] = entries
	}
	return entries, nil
}

func (r *GitTreeReader) loadTree(ctx context.Context, parent Entry) ([]Entry, error) {
	data, err := r.repo.Tree(ctx, parent.OID, maxTreeBytes)
	if errors.Is(err, gitlocal.ErrLimit) {
		err = ErrLimit
	}
	if err != nil {
		return nil, &fs.PathError{Op: "list", Path: parent.Path, Err: err}
	}
	count := bytes.Count(data, []byte{0})
	if count > maxEntries {
		return nil, ErrLimit
	}
	entries := make([]Entry, 0, count)
	for len(data) != 0 {
		record, rest, terminated := bytes.Cut(data, []byte{0})
		meta, name, found := bytes.Cut(record, []byte{'\t'})
		fields := strings.Fields(string(meta))
		if !terminated || !found || len(fields) != 3 {
			return nil, fmt.Errorf("%w: invalid Git tree record", gitlocal.ErrUnavailable)
		}
		oid := fields[2]
		if !r.repo.ValidOID(oid) {
			return nil, fmt.Errorf("%w: invalid Git tree record object ID", gitlocal.ErrUnavailable)
		}
		var kind Kind
		switch fields[0] + " " + fields[1] {
		case "100644 blob", "100755 blob":
			kind = File
		case "040000 tree":
			kind = Directory
		case "120000 blob":
			kind = Symlink
		case "160000 commit":
			kind = Gitlink
		default:
			return nil, fmt.Errorf("%w: unsupported Git tree mode %q", gitlocal.ErrUnavailable, fields[0])
		}
		nameInSnapshot, err := entryPath(parent.Path, string(name))
		if err != nil {
			return nil, err
		}
		entries = append(entries, Entry{Path: nameInSnapshot, Kind: kind, OID: oid})
		data = rest
	}
	slices.SortFunc(entries, func(a, b Entry) int { return strings.Compare(a.Path, b.Path) })
	return entries, nil
}
