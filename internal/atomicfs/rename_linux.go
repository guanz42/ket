package atomicfs

import "golang.org/x/sys/unix"

func renameExclusive(parent int, source, target string) error {
	return unix.Renameat2(parent, source, parent, target, unix.RENAME_NOREPLACE)
}

func localLockingVolume(parent int) (bool, error) {
	var stat unix.Statfs_t
	if err := unix.Fstatfs(parent, &stat); err != nil {
		return false, err
	}
	switch uint64(stat.Type) {
	case unix.EXT4_SUPER_MAGIC, unix.XFS_SUPER_MAGIC, unix.BTRFS_SUPER_MAGIC,
		unix.OVERLAYFS_SUPER_MAGIC, unix.TMPFS_MAGIC:
		return true, nil
	default:
		return false, nil
	}
}
