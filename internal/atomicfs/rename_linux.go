package atomicfs

import "golang.org/x/sys/unix"

func renameExclusive(parent int, source, target string) error {
	return unix.Renameat2(parent, source, parent, target, unix.RENAME_NOREPLACE)
}
