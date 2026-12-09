package cli

import (
	"fmt"
	"strconv"
	"strings"

	"ket/internal/doc"
)

const omittedHeading = "\n## Omitted (budget)\n\n"

func renderContext(result contextResult, ranked []rankedDoc, limit int) (string, []doc.Doc, error) {
	header := fmt.Sprintf(
		"# KET context\nKnowledge revision: %s\nTarget files: %d\nUnmapped files: %d\n",
		result.KnowledgeRev,
		len(result.TargetFiles),
		len(result.UnmappedFiles),
	)
	room := limit - len(header)
	if room < 0 {
		return "", nil, fmt.Errorf("--max-bytes must allow %d bytes for context metadata", len(header))
	}

	sections, omitted := packDocs(ranked, room)
	if len(omitted) == 0 {
		return header + sections, omitted, nil
	}
	fallback := len(omittedHeading) + len(omittedCount(len(ranked)))
	if room < fallback {
		return "", nil, fmt.Errorf("--max-bytes must allow %d bytes for context metadata and omissions", len(header)+fallback)
	}

	sections, omitted = packDocs(ranked, room-fallback)
	footer := omittedText(omitted, room-len(sections))
	return header + sections + footer, omitted, nil
}

func packDocs(ranked []rankedDoc, remaining int) (string, []doc.Doc) {
	var b strings.Builder
	omitted := []doc.Doc{}
	section := ""
	for _, item := range ranked {
		nextSection := item.section()
		heading := ""
		if section != nextSection {
			heading = "\n## " + nextSection + "\n"
		}
		d := item.doc
		title := "\n### " + strconv.Quote(d.Path)
		if nextSection == draftSection {
			title += " (" + d.Source + ")"
		}
		title += "\n\n"
		size := len(heading) + len(title) + len(d.Body) + 1
		if size > remaining {
			omitted = append(omitted, d)
			continue
		}
		b.WriteString(heading)
		b.WriteString(title)
		b.WriteString(d.Body)
		b.WriteByte('\n')
		remaining -= size
		section = nextSection
	}
	return b.String(), omitted
}

func omittedLine(d doc.Doc) string {
	item := "- " + strconv.Quote(d.Path)
	if d.Summary != "" {
		item += " — " + d.Summary
	}
	return item + "\n"
}

func omittedCount(n int) string { return fmt.Sprintf("- %d more document(s)\n", n) }

func omittedText(omitted []doc.Doc, room int) string {
	var b strings.Builder
	b.WriteString(omittedHeading)
	for i, d := range omitted {
		line := omittedLine(d)
		left := len(omitted) - i - 1
		extra := 0
		if left != 0 {
			extra = len(omittedCount(left))
		}
		if b.Len()+len(line)+extra > room {
			b.WriteString(omittedCount(left + 1))
			break
		}
		b.WriteString(line)
	}
	return b.String()
}
