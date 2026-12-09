package gitlocal

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"
	"syscall"

	"ket/internal/pathguard"
)

type layerData struct {
	source string
	data   []byte
}

type worktreeScan struct {
	layers     []layerData
	index      []byte
	status     []byte
	untracked  []byte
	extra      []Change
	conflicted bool
}

func (r *Repository) scanWorktree(ctx context.Context, base, head string) (worktreeScan, error) {
	result := worktreeScan{layers: []layerData{}, extra: []Change{}}
	if err := r.checkLayout(); err != nil {
		return result, err
	}
	filters, err := r.checkConfig(ctx, true)
	if err != nil {
		return result, err
	}
	for _, layer := range []diffLayer{
		{source: "index", args: []string{"--cached", head}, config: filters},
		{source: "unstaged", args: []string{}, config: filters},
		{source: "net", args: []string{base}, config: filters},
	} {
		data, err := r.diff(ctx, layer)
		if err != nil {
			return result, err
		}
		result.layers = append(result.layers, layerData{source: layer.source, data: data})
	}
	commands := []struct {
		args []string
		data *[]byte
	}{
		{args: []string{"ls-files", "--cached", "--stage", "-z", "--"}, data: &result.index},
		{args: []string{"ls-files", "--others", "--exclude-standard", "-z", "--"}, data: &result.untracked},
		{args: []string{"status", "--porcelain=v1", "-z", "--untracked-files=all",
			"--ignore-submodules=dirty", "--no-renames"}, data: &result.status},
	}
	for _, cmd := range commands {
		data, err := r.inRepo(ctx, diffBytes, append(filters, cmd.args...)...)
		if err != nil {
			return result, fmt.Errorf("git %s: %w", cmd.args[0], err)
		}
		*cmd.data = data
	}
	unmerged, err := conflicts(result.status)
	if err != nil {
		return result, err
	}
	result.conflicted = len(unmerged) > 0
	result.extra = append(result.extra, unmerged...)
	untracked, err := nulFields(result.untracked)
	if err != nil {
		return result, err
	}
	if len(untracked)+len(unmerged) > maxChanges {
		return result, ErrLimit
	}
	for _, name := range untracked {
		if len(name) > 0 && name[len(name)-1] == '/' {
			result.extra = append(result.extra, Change{Kind: "A", Path: name[:len(name)-1], Source: "untracked", Gitlink: true})
			continue
		}
		result.extra = append(result.extra, Change{Kind: "A", Path: name, Source: "untracked"})
	}
	return result, nil
}

func (s worktreeScan) digest() [6][32]byte {
	return [6][32]byte{
		sha256.Sum256(s.layers[0].data),
		sha256.Sum256(s.layers[1].data),
		sha256.Sum256(s.layers[2].data),
		sha256.Sum256(s.index),
		sha256.Sum256(s.status),
		sha256.Sum256(s.untracked),
	}
}

func conflicts(data []byte) ([]Change, error) {
	fields, err := nulFields(data)
	if err != nil {
		return nil, err
	}
	result := []Change{}
	for i := 0; i < len(fields); i++ {
		field := fields[i]
		if len(field) < 4 || field[2] != ' ' {
			return nil, errors.New("malformed Git porcelain status")
		}
		switch field[:2] {
		case "DD", "AU", "UD", "UA", "DU", "AA", "UU":
			result = append(result, Change{Kind: "U", Path: field[3:], Source: "unstaged"})
		}
		if strings.ContainsAny(field[:2], "RC") {
			i++ // Porcelain -z emits the destination before the source.
			if i == len(fields) {
				return nil, errors.New("missing rename source in Git porcelain status")
			}
		}
	}
	return result, nil
}

func (r *Repository) worktreeStamps(ctx context.Context, changes []Change) (map[string]fs.FileInfo, error) {
	root, err := os.OpenRoot(r.root)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	stats := map[string]fs.FileInfo{}
	for _, item := range changes {
		for _, name := range []string{item.Path, item.OldPath} {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			if name == "." || !pathguard.Valid(name) {
				continue
			}
			if _, seen := stats[name]; seen {
				continue
			}
			info, err := root.Lstat(name)
			// If a tracked directory was replaced by a file, its former children are gone.
			if err != nil && !errors.Is(err, fs.ErrNotExist) && !errors.Is(err, syscall.ENOTDIR) {
				return nil, fmt.Errorf("worktree path %q: %w", name, err)
			}
			stats[name] = info
		}
	}
	return stats, nil
}

func sameStamps(before, after map[string]fs.FileInfo) bool {
	for name, x := range before {
		y := after[name]
		if x == nil || y == nil {
			if x != y {
				return false
			}
			continue
		}
		if !os.SameFile(x, y) || x.Size() != y.Size() || x.Mode() != y.Mode() || !x.ModTime().Equal(y.ModTime()) {
			return false
		}
	}
	return true
}
