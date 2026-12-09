package cli

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"ket/internal/doc"
)

type listedDoc struct {
	doc.Doc
	Stale bool `json:"stale"`
}

func (a *invocation) ls(args []string) int {
	flags := a.flags("ls")
	status := flags.String("status", "", "filter by document status")
	staleOnly := flags.Bool("stale", false, "show only stale documents")
	tag := flags.String("tag", "", "filter by tag")
	const help = "Usage: ket ls [--status active|draft|open|archived|superseded|resolved] [--stale] [--tag TAG] [--json]"
	if _, stop, code := a.parse(flags, args, help); stop {
		return code
	}
	if *status != "" && !doc.ValidStatus(*status) {
		return a.fail(fmt.Errorf("unknown status %q", *status))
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

	library, err := doc.Load(a.ctx, worktree)
	if err != nil {
		return a.fail(err)
	}
	if err := knowledgeErrors(library.Errors); err != nil {
		return a.fail(err)
	}
	filtered := []doc.Doc{}
	for _, d := range library.Docs {
		if (*status == "" || *status == d.Status) && (*tag == "" || slices.Contains(d.Tags, *tag)) {
			filtered = append(filtered, d)
		}
	}
	stale, err := g.staleDocs(filtered, "")
	if err != nil {
		return a.fail(err)
	}
	stalePaths := map[string]bool{}
	for _, d := range stale {
		stalePaths[d.Path] = true
	}
	result := []listedDoc{}
	var b strings.Builder
	for _, d := range filtered {
		if *staleOnly && !stalePaths[d.Path] {
			continue
		}
		result = append(result, listedDoc{Doc: d, Stale: stalePaths[d.Path]})
		fmt.Fprintf(&b, "%s %s %s", d.Kind, d.Status, strconv.Quote(d.Path))
		if len(d.Paths) != 0 {
			fmt.Fprintf(&b, " [%s]", strings.Join(d.Paths, ", "))
		}
		if d.VerifiedAt != "" {
			fmt.Fprintf(&b, " verified_at=%s", d.VerifiedAt)
		}
		if stalePaths[d.Path] {
			b.WriteString(" (stale)")
		}
		if d.Summary != "" {
			fmt.Fprintf(&b, " — %s", d.Summary)
		}
		b.WriteByte('\n')
	}
	return a.output(map[string][]listedDoc{"docs": result}, b.String(), 0)
}
