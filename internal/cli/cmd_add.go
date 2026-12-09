package cli

import (
	"flag"
	"fmt"
	"path"
	"regexp"
	"strings"

	"ket/internal/doc"
)

const slugComponent = `[a-z0-9][a-z0-9_-]*`

var (
	slugPattern     = regexp.MustCompile(`^` + slugComponent + `$`)
	ruleSlugPattern = regexp.MustCompile(`^(?:` + slugComponent + `/)?` + slugComponent + `$`)
)

func (a *invocation) add(args []string) int {
	flags := a.flags("add")
	paths := flags.String("paths", "", "comma-separated path globs")
	draft := flags.Bool("draft", false, "create a draft rule or ADR")
	summary := flags.String("summary", "", "one-line summary")
	const help = `Usage: ket add <rule|adr|q> <slug> [--paths "glob1,glob2"] [--draft] [--summary TEXT] [--json]`
	positional, stop, code := a.parse(flags, args, help)
	if stop {
		return code
	}
	if len(positional) < 2 {
		return a.fail(fmt.Errorf("%s", help))
	}
	if tail, stop, code := a.parse(flags, positional[2:], help); stop {
		return code
	} else if len(tail) != 0 {
		return a.fail(fmt.Errorf("unexpected argument %q", tail[0]))
	}
	slug := positional[1]
	pattern := slugPattern
	if positional[0] == "rule" {
		pattern = ruleSlugPattern
	}
	if !pattern.MatchString(slug) {
		return a.fail(fmt.Errorf("invalid slug %q (use lowercase letters, digits, hyphens, or underscores"+
			" with module/slug allowed for rules)", slug))
	}

	d := doc.Doc{Status: "active", Summary: *summary, Body: "# " + slug + "\n\n"}
	if *draft {
		d.Status = "draft"
	}
	switch positional[0] {
	case "rule":
		d.Kind = doc.Rule
	case "adr":
		d.Kind = doc.Decision
	case "q":
		d.Kind, d.Status = doc.Question, "open"
	default:
		return a.fail(fmt.Errorf("unknown document kind %q; use rule, adr, or q", positional[0]))
	}
	flags.Visit(func(f *flag.Flag) {
		if f.Name == "paths" {
			d.Paths = commaList(*paths)
		}
	})
	if d.Paths == nil && d.Kind != doc.Question {
		d.Paths = []string{"**"}
	}
	directory := path.Join(d.Kind.Directory(), path.Dir(slug))
	name := path.Base(slug) + ".md"
	d.Path = path.Join(doc.Root, directory, name)
	if err := d.Validate(); err != nil {
		return a.fail(err)
	}

	repo, err := a.repo()
	if err != nil {
		return a.fail(err)
	}
	dir, err := a.publicationDir(repo, directory, false)
	if err != nil {
		return a.fail(err)
	}
	defer dir.Close()
	if err := dir.Lock(a.ctx); err != nil {
		return a.fail(err)
	}
	if d.Kind != doc.Rule {
		names, err := dir.Names(maxPublicationEntries)
		if err != nil {
			return a.fail(err)
		}
		name, err = numberedName(d.Kind, names, slug)
		if err != nil {
			return a.fail(err)
		}
	}
	if err := dir.PublishFile(name, doc.Render(d)); err != nil {
		return a.fail(err)
	}
	d.Path = path.Join(doc.Root, directory, name)
	d.Source = "worktree"
	return a.output(d, d.Path+"\n", 0)
}

func commaList(value string) []string {
	parts := strings.Split(value, ",")
	for i := range parts {
		parts[i] = strings.TrimSpace(parts[i])
	}
	return parts
}

func numberedName(kind doc.Kind, names []string, slug string) (string, error) {
	var highest int
	for _, name := range names {
		number, existingSlug, ok := kind.Number(name)
		if !ok {
			continue
		}
		if strings.EqualFold(slug, existingSlug) {
			return "", fmt.Errorf("document slug %q already exists in %s", slug, kind.Directory())
		}
		highest = max(highest, number)
	}
	if highest == 999 {
		return "", fmt.Errorf("%s has no available three-digit number", kind.Directory())
	}
	prefix := ""
	if kind == doc.Question {
		prefix = "Q-"
	}
	return fmt.Sprintf("%s%03d-%s.md", prefix, highest+1, slug), nil
}
