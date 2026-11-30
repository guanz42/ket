package atomicfs

import (
	"os"
	"testing"
)

func TestLockingVolumeRejectsProcfs(t *testing.T) {
	dir, err := os.Open("/proc")
	if err != nil {
		t.Fatal(err)
	}
	defer dir.Close()
	if ok, err := localLockingVolume(int(dir.Fd())); ok || err != nil {
		t.Fatalf("procfs locking capability = %t, %v", ok, err)
	}
}
