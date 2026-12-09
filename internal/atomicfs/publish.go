//go:build darwin || linux

package atomicfs

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/unix"

	"ket/internal/pathguard"
)

const (
	stagePrefix = ".ket-stage-"
	lockPrefix  = ".ket-lock-"
	maxBytes    = 4 << 20
)

var (
	ErrUnsupported = errors.New("filesystem lacks required atomic operation")
	ErrUnsafe      = errors.New("unsafe filesystem entry")
)

type Directory struct {
	dir *os.File
}

func Open(parent string) (*Directory, error) {
	dir, err := pathguard.OpenRoot(parent)
	if err != nil {
		return nil, err
	}
	return &Directory{dir: dir}, nil
}

func OpenCanonical(parent string) (*Directory, error) {
	if !filepath.IsAbs(parent) {
		return nil, fs.ErrInvalid
	}
	parent, err := filepath.EvalSymlinks(parent)
	if err != nil {
		return nil, err
	}
	dir, err := os.Open("/")
	if err != nil {
		return nil, err
	}
	for part := range strings.SplitSeq(strings.TrimPrefix(filepath.Clean(parent), "/"), "/") {
		if part == "" {
			continue
		}
		next, err := openDirectory(dir, part)
		dir.Close()
		if err != nil {
			return nil, err
		}
		dir = next
	}
	return &Directory{dir: dir}, nil
}

func openDirectory(parent *os.File, name string) (*os.File, error) {
	flags := unix.O_RDONLY | unix.O_DIRECTORY | unix.O_NOFOLLOW | unix.O_CLOEXEC
	fd, err := unix.Openat(int(parent.Fd()), name, flags, 0)
	if errors.Is(err, unix.ENOTDIR) || errors.Is(err, unix.ELOOP) {
		err = ErrUnsafe
	}
	if err != nil {
		return nil, &fs.PathError{Op: "open publication directory", Path: name, Err: err}
	}
	return os.NewFile(uintptr(fd), name), nil
}

// Subdirectory traverses one component at a time and keeps publication relative to open descriptors.
func (d *Directory) Subdirectory(name string, create bool) (*Directory, error) {
	return d.subdirectory(name, create, 0o755)
}

func (d *Directory) PrivateSubdirectory(name string, create bool) (*Directory, error) {
	return d.subdirectory(name, create, 0o700)
}

func (d *Directory) subdirectory(name string, create bool, mode fs.FileMode) (*Directory, error) {
	if !pathguard.Valid(name) {
		return nil, fs.ErrInvalid
	}
	if name == "." {
		if mode == 0o700 {
			return nil, fs.ErrInvalid
		}
		dir, err := openDirectory(d.dir, ".")
		if err != nil {
			return nil, err
		}
		return &Directory{dir: dir}, nil
	}
	current := d
	for part := range strings.SplitSeq(name, "/") {
		dir, err := openDirectory(current.dir, part)
		if create && errors.Is(err, fs.ErrNotExist) {
			err = unix.Mkdirat(int(current.dir.Fd()), part, uint32(mode))
			if err == nil || errors.Is(err, fs.ErrExist) {
				dir, err = openDirectory(current.dir, part)
			}
		}
		if current != d {
			current.Close()
		}
		if err != nil {
			return nil, err
		}
		var stat unix.Stat_t
		err = unix.Fstatat(int(dir.Fd()), ".git", &stat, unix.AT_SYMLINK_NOFOLLOW)
		if !errors.Is(err, fs.ErrNotExist) {
			dir.Close()
			return nil, fmt.Errorf("%w: cannot publish through a Git boundary at %q", ErrUnsafe, name)
		}
		current = &Directory{dir: dir}
		if mode == 0o700 {
			if err := current.checkPrivate(); err != nil {
				current.Close()
				return nil, err
			}
		}
	}
	return current, nil
}

func (d *Directory) Close() error { return d.dir.Close() }

func (d *Directory) PublishFile(name string, data []byte) error {
	if !validLeaf(name) {
		return fs.ErrInvalid
	}
	return d.save(name, data, false)
}

func (d *Directory) PublishFilePair(firstName string, firstData []byte, secondName string, secondData []byte) error {
	if !validLeaf(firstName) || !validLeaf(secondName) || strings.EqualFold(firstName, secondName) {
		return fs.ErrInvalid
	}
	if len(firstData) > maxBytes || len(secondData) > maxBytes {
		return fmt.Errorf("publication file exceeds %d bytes", maxBytes)
	}
	if err := d.save(firstName, firstData, false); err != nil {
		return err
	}
	if err := d.save(secondName, secondData, false); err != nil {
		_ = unix.Unlinkat(int(d.dir.Fd()), firstName, 0)
		return err
	}
	return nil
}

func (d *Directory) PublishDirectory(name string, files map[string][]byte) error {
	if !validLeaf(name) || len(files) == 0 {
		return fs.ErrInvalid
	}
	for leaf := range files {
		if !validLeaf(leaf) {
			return fs.ErrInvalid
		}
	}
	parent := int(d.dir.Fd())
	stage := tempName()
	if err := unix.Mkdirat(parent, stage, 0o700); err != nil {
		return err
	}
	defer unix.Unlinkat(parent, stage, unix.AT_REMOVEDIR)
	fd, err := unix.Openat(parent, stage, unix.O_DIRECTORY|unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return err
	}
	dir := os.NewFile(uintptr(fd), stage)
	defer dir.Close()
	published := false
	defer func() {
		if !published {
			for leaf := range files {
				_ = unix.Unlinkat(fd, leaf, 0)
			}
		}
	}()
	for leaf, data := range files {
		if err := writeNew(fd, leaf, data); err != nil {
			return err
		}
	}
	if err := dir.Sync(); err != nil {
		return err
	}
	if err := publishExclusive(parent, stage, name); err != nil {
		return err
	}
	published = true
	return nil
}

func (d *Directory) save(name string, data []byte, replace bool) error {
	fd := int(d.dir.Fd())
	stage := tempName()
	err := writeNew(fd, stage, data)
	if errors.Is(err, fs.ErrExist) {
		return err
	}
	defer unix.Unlinkat(fd, stage, 0)
	if err != nil {
		return err
	}
	if replace {
		return unix.Renameat(fd, stage, fd, name)
	}
	return publishExclusive(fd, stage, name)
}

func writeNew(parent int, name string, data []byte) error {
	if len(data) > maxBytes {
		return fmt.Errorf("publication file exceeds %d bytes", maxBytes)
	}
	flags := unix.O_WRONLY | unix.O_CREAT | unix.O_EXCL | unix.O_NOFOLLOW | unix.O_CLOEXEC
	fd, err := unix.Openat(parent, name, flags, 0o600)
	if err != nil {
		return err
	}
	file := os.NewFile(uintptr(fd), name)
	_, writeErr := file.Write(data)
	var syncErr error
	if writeErr == nil {
		syncErr = file.Sync()
	}
	return errors.Join(writeErr, syncErr, file.Close())
}

func validLeaf(name string) bool {
	folded := strings.ToLower(name)
	reserved := strings.HasPrefix(folded, stagePrefix) || strings.HasPrefix(folded, lockPrefix)
	return !reserved && name != "." && !strings.Contains(name, "/") && pathguard.Valid(name)
}

func tempName() string {
	var nonce [16]byte
	rand.Read(nonce[:])
	return stagePrefix + hex.EncodeToString(nonce[:])
}

func publishExclusive(parent int, source, target string) error {
	err := renameExclusive(parent, source, target)
	if errors.Is(err, unix.ENOTEMPTY) {
		return fs.ErrExist
	}
	if errors.Is(err, unix.ENOSYS) || errors.Is(err, unix.ENOTSUP) ||
		errors.Is(err, unix.EINVAL) || errors.Is(err, unix.EXDEV) {
		return fmt.Errorf("%w: %w", ErrUnsupported, err)
	}
	return err
}

// Lock serializes publication decisions on this directory until Close.
func (d *Directory) Lock(ctx context.Context) error {
	return lockExclusive(ctx, d.dir)
}

// Names lists entries in the opened directory, relative to its descriptor.
func (d *Directory) Names(limit int) ([]string, error) {
	// Open the listing after locking so filesystems that cache directory entries on open see prior publications.
	listing, err := openDirectory(d.dir, ".")
	if err != nil {
		return nil, err
	}
	defer listing.Close()
	names, err := listing.Readdirnames(limit + 1)
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, err
	}
	if len(names) > limit {
		return nil, fmt.Errorf("publication directory exceeds %d entries", limit)
	}
	return names, nil
}
