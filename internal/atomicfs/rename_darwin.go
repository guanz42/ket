package atomicfs

import "golang.org/x/sys/unix"

func renameExclusive(parent int, source, target string) error {
	return unix.RenameatxNp(parent, source, parent, target, unix.RENAME_EXCL)
}
