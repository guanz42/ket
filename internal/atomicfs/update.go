//go:build darwin || linux

package atomicfs

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"time"

	"golang.org/x/sys/unix"
)

func (d *Directory) Update(
	ctx context.Context,
	name string,
	transform func(current []byte) ([]byte, error),
) error {
	if !validLeaf(name) {
		return fs.ErrInvalid
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := d.checkPrivate(); err != nil {
		return err
	}
	parent := int(d.dir.Fd())
	local, err := localLockingVolume(parent)
	if err != nil {
		return err
	}
	if !local {
		return fmt.Errorf("%w: volume is outside the local flock support set", ErrUnsupported)
	}
	lockName := lockPrefix + name
	lock, err := openPrivate(parent, lockName, unix.O_RDWR|unix.O_CREAT|unix.O_EXCL)
	if errors.Is(err, fs.ErrExist) {
		lock, err = openPrivate(parent, lockName, unix.O_RDWR)
	}
	if err != nil {
		return fmt.Errorf("open update lock: %w", err)
	}
	defer lock.Close()
	if err := lockExclusive(ctx, lock); err != nil {
		return fmt.Errorf("acquire update lock: %w", err)
	}

	current, exists, err := readCurrent(parent, name)
	if err != nil {
		return fmt.Errorf("read current update file: %w", err)
	}
	data, err := transform(current)
	if err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if data == nil {
		return nil
	}
	if err := d.save(name, data, exists); err != nil {
		return fmt.Errorf("publish update file: %w", err)
	}
	return nil
}

func (d *Directory) ReadPrivate(name string) ([]byte, error) {
	if !validLeaf(name) {
		return nil, fs.ErrInvalid
	}
	if err := d.checkPrivate(); err != nil {
		return nil, err
	}
	data, _, err := readCurrent(int(d.dir.Fd()), name)
	return data, err
}

func (d *Directory) checkPrivate() error {
	info, err := d.dir.Stat()
	if err != nil {
		return err
	}
	if info.Mode() != fs.ModeDir|0o700 {
		return fmt.Errorf("%w: directory must have mode 0700", ErrUnsafe)
	}
	return nil
}

func openPrivate(parent int, name string, flags int) (*os.File, error) {
	flags |= unix.O_NONBLOCK | unix.O_NOFOLLOW | unix.O_CLOEXEC
	fd, err := unix.Openat(parent, name, flags, 0o600)
	if errors.Is(err, unix.ELOOP) {
		return nil, fmt.Errorf("%w: %s is a symbolic link", ErrUnsafe, name)
	}
	if err != nil {
		return nil, err
	}
	file := os.NewFile(uintptr(fd), name)
	var stat unix.Stat_t
	if err := unix.Fstat(fd, &stat); err != nil {
		file.Close()
		return nil, err
	}
	private := stat.Mode == unix.S_IFREG|0o600 && stat.Uid == uint32(os.Geteuid()) && stat.Nlink == 1
	if !private {
		file.Close()
		return nil, fmt.Errorf("%w: %s must be an owned, private regular file", ErrUnsafe, name)
	}
	return file, nil
}

func lockExclusive(ctx context.Context, lock *os.File) error {
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for {
		err := unix.Flock(int(lock.Fd()), unix.LOCK_EX|unix.LOCK_NB)
		if err == nil {
			return nil
		}
		if !errors.Is(err, unix.EWOULDBLOCK) && !errors.Is(err, unix.EINTR) {
			return fmt.Errorf("%w: flock: %w", ErrUnsupported, err)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
}

func readCurrent(parent int, name string) ([]byte, bool, error) {
	file, err := openPrivate(parent, name, unix.O_RDONLY)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, maxBytes+1))
	if err == nil && len(data) > maxBytes {
		err = fmt.Errorf("update file exceeds %d bytes", maxBytes)
	}
	return data, true, err
}
