package cli

import (
	"fmt"
	"strconv"
	"strings"

	"ket/internal/doc"
)

type checkResult struct {
	KnowledgeRev  string    `json:"knowledge_rev,omitempty"`
	Errors        []string  `json:"errors"`
	TargetFiles   []string  `json:"target_files"`
	AffectedDocs  []doc.Doc `json:"affected_docs"`
	OpenQuestions []doc.Doc `json:"open_questions"`
	StaleDocs     []doc.Doc `json:"stale_docs"`
	UnmappedFiles []string  `json:"unmapped_files"`
}

func (a *invocation) check(args []string) int {
	flags := a.flags("check")
	var targets targetOptions
	targets.register(flags, false)
	rev := flags.String("rev", "", "use a fixed Git knowledge snapshot for staleness, impact, and coverage")
	strict := flags.Bool("strict", false, "fail on stale documents or open questions")
	const help = "Usage: ket check [--base REV [--head REV] | --worktree] [--rev SHA] [--strict] [--json]"
	if _, stop, code := a.parse(flags, args, help); stop {
		return code
	}
	if err := targets.validate(false); err != nil {
		return a.fail(err)
	}
	g, err := a.gitState()
	if err != nil {
		return a.fail(err)
	}
	worktree, err := g.worktree()
	if err != nil {
		return a.fail(err)
	}
	defer worktree.Close()
	working, err := doc.Load(a.ctx, worktree)
	if err != nil {
		return a.fail(err)
	}

	result := checkResult{
		Errors: working.Errors, TargetFiles: []string{}, AffectedDocs: []doc.Doc{},
		OpenQuestions: []doc.Doc{}, StaleDocs: []doc.Doc{}, UnmappedFiles: []string{},
	}
	if len(result.Errors) != 0 {
		return a.output(result, result.text(), 1)
	}
	routing := working
	if *rev != "" {
		tree, sha, err := g.gitTree(*rev)
		if err != nil {
			return a.fail(err)
		}
		knowledge, err := tree.Subtree(a.ctx, doc.Root)
		if err != nil {
			return a.fail(err)
		}
		routing, err = doc.Load(a.ctx, knowledge)
		if err != nil {
			return a.fail(err)
		}
		result.KnowledgeRev = sha
		if len(routing.Errors) != 0 {
			result.Errors = routing.Errors
			return a.output(result, result.text(), 1)
		}
	}
	result.TargetFiles, err = targets.paths(g)
	if err != nil {
		return a.fail(err)
	}
	result.StaleDocs, err = g.staleDocs(routing.Docs, result.KnowledgeRev)
	if err != nil {
		return a.fail(err)
	}
	for _, d := range routing.Docs {
		if targets.specified() && !matchesAny(d, result.TargetFiles) {
			continue
		}
		switch {
		case d.Status == "active" && targets.specified():
			result.AffectedDocs = append(result.AffectedDocs, d)
		case d.Status == "open":
			result.OpenQuestions = append(result.OpenQuestions, d)
		}
	}
	result.UnmappedFiles = mappedFiles(routing.Docs, result.TargetFiles, routing.Config.IgnorePaths)
	code := 0
	if *strict && (len(result.StaleDocs) != 0 || len(result.OpenQuestions) != 0) {
		code = 1
	}
	return a.output(result, result.text(), code)
}

func (r checkResult) text() string {
	var b strings.Builder
	if len(r.Errors) == 0 {
		b.WriteString("Knowledge structure OK\n")
	}
	for _, problem := range r.Errors {
		fmt.Fprintf(&b, "Error: %s\n", problem)
	}
	for _, d := range r.StaleDocs {
		fmt.Fprintf(&b, "Warning: stale %s (verified at %s)\n", strconv.Quote(d.Path), d.VerifiedAt)
	}
	for _, d := range r.AffectedDocs {
		fmt.Fprintf(&b, "Affected: %s\n", strconv.Quote(d.Path))
	}
	for _, d := range r.OpenQuestions {
		fmt.Fprintf(&b, "Warning: open question %s\n", strconv.Quote(d.Path))
	}
	for _, file := range r.UnmappedFiles {
		fmt.Fprintf(&b, "Unmapped: %s\n", strconv.Quote(file))
	}
	return b.String()
}
