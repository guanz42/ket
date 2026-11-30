package atomicfs

import "golang.org/x/sys/unix"

func renameExclusive(parent int, source, target string) error {
	return unix.RenameatxNp(parent, source, parent, target, unix.RENAME_EXCL)
}

func localLockingVolume(parent int) (bool, error) {
	var stat unix.Statfs_t
	err := unix.Fstatfs(parent, &stat)
	return stat.Flags&unix.MNT_LOCAL != 0, err
}
