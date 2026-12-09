package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"slices"
	"strings"

	"ket/internal/doc"
	"ket/internal/gitlocal"
	"ket/internal/pathguard"
	"ket/internal/snapshot"
)

type gitState struct {
	ctx       context.Context
	repo      *gitlocal.Repository
	revisions map[string]string
}

func (a *invocation) gitState() (*gitState, error) {
	repo, err := a.repo()
	if err != nil {
		return nil, err
	}
	return &gitState{ctx: a.ctx, repo: repo, revisions: map[string]string{}}, nil
}

func (g *gitState) resolve(rev string) (string, error) {
	if rev == "" {
		rev = "HEAD"
	}
	if sha, ok := g.revisions[rev]; ok {
		return sha, nil
	}
	sha, err := g.repo.ResolveCode(g.ctx, rev)
	if err != nil {
		return "", fmt.Errorf("revision %q: %w", rev, err)
	}
	g.revisions[rev] = sha
	return sha, nil
}

func (g *gitState) gitTree(rev string) (*snapshot.GitTreeReader, string, error) {
	sha, err := g.resolve(rev)
	if err != nil {
		return nil, "", err
	}
	reader, err := snapshot.OpenGitTree(g.ctx, g.repo, "", sha, ".")
	return reader, sha, err
}

func (g *gitState) worktree() (*snapshot.WorktreeReader, error) {
	reader, err := snapshot.OpenWorktree(g.ctx, g.repo, "", doc.Root)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf(".ket/ is missing; run ket init: %w", err)
	}
	return reader, err
}

type targetOptions struct {
	base, head, files string
	worktree          bool
	baseSet, headSet  bool
	filesSet          bool
}

func (o *targetOptions) register(flags *flag.FlagSet, files bool) {
	flags.Func("base", "base Git revision", func(value string) error {
		o.base, o.baseSet = value, true
		return nil
	})
	flags.Func("head", "end Git revision (defaults to HEAD)", func(value string) error {
		o.head, o.headSet = value, true
		return nil
	})
	flags.BoolVar(&o.worktree, "worktree", false, "use changed and untracked files")
	if files {
		flags.Func("files", "comma-separated repository-relative paths", func(value string) error {
			o.files, o.filesSet = value, true
			return nil
		})
	}
}

func (o targetOptions) specified() bool { return o.baseSet || o.worktree || o.filesSet }

func (o targetOptions) validate(required bool) error {
	var modes int
	for _, enabled := range []bool{o.baseSet, o.worktree, o.filesSet} {
		if enabled {
			modes++
		}
	}
	if modes > 1 || (required && modes != 1) {
		return fmt.Errorf("choose one of --base, --worktree, or --files")
	}
	if o.headSet && !o.baseSet {
		return fmt.Errorf("--head requires --base")
	}
	if (o.headSet && o.head == "") || (o.baseSet && o.base == "") {
		return fmt.Errorf("expected a nonempty Git revision")
	}
	return nil
}

func (o targetOptions) paths(g *gitState) ([]string, error) {
	if !o.specified() {
		return []string{}, nil
	}
	if o.filesSet {
		return sortedPaths(commaList(o.files))
	}
	head, err := g.resolve(o.head)
	if err != nil {
		return nil, err
	}
	base := head
	if o.baseSet {
		base, err = g.resolve(o.base)
		if err != nil {
			return nil, err
		}
	}
	return g.changedPaths(base, head, o.worktree)
}

func (g *gitState) changedPaths(base, head string, worktree bool) ([]string, error) {
	changes, err := g.repo.Changes(g.ctx, base, head, worktree)
	if err != nil {
		return nil, err
	}
	paths := make([]string, 0, len(changes))
	for _, change := range changes {
		paths = append(paths, change.Path)
		if change.OldPath != "" {
			paths = append(paths, change.OldPath)
		}
	}
	return sortedPaths(paths)
}

func sortedPaths(paths []string) ([]string, error) {
	for _, name := range paths {
		if name == "." || !pathguard.Valid(name) {
			return nil, fmt.Errorf("invalid repository-relative path %q", name)
		}
	}
	slices.Sort(paths)
	return slices.Compact(paths), nil
}

func mappedFiles(docs []doc.Doc, targets, ignores []string) []string {
	unmapped := []string{}
	for _, file := range targets {
		if slices.ContainsFunc(ignores, func(glob string) bool { return doc.Match(glob, file) }) {
			continue
		}
		matched := slices.ContainsFunc(docs, func(d doc.Doc) bool {
			return d.Kind == doc.Rule && d.Status == "active" && d.Matches(file)
		})
		if !matched {
			unmapped = append(unmapped, file)
		}
	}
	return unmapped
}

func matchesAny(d doc.Doc, paths []string) bool {
	return slices.ContainsFunc(paths, d.Matches)
}

func (g *gitState) staleDocs(docs []doc.Doc, head string) ([]doc.Doc, error) {
	stale := []doc.Doc{}
	diffs := map[string][]string{}
	for _, d := range docs {
		if d.Status != "active" || d.VerifiedAt == "" {
			continue
		}
		if head == "" {
			var err error
			head, err = g.resolve("HEAD")
			if err != nil {
				return nil, err
			}
		}
		checkpoint := strings.ToLower(d.VerifiedAt)
		base, err := g.resolve(checkpoint)
		if err != nil {
			return nil, fmt.Errorf("%s: verified_at: %w", d.Path, err)
		}
		if !strings.HasPrefix(base, checkpoint) {
			return nil, fmt.Errorf("%s: verified_at %q did not resolve to a matching commit SHA", d.Path, d.VerifiedAt)
		}
		if base == head {
			continue
		}
		paths, ok := diffs[base]
		if !ok {
			paths, err = g.changedPaths(base, head, false)
			if err != nil {
				return nil, fmt.Errorf("%s: checking verified_at: %w", d.Path, err)
			}
			diffs[base] = paths
		}
		if matchesAny(d, paths) {
			stale = append(stale, d)
		}
	}
	return stale, nil
}
