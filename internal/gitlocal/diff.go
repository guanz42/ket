package gitlocal

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

const (
	diffBytes  = 4 << 20
	maxChanges = 10000
)

type Change struct {
	Path, OldPath, Kind, Source string
	Similarity                  int
	Gitlink                     bool
}

type diffLayer struct {
	source string
	args   []string
	config []string
}

func (r *Repository) ResolveCode(ctx context.Context, revision string) (string, error) {
	if revision == "" || r.ValidOID(revision) {
		commit, _, err := r.Resolve(ctx, revision)
		return commit, err
	}
	commit, _, err := r.resolve(ctx, revision, "")
	return commit, err
}

func (r *Repository) Changes(ctx context.Context, base, head string, worktree bool) ([]Change, error) {
	if !r.ValidOID(base) || !r.ValidOID(head) {
		return nil, fmt.Errorf("%w: expected full diff endpoint IDs", ErrUnavailable)
	}
	committed, err := r.diff(ctx, diffLayer{source: "commit_range", args: []string{base, head}})
	if err != nil {
		return nil, err
	}
	changes, err := parseDiff(committed, "commit_range")
	if err != nil || !worktree {
		return changes, err
	}
	first, err := r.scanWorktree(ctx, base, head)
	if err != nil {
		return changes, err
	}
	for _, layer := range first.layers {
		part, err := parseDiff(layer.data, layer.source)
		if err != nil {
			return changes, err
		}
		changes = append(changes, part...)
	}
	changes = append(changes, first.extra...)
	if len(changes) > maxChanges {
		return nil, ErrLimit
	}
	if first.conflicted {
		return changes, errors.New("worktree contains unmerged paths")
	}
	stamps, err := r.worktreeStamps(ctx, changes)
	if err != nil {
		return changes, err
	}
	second, err := r.scanWorktree(ctx, base, head)
	if err != nil {
		return changes, err
	}
	current, err := r.worktreeStamps(ctx, changes)
	if err != nil {
		return changes, err
	}
	if first.digest() != second.digest() || !sameStamps(stamps, current) {
		return changes, errors.New("worktree or index changed during impact scan")
	}
	now, err := r.ResolveCode(ctx, "")
	if err != nil {
		return changes, err
	}
	if now != head {
		return changes, errors.New("HEAD changed during impact scan")
	}
	return changes, nil
}

func (r *Repository) diff(ctx context.Context, layer diffLayer) ([]byte, error) {
	ignore := "--ignore-submodules=dirty"
	if layer.source == "commit_range" || layer.source == "index" {
		ignore = "--ignore-submodules=none"
	}
	args := []string{
		"diff", "--raw", "-z", "--no-abbrev", "--no-renames", "-M50%", "-l1000",
		"--no-ext-diff", "--no-textconv", "--no-color", "--no-relative", "-O/dev/null", ignore,
	}
	args = append(args, layer.args...)
	args = append(append(layer.config, args...), "--")
	data, err := r.inRepo(ctx, diffBytes, args...)
	if err != nil {
		return nil, fmt.Errorf("git diff (%s): %w", layer.source, err)
	}
	return data, nil
}

func parseDiff(data []byte, source string) ([]Change, error) {
	fields, err := nulFields(data)
	if err != nil {
		return nil, err
	}
	result := []Change{}
	for i := 0; i < len(fields); {
		if len(result) == maxChanges {
			return nil, ErrLimit
		}
		meta := strings.Fields(fields[i])
		if len(meta) != 5 || !strings.HasPrefix(meta[0], ":") || i+1 >= len(fields) {
			return nil, errors.New("malformed git diff record")
		}
		status := meta[4]
		item := Change{
			Kind: status[:1], Path: fields[i+1], Source: source,
			Gitlink: meta[0] == ":160000" || meta[1] == "160000",
		}
		i += 2
		switch item.Kind {
		case "R":
			score, err := strconv.Atoi(status[1:])
			if err != nil || score < 0 || score > 100 || i >= len(fields) {
				return nil, errors.New("malformed git diff rename")
			}
			item.Similarity, item.OldPath, item.Path = score, item.Path, fields[i]
			i++
		case "A", "D", "M", "T", "U":
			if len(status) != 1 {
				return nil, errors.New("malformed git diff status")
			}
		default:
			return nil, fmt.Errorf("unsupported git diff status %q", status)
		}
		result = append(result, item)
	}
	return result, nil
}

func nulFields(data []byte) ([]string, error) {
	if len(data) == 0 {
		return []string{}, nil
	}
	if data[len(data)-1] != 0 {
		return nil, errors.New("unterminated Git output")
	}
	return strings.Split(string(data[:len(data)-1]), "\x00"), nil
}
