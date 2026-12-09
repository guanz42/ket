package cli

import (
	"errors"
	"fmt"
	"io/fs"
	"path"

	"ket/internal/atomicfs"
	"ket/internal/doc"
	"ket/internal/gitlocal"
	"ket/internal/snapshot"
)

func (a *invocation) init(args []string) int {
	flags := a.flags("init")
	flags.Bool("force", false, "re-run initialization without overwriting existing files")
	const help = "Usage: ket init [--force] [--root DIR] [--json]"
	if _, stop, code := a.parse(flags, args, help); stop {
		return code
	}
	repo, err := a.repo()
	if err != nil {
		return a.fail(err)
	}
	rules, err := a.publicationDir(repo, doc.Rule.Directory(), true)
	if err != nil {
		return a.fail(err)
	}
	defer rules.Close()
	for _, kind := range []doc.Kind{doc.Decision, doc.Question} {
		dir, err := a.publicationDir(repo, kind.Directory(), true)
		if err != nil {
			return a.fail(err)
		}
		dir.Close()
	}
	if err := rules.Lock(a.ctx); err != nil {
		return a.fail(err)
	}
	names, err := rules.Names(maxPublicationEntries)
	if err != nil {
		return a.fail(err)
	}
	created := ""
	if len(names) == 0 {
		const name = "00-global-conventions.md"
		example := doc.Doc{
			Status: "draft",
			Paths:  []string{"**"},
			Body:   "# 项目通用约定\n\n记录一条全仓适用的规则。\n",
		}
		err := rules.PublishFile(name, doc.Render(example))
		if err != nil && !errors.Is(err, fs.ErrExist) {
			return a.fail(err)
		}
		if err == nil {
			created = path.Join(doc.Root, doc.Rule.Directory(), name)
		}
	}
	return a.output(initResult{Path: doc.Root, Created: created}, "Initialized .ket/\n", 0)
}

type initResult struct {
	Path    string `json:"path"`
	Created string `json:"created,omitempty"`
}

const maxPublicationEntries = 20_000

func (a *invocation) publicationDir(
	repo *gitlocal.Repository,
	directory string,
	createRoot bool,
) (*atomicfs.Directory, error) {
	// The worktree reader detects tracked gitlinks even when the submodule is empty.
	reader, err := snapshot.OpenWorktree(a.ctx, repo, "", ".")
	if err != nil {
		return nil, err
	}
	defer reader.Close()
	target := path.Join(doc.Root, directory)
	for _, dir := range []string{doc.Root, target} {
		entry, err := reader.Stat(a.ctx, dir)
		if errors.Is(err, fs.ErrNotExist) {
			if dir == doc.Root && !createRoot {
				return nil, fmt.Errorf(".ket/ is missing; run ket init")
			}
			continue
		}
		if err != nil {
			return nil, err
		}
		if entry.Kind != snapshot.Directory {
			return nil, fmt.Errorf("%s: expected a directory inside the Git worktree", dir)
		}
	}
	root, err := atomicfs.OpenCanonical(repo.Root())
	if err != nil {
		return nil, err
	}
	defer root.Close()
	knowledge, err := root.Subdirectory(doc.Root, createRoot)
	if err != nil {
		return nil, err
	}
	defer knowledge.Close()
	return knowledge.Subdirectory(directory, true)
}
