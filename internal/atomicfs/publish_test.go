//go:build darwin || linux

package atomicfs

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestNoReplaceAcrossProcesses(t *testing.T) {
	root := t.TempDir()
	workers := startWorkers(t, "publish", root)
	winners := 0
	for _, worker := range workers {
		err := worker.cmd.Wait()
		if err == nil && strings.Contains(worker.out.String(), "published") {
			winners++
			continue
		}
		if err != nil || !strings.Contains(worker.out.String(), "conflict") {
			t.Fatalf("publisher: %v %s", err, worker.out.String())
		}
	}
	if winners != 1 {
		t.Fatalf("got %d successful publishers; want 1", winners)
	}
	first := read(t, root, "task/iteration.json")
	for _, name := range []string{"task/00-index.md", "task/00-knowledge-changes.md"} {
		if !bytes.Equal(first, read(t, root, name)) {
			t.Fatalf("mixed or incomplete publication: %s", name)
		}
	}
	requireEntries(t, root, "task")
	d := openTestDir(t, root)
	if err := d.PublishDirectory("task", map[string][]byte{"x": []byte("changed")}); !errors.Is(err, fs.ErrExist) {
		t.Fatalf("existing task: %v", err)
	}
	if !bytes.Equal(first, read(t, root, "task/iteration.json")) {
		t.Fatal("existing file changed")
	}
}

func TestFileMarkerAndFailedPublication(t *testing.T) {
	root := t.TempDir()
	d := openTestDir(t, root)
	fail := map[string][]byte{"00-index.md": []byte("one staged file"), "oversize": make([]byte, maxBytes+1)}
	if err := d.PublishDirectory("task", fail); err == nil {
		t.Fatal("accepted oversize file")
	}
	requireEntries(t, root)
	abandoned := filepath.Join(root, stagePrefix+"abandoned")
	if err := os.Mkdir(abandoned, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := d.PublishDirectory("task", map[string][]byte{"00-index.md": []byte("success")}); err != nil {
		t.Fatal(err)
	}
	if err := d.PublishFile("ket.json", []byte("first marker")); err != nil {
		t.Fatal(err)
	}
	if err := d.PublishFile("ket.json", []byte("replacement")); !errors.Is(err, fs.ErrExist) {
		t.Fatalf("existing marker: %v", err)
	}
	if data := read(t, root, "ket.json"); string(data) != "first marker" {
		t.Fatalf("config marker changed: %q", data)
	}
	if _, err := os.Stat(abandoned); err != nil {
		t.Fatalf("unowned temporary path was changed: %v", err)
	}
}

func TestLeafAndParentGuards(t *testing.T) {
	root := t.TempDir()
	parent := filepath.Join(root, "chosen")
	outside := filepath.Join(root, "unselected")
	for _, dir := range []string{parent, outside} {
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	d := openTestDir(t, parent)
	pinned := filepath.Join(root, "original")
	if err := os.Rename(parent, pinned); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, parent); err != nil {
		t.Fatal(err)
	}
	if err := d.PublishFile("owned", []byte("pinned")); err != nil {
		t.Fatal(err)
	}
	if got := string(read(t, pinned, "owned")); got != "pinned" {
		t.Fatalf("pinned dir contents: %q", got)
	}
	requireEntries(t, outside)
	for _, invalid := range []string{"../escape", "dir/escape", "/escape", ".git", ".KET-STAGE-collision", ".ket-lock-x"} {
		if err := d.PublishFile(invalid, []byte("bad")); !errors.Is(err, fs.ErrInvalid) {
			t.Fatalf("accepted %q: %v", invalid, err)
		}
	}
	target := filepath.Join(outside, "sentinel")
	if err := os.WriteFile(target, []byte("original"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(pinned, "linked")); err != nil {
		t.Fatal(err)
	}
	if err := d.PublishFile("linked", []byte("bad")); !errors.Is(err, fs.ErrExist) {
		t.Fatalf("publish through symlink: %v", err)
	}
	if err := d.Update(t.Context(), "linked", increment); !errors.Is(err, ErrUnsafe) {
		t.Fatalf("update through symlink: %v", err)
	}
	if data := read(t, outside, "sentinel"); string(data) != "original" {
		t.Fatalf("modified unrelated sentinel: %q", data)
	}
}

func TestPublishThroughSymlinkedParentInGroupDirectory(t *testing.T) {
	root := t.TempDir()
	shared := filepath.Join(root, "shared")
	if err := os.MkdirAll(filepath.Join(shared, "nested"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(filepath.Join(shared, "nested"), 0o775); err != nil {
		t.Fatal(err)
	}
	alias := filepath.Join(root, "alias")
	if err := os.Symlink(shared, alias); err != nil {
		t.Fatal(err)
	}
	d, err := OpenCanonical(filepath.Join(alias, "nested"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if err := d.PublishFile("file", []byte("created")); err != nil {
		t.Fatal(err)
	}
	if err := d.PublishFile("file", []byte("overwritten")); !errors.Is(err, fs.ErrExist) {
		t.Fatalf("publish over existing file: %v", err)
	}
	if got := string(read(t, shared, "nested/file")); got != "created" {
		t.Fatalf("published file = %q", got)
	}
	if err := os.Symlink(shared, filepath.Join(shared, "nested", "link")); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Subdirectory("link", false); !errors.Is(err, ErrUnsafe) {
		t.Fatalf("traversed symlink inside the opened directory: %v", err)
	}
}

func TestBindingUpdatesAcrossProcesses(t *testing.T) {
	root := privateDir(t)
	if err := os.Chmod(root, 0o775); err != nil {
		t.Fatal(err)
	}
	workers := startWorkers(t, "increment", root)
	for _, worker := range workers {
		if err := worker.cmd.Wait(); err != nil {
			t.Fatalf("update failed: %v %s", err, worker.out.String())
		}
	}
	if got := string(read(t, root, "repo-bindings.json")); got != strconv.Itoa(len(workers)) {
		t.Fatalf("lost update: got %q from %d concurrent updates", got, len(workers))
	}
	d := openTestDir(t, root)
	stop := errors.New("validation rejected candidate")
	failure := func([]byte) ([]byte, error) { return nil, stop }
	if err := d.Update(t.Context(), "repo-bindings.json", failure); !errors.Is(err, stop) {
		t.Fatalf("validation should abort update: %v", err)
	}
	if got := string(read(t, root, "repo-bindings.json")); got != strconv.Itoa(len(workers)) {
		t.Fatalf("failed update changed data: %q", got)
	}
	binding := filepath.Join(root, "repo-bindings.json")
	if err := os.Chmod(binding, 0o664); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(filepath.Join(root, lockPrefix+"repo-bindings.json"), 0o664); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(binding, filepath.Join(root, "old-bindings.json")); err != nil {
		t.Fatal(err)
	}
	if err := d.Update(t.Context(), "repo-bindings.json", increment); err != nil {
		t.Fatalf("update group-writable settings file: %v", err)
	}
	if got := string(read(t, root, "old-bindings.json")); got != strconv.Itoa(len(workers)) {
		t.Fatalf("atomic update modified another hardlink: %q", got)
	}
	if err := os.Chmod(binding, 0o666); err != nil {
		t.Fatal(err)
	}
	if err := d.Update(t.Context(), "repo-bindings.json", increment); !errors.Is(err, ErrUnsafe) {
		t.Fatalf("world-writable settings file: %v", err)
	}
}

func TestLockRecoveryAfterWorkerDeath(t *testing.T) {
	root := privateDir(t)
	d := openTestDir(t, root)
	if err := d.Update(t.Context(), "repo-bindings.json", increment); err != nil {
		t.Fatal(err)
	}
	worker := command(t, "hold", root, 0)
	stdout, err := worker.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := worker.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if worker.ProcessState == nil {
			_ = worker.Process.Kill()
			_ = worker.Wait()
		}
	})
	if line, err := bufio.NewReader(stdout).ReadString('\n'); err != nil || line != "locked\n" {
		t.Fatalf("worker never locked: %q, %v", line, err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Millisecond)
	defer cancel()
	if err := d.Update(ctx, "repo-bindings.json", increment); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("lock wait ignored cancellation: %v", err)
	}
	if err := worker.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	if err := worker.Wait(); err == nil {
		t.Fatal("worker should have been killed")
	}
	if got := string(read(t, root, "repo-bindings.json")); got != "1" {
		t.Fatalf("interrupted update changed original: %q", got)
	}
	if err := d.Update(t.Context(), "repo-bindings.json", increment); err != nil {
		t.Fatalf("lock remained held after process death: %v", err)
	}
	if got := string(read(t, root, "repo-bindings.json")); got != "2" {
		t.Fatalf("recovered update = %q", got)
	}
}

func TestAtomicWorker(t *testing.T) {
	mode := os.Getenv("KET_ATOMIC_TEST_MODE")
	if mode == "" {
		return
	}
	d := openTestDir(t, os.Getenv("KET_ATOMIC_TEST_ROOT"))
	switch mode {
	case "publish":
		marker := []byte(os.Getenv("KET_ATOMIC_TEST_WORKER"))
		err := d.PublishDirectory("task", map[string][]byte{
			"iteration.json": marker, "00-index.md": marker, "00-knowledge-changes.md": marker,
		})
		switch {
		case err == nil:
			fmt.Println("published")
		case errors.Is(err, fs.ErrExist):
			fmt.Println("conflict")
		default:
			t.Fatal(err)
		}
	case "increment":
		if err := d.Update(t.Context(), "repo-bindings.json", increment); err != nil {
			t.Fatal(err)
		}
	case "hold":
		hold := func([]byte) ([]byte, error) {
			fmt.Println("locked")
			time.Sleep(time.Minute)
			return nil, errors.New("expected worker to be killed")
		}
		t.Fatal(d.Update(t.Context(), "repo-bindings.json", hold))
	default:
		t.Fatalf("unknown worker mode %q", mode)
	}
}

func command(t *testing.T, mode, root string, worker int) *exec.Cmd {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	t.Cleanup(cancel)
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestAtomicWorker$")
	cmd.Env = []string{
		"KET_ATOMIC_TEST_MODE=" + mode,
		"KET_ATOMIC_TEST_ROOT=" + root,
		"KET_ATOMIC_TEST_WORKER=" + strconv.Itoa(worker),
	}
	return cmd
}

type runningWorker struct {
	cmd *exec.Cmd
	out *bytes.Buffer
}

func startWorkers(t *testing.T, mode, root string) []runningWorker {
	t.Helper()
	workers := make([]runningWorker, 0, 8)
	for i := range 8 {
		cmd := command(t, mode, root, i)
		out := new(bytes.Buffer)
		cmd.Stdout, cmd.Stderr = out, out
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if cmd.ProcessState == nil {
				_ = cmd.Process.Kill()
				_ = cmd.Wait()
			}
		})
		workers = append(workers, runningWorker{cmd: cmd, out: out})
	}
	return workers
}

func increment(data []byte) ([]byte, error) {
	if data == nil {
		return []byte("1"), nil
	}
	value, err := strconv.Atoi(string(data))
	if err != nil {
		return nil, err
	}
	// Widen the read-modify-write window so omitted locking would lose updates.
	time.Sleep(15 * time.Millisecond)
	return strconv.AppendInt(nil, int64(value+1), 10), nil
}

func openTestDir(t *testing.T, root string) *Directory {
	t.Helper()
	d, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	return d
}

func read(t *testing.T, root, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(root, name))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func requireEntries(t *testing.T, root string, names ...string) {
	t.Helper()
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	want := strings.Join(names, ",")
	got := make([]string, 0, len(entries))
	for _, entry := range entries {
		got = append(got, entry.Name())
	}
	if strings.Join(got, ",") != want {
		t.Fatalf("directory entries: %q, want %q", got, want)
	}
}

func privateDir(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "private")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestPublishFilePairAndRollback(t *testing.T) {
	root := t.TempDir()
	d := openTestDir(t, root)

	if err := d.PublishFilePair("Q-001.meta.json", []byte(`{"id":"Q-001"}`), "Q-001.md", []byte("# Q-001\n")); err != nil {
		t.Fatalf("PublishFilePair: %v", err)
	}
	if got := string(read(t, root, "Q-001.meta.json")); got != `{"id":"Q-001"}` {
		t.Fatalf("meta = %q", got)
	}
	if got := string(read(t, root, "Q-001.md")); got != "# Q-001\n" {
		t.Fatalf("md = %q", got)
	}

	// First file already exists: must fail with ErrExist and leave both untouched.
	if err := d.PublishFilePair("Q-001.meta.json", []byte("overwrite"), "Q-001-new.md", []byte("new")); !errors.Is(err, fs.ErrExist) {
		t.Fatalf("first collision: got %v, want ErrExist", err)
	}
	if _, err := os.Stat(filepath.Join(root, "Q-001-new.md")); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("unexpected second file after first collision: %v", err)
	}

	// Second file already exists (orphan doc): must fail with ErrExist and rollback first file.
	if err := d.PublishFile("Q-002.md", []byte("# orphan\n")); err != nil {
		t.Fatal(err)
	}
	if err := d.PublishFilePair("Q-002.meta.json", []byte(`{"id":"Q-002"}`), "Q-002.md", []byte("overwrite")); !errors.Is(err, fs.ErrExist) {
		t.Fatalf("second collision: got %v, want ErrExist", err)
	}
	if _, err := os.Stat(filepath.Join(root, "Q-002.meta.json")); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("first file was not rolled back after second collision: %v", err)
	}
	if got := string(read(t, root, "Q-002.md")); got != "# orphan\n" {
		t.Fatalf("orphan doc modified: %q", got)
	}

	// Invalid inputs: case-folded duplicate, path traversal, oversize.
	if err := d.PublishFilePair("Q-003.md", []byte("a"), "q-003.md", []byte("b")); !errors.Is(err, fs.ErrInvalid) {
		t.Fatalf("duplicate case-folded pair: %v", err)
	}
	if err := d.PublishFilePair("../escape", []byte("a"), "Q-003.md", []byte("b")); !errors.Is(err, fs.ErrInvalid) {
		t.Fatalf("unsafe first name: %v", err)
	}
	if err := d.PublishFilePair("Q-003.meta.json", []byte("a"), "Q-003.md", make([]byte, maxBytes+1)); err == nil {
		t.Fatal("accepted oversize second file")
	}
	if _, err := os.Stat(filepath.Join(root, "Q-003.meta.json")); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("oversize check left partial first file: %v", err)
	}

	// Concurrent pair publication on same names: exactly one winner.
	const workers = 6
	results := make(chan error, workers)
	for i := range workers {
		payload := fmt.Appendf(nil, "worker-%d", i)
		go func() {
			results <- d.PublishFilePair("Q-010.meta.json", payload, "Q-010.md", payload)
		}()
	}
	winners := 0
	for range workers {
		err := <-results
		if err == nil {
			winners++
		} else if !errors.Is(err, fs.ErrExist) {
			t.Fatalf("unexpected concurrent error: %v", err)
		}
	}
	if winners != 1 {
		t.Fatalf("concurrent winners = %d, want 1", winners)
	}
	if !bytes.Equal(read(t, root, "Q-010.meta.json"), read(t, root, "Q-010.md")) {
		t.Fatal("concurrent PublishFilePair produced mismatched pair")
	}
}
