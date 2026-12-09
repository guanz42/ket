package cli

import (
	"cmp"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"slices"
	"strings"

	"ket/internal/doc"
	"ket/internal/snapshot"
)

type contextResult struct {
	Markdown      string    `json:"markdown"`
	KnowledgeRev  string    `json:"knowledge_rev"`
	TargetFiles   []string  `json:"target_files"`
	UnmappedFiles []string  `json:"unmapped_files"`
	MatchedDocs   []doc.Doc `json:"matched_docs"`
	OmittedDocs   []doc.Doc `json:"omitted_docs"`
	OpenQuestions []doc.Doc `json:"open_questions"`
	StaleDocs     []doc.Doc `json:"stale_docs"`
}

func (a *invocation) context(args []string) int {
	flags := a.flags("context")
	var targets targetOptions
	targets.register(flags, true)
	rev := flags.String("rev", "", "use a fixed Git knowledge snapshot (defaults to HEAD)")
	maxBytes := flags.Int("max-bytes", 0, "Markdown output byte budget")
	includeDrafts := flags.Bool("include-drafts", false, "include committed drafts and worktree changes")
	const help = "Usage: ket context (--base REV [--head REV] | --worktree | --files FILES) " +
		"[--rev SHA] [--max-bytes N] [--include-drafts] [--json]"
	if _, stop, code := a.parse(flags, args, help); stop {
		return code
	}
	if err := targets.validate(true); err != nil {
		return a.fail(err)
	}
	var hasBudget bool
	flags.Visit(func(f *flag.Flag) { hasBudget = hasBudget || f.Name == "max-bytes" })
	if hasBudget && (*maxBytes <= 0 || *maxBytes > doc.MaxBytes) {
		return a.fail(fmt.Errorf("--max-bytes must be in 1..%d", doc.MaxBytes))
	}

	g, err := a.gitState()
	if err != nil {
		return a.fail(err)
	}
	tree, sha, err := g.gitTree(*rev)
	if err != nil {
		return a.fail(err)
	}
	library, err := g.committedLibrary(tree)
	if err != nil {
		return a.fail(err)
	}
	files, err := targets.paths(g)
	if err != nil {
		return a.fail(err)
	}
	if !hasBudget {
		*maxBytes = library.Config.MaxBytes
	}
	drafts := []doc.Doc{}
	if *includeDrafts {
		drafts, err = g.worktreeDrafts(tree, library.Docs)
		if err != nil {
			return a.fail(err)
		}
	}
	ranked := rankDocs(library.Docs, drafts, files, *includeDrafts)

	result := contextResult{
		KnowledgeRev: sha, TargetFiles: files, MatchedDocs: []doc.Doc{}, OpenQuestions: []doc.Doc{},
		UnmappedFiles: mappedFiles(library.Docs, files, library.Config.IgnorePaths),
	}
	authority := []doc.Doc{}
	for _, item := range ranked {
		result.MatchedDocs = append(result.MatchedDocs, item.doc)
		switch item.section() {
		case authoritative:
			authority = append(authority, item.doc)
		case openQuestions:
			result.OpenQuestions = append(result.OpenQuestions, item.doc)
		}
	}
	result.StaleDocs, err = g.staleDocs(authority, sha)
	if err != nil {
		return a.fail(err)
	}
	result.Markdown, result.OmittedDocs, err = renderContext(result, ranked, *maxBytes)
	if err != nil {
		return a.fail(err)
	}
	return a.output(result, result.Markdown, 0)
}

func (g *gitState) committedLibrary(tree *snapshot.GitTreeReader) (doc.Library, error) {
	knowledge, err := tree.Subtree(g.ctx, doc.Root)
	if errors.Is(err, fs.ErrNotExist) {
		// A newly initialized worktree can have no committed knowledge yet.
		worktree, err := g.worktree()
		if err != nil {
			return doc.Library{}, err
		}
		worktree.Close()
		return doc.Library{Config: doc.DefaultConfig(), Docs: []doc.Doc{}, Errors: []string{}}, nil
	}
	if err != nil {
		return doc.Library{}, err
	}
	library, err := doc.Load(g.ctx, knowledge)
	if err != nil {
		return doc.Library{}, err
	}
	return library, knowledgeErrors(library.Errors)
}

func (g *gitState) worktreeDrafts(tree *snapshot.GitTreeReader, committed []doc.Doc) ([]doc.Doc, error) {
	drafts := []doc.Doc{}
	worktree, err := g.worktree()
	if errors.Is(err, fs.ErrNotExist) {
		return drafts, nil
	}
	if err != nil {
		return nil, err
	}
	defer worktree.Close()
	library, err := doc.Load(g.ctx, worktree)
	if err != nil {
		return nil, err
	}
	if err := knowledgeErrors(library.Errors); err != nil {
		return nil, err
	}

	head, err := g.resolve("HEAD")
	if err != nil {
		return nil, err
	}
	headIsBaseline := tree.Identity().Revision == head
	if !headIsBaseline {
		tree, _, err = g.gitTree(head)
		if err != nil {
			return nil, err
		}
	}
	digests := make(map[string][32]byte, len(committed))
	if headIsBaseline {
		for _, d := range committed {
			digests[d.Path] = d.Digest
		}
	}
	for _, d := range library.Docs {
		if !eligible(d) {
			continue
		}
		if headIsBaseline {
			if checksum, exists := digests[d.Path]; exists && checksum == d.Digest {
				continue
			}
		} else {
			original, err := tree.ReadFile(g.ctx, d.Path)
			missing := errors.Is(err, fs.ErrNotExist) || errors.Is(err, snapshot.ErrNotFile)
			if !missing && err != nil && !errors.Is(err, snapshot.ErrBoundary) {
				return nil, err
			}
			if err == nil && original.SHA256 == d.Digest {
				continue
			}
		}
		drafts = append(drafts, d)
	}
	return drafts, nil
}

const (
	authoritative = "AUTHORITATIVE"
	openQuestions = "OPEN_QUESTIONS"
	draftSection  = "DRAFT"
)

type rankedDoc struct {
	doc         doc.Doc
	priority    int
	specificity int
}

func (item rankedDoc) section() string {
	switch item.priority {
	case 3:
		return openQuestions
	case 4:
		return draftSection
	default:
		return authoritative
	}
}

func eligible(d doc.Doc) bool {
	return d.Status == "active" || d.Status == "open" || d.Status == "draft"
}

func rankDocs(committed, overlay []doc.Doc, files []string, includeDrafts bool) []rankedDoc {
	ranked := []rankedDoc{}
	overlaid := make(map[string]bool, len(overlay))
	for _, d := range overlay {
		overlaid[d.Path] = true
		if matchesAny(d, files) {
			ranked = append(ranked, rankedDoc{doc: d, priority: 4})
		}
	}
	for _, d := range committed {
		if !eligible(d) || !matchesAny(d, files) {
			continue
		}
		item := rankedDoc{doc: d}
		switch {
		case d.Status == "draft":
			if !includeDrafts || overlaid[d.Path] {
				continue
			}
			item.priority = 4
		case d.Kind == doc.Question:
			item.priority = 3
		case d.Kind == doc.Decision:
			item.priority = 2
		default:
			for _, pattern := range d.Paths {
				if slices.ContainsFunc(files, func(file string) bool { return doc.Match(pattern, file) }) {
					item.specificity = max(item.specificity, doc.Specificity(pattern))
				}
			}
			if item.specificity == 0 {
				item.priority = 1
			}
		}
		ranked = append(ranked, item)
	}
	slices.SortFunc(ranked, func(x, y rankedDoc) int {
		return cmp.Or(cmp.Compare(x.priority, y.priority), cmp.Compare(y.specificity, x.specificity),
			strings.Compare(x.doc.Path, y.doc.Path))
	})
	return ranked
}
