package gitlocal

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"

	"ket/internal/pathguard"
)

// TreeBlob describes a regular file blob inside a fixed Git tree.
type TreeBlob struct {
	Path       string
	OID        string
	Size       int64
	UnsafePath bool
}

// ListTreeFiles streams all regular file blobs (mode 100644/100755) from a
// fixed Git tree using a single offline `git ls-tree -r -l -z` process.
// Symlinks (120000) and gitlinks (160000) are skipped.
func (r *Repository) ListTreeFiles(ctx context.Context, treeOID string, visit func(TreeBlob) error) error {
	if !r.ValidOID(treeOID) {
		return fmt.Errorf("%w: invalid tree ID", ErrUnavailable)
	}
	child, cancel := context.WithCancel(ctx)
	defer cancel()

	cmd := r.command(child, r.repoArgs("ls-tree", "-r", "-l", "-z", treeOID, "--")...)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return fmt.Errorf("%w: %w", ErrUnavailable, err)
	}
	stderr := &limitedBuffer{remaining: 16 << 10, cancel: cancel}
	cmd.Stderr = stderr
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("%w: %w", ErrUnavailable, err)
	}

	br := bufio.NewReaderSize(stdout, 64<<10)
	var readErr error
	for {
		record, err := br.ReadBytes(0)
		if err != nil {
			if errors.Is(err, io.EOF) {
				if len(record) != 0 {
					readErr = fmt.Errorf("%w: unterminated ls-tree record", ErrUnavailable)
				}
				break
			}
			readErr = err
			break
		}
		record = record[:len(record)-1]
		meta, rawPath, found := bytes.Cut(record, []byte{'\t'})
		if !found {
			readErr = fmt.Errorf("%w: invalid Git tree record", ErrUnavailable)
			break
		}
		fields := strings.Fields(string(meta))
		if len(fields) != 4 {
			readErr = fmt.Errorf("%w: invalid Git tree metadata", ErrUnavailable)
			break
		}
		mode, kind, oid, sizeStr := fields[0], fields[1], fields[2], fields[3]
		if kind != "blob" || (mode != "100644" && mode != "100755") {
			continue
		}
		if !r.ValidOID(oid) {
			readErr = fmt.Errorf("%w: invalid Git blob object ID", ErrUnavailable)
			break
		}
		size, err := strconv.ParseInt(sizeStr, 10, 64)
		if err != nil || size < 0 {
			readErr = fmt.Errorf("%w: invalid Git blob size %q", ErrUnavailable, sizeStr)
			break
		}
		name := string(rawPath)
		blob := TreeBlob{
			Path:       name,
			OID:        oid,
			Size:       size,
			UnsafePath: name == "." || !pathguard.Valid(name),
		}
		if err := visit(blob); err != nil {
			readErr = err
			break
		}
	}

	if readErr != nil {
		cancel()
	}
	waitErr := cmd.Wait()
	switch {
	case readErr != nil:
		return readErr
	case ctx.Err() != nil:
		return ctx.Err()
	case stderr.exceeded:
		return ErrLimit
	case waitErr != nil:
		return fmt.Errorf("%w: %w: %s", ErrUnavailable, waitErr, strings.TrimSpace(stderr.buf.String()))
	default:
		return nil
	}
}

// ReadBlobs streams the contents of the requested regular blobs using a single
// offline `git cat-file --batch` process, enforcing maxFileBytes per blob.
// The byte slice passed to visit is reused across calls and must not be retained.
func (r *Repository) ReadBlobs(ctx context.Context, blobs []TreeBlob, maxFileBytes int64, visit func(TreeBlob, []byte) error) error {
	if len(blobs) == 0 {
		return nil
	}
	if maxFileBytes < 0 {
		return ErrLimit
	}
	for _, b := range blobs {
		if !r.ValidOID(b.OID) {
			return fmt.Errorf("%w: invalid blob ID", ErrUnavailable)
		}
		if b.Size > maxFileBytes {
			return ErrLimit
		}
	}

	child, cancel := context.WithCancel(ctx)
	defer cancel()

	cmd := r.command(child, r.repoArgs("cat-file", "--batch")...)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return fmt.Errorf("%w: %w", ErrUnavailable, err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		_ = stdin.Close()
		return fmt.Errorf("%w: %w", ErrUnavailable, err)
	}
	stderr := &limitedBuffer{remaining: 16 << 10, cancel: cancel}
	cmd.Stderr = stderr
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("%w: %w", ErrUnavailable, err)
	}

	writeDone := make(chan error, 1)
	go func() {
		bw := bufio.NewWriterSize(stdin, 64<<10)
		var werr error
		for _, b := range blobs {
			if _, err := bw.WriteString(b.OID); err != nil {
				werr = err
				break
			}
			if err := bw.WriteByte('\n'); err != nil {
				werr = err
				break
			}
		}
		if werr == nil {
			werr = bw.Flush()
		}
		if cerr := stdin.Close(); werr == nil {
			werr = cerr
		}
		writeDone <- werr
	}()

	br := bufio.NewReaderSize(stdout, 64<<10)
	initCap := min(maxFileBytes, 64<<10)
	if initCap < 0 {
		initCap = 0
	}
	buf := make([]byte, 0, initCap)

	var readErr error
	for _, b := range blobs {
		header, err := br.ReadString('\n')
		if err != nil {
			readErr = fmt.Errorf("%w: reading blob header for %s: %w", ErrUnavailable, b.Path, err)
			break
		}
		fields := strings.Fields(strings.TrimRight(header, "\r\n"))
		if len(fields) != 3 || fields[0] != b.OID || fields[1] != "blob" {
			readErr = fmt.Errorf("%w: unexpected cat-file header for %s: %q", ErrUnavailable, b.Path, strings.TrimSpace(header))
			break
		}
		size, err := strconv.ParseInt(fields[2], 10, 64)
		if err != nil || size < 0 {
			readErr = fmt.Errorf("%w: invalid blob size for %s: %q", ErrUnavailable, b.Path, fields[2])
			break
		}
		if size > maxFileBytes {
			readErr = ErrLimit
			break
		}
		if int64(cap(buf)) < size {
			buf = make([]byte, size)
		}
		data := buf[:size]
		if _, err := io.ReadFull(br, data); err != nil {
			readErr = fmt.Errorf("%w: reading blob %s: %w", ErrUnavailable, b.Path, err)
			break
		}
		nl, err := br.ReadByte()
		if err != nil || nl != '\n' {
			readErr = fmt.Errorf("%w: malformed cat-file terminator for %s", ErrUnavailable, b.Path)
			break
		}
		if err := visit(b, data); err != nil {
			readErr = err
			break
		}
	}

	if readErr != nil {
		cancel()
	}
	writeErr := <-writeDone
	waitErr := cmd.Wait()

	switch {
	case readErr != nil:
		return readErr
	case ctx.Err() != nil:
		return ctx.Err()
	case stderr.exceeded:
		return ErrLimit
	case waitErr != nil:
		return fmt.Errorf("%w: %w: %s", ErrUnavailable, waitErr, strings.TrimSpace(stderr.buf.String()))
	case writeErr != nil:
		return fmt.Errorf("%w: writing cat-file batch input: %w", ErrUnavailable, writeErr)
	default:
		return nil
	}
}
