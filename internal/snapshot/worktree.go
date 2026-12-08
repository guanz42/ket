//go:build darwin || linux

package snapshot

import (
	"context"
	"crypto/sha256"
	"errors"
	"io"
	"io/fs"
	"os"
	"path"
	"slices"
	"strings"

	"golang.org/x/sys/unix"

	"ket/internal/gitlocal"
	"ket/internal/pathguard"
)

var _ SnapshotReader = (*WorktreeReader)(nil)

type WorktreeReader struct {
	root          *os.File
	identity      Identity
	gitlinks      map[string]string
	gitlinkInodes map[fileIdentity]string
}

func OpenWorktree(ctx context.Context, repo *gitlocal.Repository, repoID, prefix string) (*WorktreeReader, error) {
	if err := checkPath(ctx, "open worktree prefix", prefix); err != nil {
		return nil, err
	}
	if exceedsDepth(prefix) {
		return nil, ErrLimit
	}
	links, err := repo.IndexGitlinks(ctx)
	if err != nil {
		return nil, err
	}
	base, err := pathguard.OpenRoot(repo.Root())
	if err != nil {
		return nil, err
	}
	r := &WorktreeReader{
		root: base, gitlinks: links, gitlinkInodes: map[fileIdentity]string{},
		identity: Identity{
			Repository: repoID, Source: "worktree", WorktreeRoot: repo.Root(),
			Prefix: ".", ObjectFormat: repo.Format, BestEffort: true,
		},
	}
	if err := r.indexGitlinkDirectories(ctx); err != nil {
		base.Close()
		return nil, err
	}
	if prefix != "." {
		scoped, err := r.openDir(prefix)
		base.Close()
		if err != nil {
			return nil, err
		}
		r.root = scoped
		r.identity.Prefix = prefix
	}
	return r, nil
}

func (r *WorktreeReader) Close() error { return r.root.Close() }

func (r *WorktreeReader) Identity() Identity { return r.identity }

func (r *WorktreeReader) ReadFile(ctx context.Context, name string) (Content, error) {
	return r.ReadFileLimit(ctx, name, maxFileBytes)
}

func (r *WorktreeReader) ReadFileLimit(ctx context.Context, name string, limit int) (Content, error) {
	limit = min(limit, maxFileBytes)
	if err := checkPath(ctx, "read", name); err != nil {
		return Content{}, err
	}
	if exceedsDepth(name) {
		return Content{}, ErrLimit
	}
	parent, err := r.openDir(path.Dir(name))
	if err != nil {
		return Content{}, err
	}
	defer parent.Close()
	entry, err := r.entry(parent, path.Base(name), name)
	if err != nil {
		return Content{}, err
	}
	if entry.Kind != File {
		return Content{}, &fs.PathError{Op: "read", Path: name, Err: ErrNotFile}
	}
	file, err := openAt(parent, path.Base(name), unix.O_RDONLY|unix.O_NONBLOCK)
	if err != nil {
		return Content{}, err
	}
	defer file.Close()

	info, err := file.Stat()
	if err != nil {
		return Content{}, err
	}
	if !info.Mode().IsRegular() {
		return Content{}, &fs.PathError{Op: "read", Path: name, Err: ErrNotFile}
	}
	if info.Size() > int64(limit) {
		return Content{}, ErrLimit
	}
	data, err := io.ReadAll(io.LimitReader(file, int64(limit)+1))
	if err != nil {
		return Content{}, err
	}
	if len(data) > limit {
		return Content{}, ErrLimit
	}
	if err := ctx.Err(); err != nil {
		return Content{}, err
	}
	return Content{Bytes: data, SHA256: sha256.Sum256(data)}, nil
}

func (r *WorktreeReader) Stat(ctx context.Context, name string) (Entry, error) {
	if err := checkPath(ctx, "stat", name); err != nil {
		return Entry{}, err
	}
	if name == "." {
		return Entry{Path: ".", Kind: Directory}, nil
	}
	if exceedsDepth(name) {
		return Entry{}, ErrLimit
	}
	dir, err := r.openDir(path.Dir(name))
	if err != nil {
		return Entry{}, err
	}
	defer dir.Close()
	return r.entry(dir, path.Base(name), name)
}

func (r *WorktreeReader) Walk(ctx context.Context, root string, visit func(Entry) error) error {
	entry, err := r.Stat(ctx, root)
	if err != nil {
		return err
	}
	return walk(ctx, entry, r.list, visit)
}

func (r *WorktreeReader) list(ctx context.Context, parent Entry) ([]Entry, error) {
	dir, err := r.openDir(parent.Path)
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	names, err := dir.Readdirnames(maxEntries + 2)
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, err
	}
	if len(names) > maxEntries+1 {
		return nil, ErrLimit
	}
	slices.Sort(names)
	entries := make([]Entry, 0, len(names))
	for _, name := range names {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if strings.EqualFold(name, ".git") {
			continue
		}
		child, err := entryPath(parent.Path, name)
		if err != nil {
			return nil, err
		}
		entry, err := r.entry(dir, name, child)
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				// Best-effort worktree walk: ignore entries removed or renamed
				// (such as concurrent atomicfs .ket-stage-* files) between
				// Readdirnames and Fstatat/openAt.
				continue
			}
			return nil, err
		}
		entries = append(entries, entry)
	}
	return entries, nil
}

func (r *WorktreeReader) openDir(name string) (*os.File, error) {
	dir, err := openAt(r.root, ".", unix.O_RDONLY|unix.O_DIRECTORY)
	if err != nil || name == "." {
		return dir, err
	}
	repoPath := r.identity.Prefix
	for part := range strings.SplitSeq(name, "/") {
		repoPath = path.Join(repoPath, part)
		if _, tracked := r.gitlinks[repoPath]; tracked {
			dir.Close()
			return nil, &fs.PathError{Op: "open", Path: name, Err: ErrBoundary}
		}
		next, err := openAt(dir, part, unix.O_RDONLY|unix.O_DIRECTORY)
		dir.Close()
		if err != nil {
			return nil, err
		}
		kind, _, err := r.directoryKind(next)
		if err != nil || kind != Directory {
			next.Close()
			if err != nil {
				return nil, err
			}
			return nil, &fs.PathError{Op: "open", Path: name, Err: ErrBoundary}
		}
		dir = next
	}
	return dir, nil
}

func (r *WorktreeReader) entry(parent *os.File, name, fullPath string) (Entry, error) {
	if oid, tracked := r.gitlinks[path.Join(r.identity.Prefix, fullPath)]; tracked {
		return Entry{Path: fullPath, Kind: Gitlink, OID: oid}, nil
	}
	entry := Entry{Path: fullPath, Kind: Special}
	var stat unix.Stat_t
	err := unix.Fstatat(int(parent.Fd()), name, &stat, unix.AT_SYMLINK_NOFOLLOW)
	if err != nil {
		return Entry{}, &fs.PathError{Op: "stat", Path: fullPath, Err: err}
	}
	switch stat.Mode & unix.S_IFMT {
	case unix.S_IFREG:
		entry.Kind = File
	case unix.S_IFLNK:
		entry.Kind = Symlink
	case unix.S_IFDIR:
		dir, err := openAt(parent, name, unix.O_RDONLY|unix.O_DIRECTORY)
		if err != nil {
			return Entry{}, err
		}
		defer dir.Close()
		kind, oid, err := r.directoryKind(dir)
		if err != nil {
			return Entry{}, err
		}
		entry.Kind, entry.OID = kind, oid
	}
	return entry, nil
}

type fileIdentity struct {
	device uint64
	inode  uint64
}

func directoryIdentity(dir *os.File) (fileIdentity, error) {
	var info unix.Stat_t
	err := unix.Fstat(int(dir.Fd()), &info)
	return fileIdentity{device: uint64(info.Dev), inode: uint64(info.Ino)}, err
}

func (r *WorktreeReader) indexGitlinkDirectories(ctx context.Context) error {
	// A case-insensitive volume can resolve a spelling that differs from the Git index.
	for name, oid := range r.gitlinks {
		if err := ctx.Err(); err != nil {
			return err
		}
		parent, err := r.openDir(path.Dir(name))
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) || errors.Is(err, ErrBoundary) {
				continue
			}
			return err
		}
		dir, err := openAt(parent, path.Base(name), unix.O_RDONLY|unix.O_DIRECTORY)
		parent.Close()
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) || errors.Is(err, ErrBoundary) {
				continue
			}
			return err
		}
		id, err := directoryIdentity(dir)
		dir.Close()
		if err != nil {
			return err
		}
		if other, exists := r.gitlinkInodes[id]; exists && other != oid {
			oid = ""
		}
		r.gitlinkInodes[id] = oid
	}
	return nil
}

func (r *WorktreeReader) directoryKind(dir *os.File) (Kind, string, error) {
	if len(r.gitlinkInodes) != 0 {
		id, err := directoryIdentity(dir)
		if err != nil {
			return "", "", err
		}
		if oid, tracked := r.gitlinkInodes[id]; tracked {
			return Gitlink, oid, nil
		}
	}
	nested, err := hasGitMarker(dir)
	if nested {
		return NestedRepository, "", nil
	}
	return Directory, "", err
}

func hasGitMarker(dir *os.File) (bool, error) {
	var stat unix.Stat_t
	err := unix.Fstatat(int(dir.Fd()), ".git", &stat, unix.AT_SYMLINK_NOFOLLOW)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	return err == nil, err
}

func openAt(parent *os.File, name string, flags int) (*os.File, error) {
	fd, err := unix.Openat(int(parent.Fd()), name, flags|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if errors.Is(err, unix.ELOOP) || errors.Is(err, unix.ENOTDIR) {
		err = ErrBoundary
	}
	if err != nil {
		return nil, &fs.PathError{Op: "open", Path: name, Err: err}
	}
	return os.NewFile(uintptr(fd), name), nil
}
