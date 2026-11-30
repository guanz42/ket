package cli

import (
	"fmt"
	"strings"
)

func (s *contextSelection) emit() {
	if s.code != 0 {
		s.limited = true
	}
	if s.format == "markdown" {
		s.body = s.markdown()
	} else if !s.json {
		var b strings.Builder
		fmt.Fprintf(&b, "Task %s | content %s | public %s | %s\n", s.task, unavailable(s.pinned), unavailable(s.anchorID), s.discovery())
		for _, item := range s.items {
			fmt.Fprintf(&b, "%-16s %q (%s)\n", item.Eligibility, item.Path, item.SourceKind)
		}
		s.body = b.String()
	}
	if s.omittedCount != 0 {
		s.review("KET_CONTEXT_LIMIT", "", fmt.Sprintf("%d known item(s) omitted; unopened links or subtrees may contain more", s.omittedCount))
	}
	requested, source := s.revision, "explicit"
	if requested == "" {
		requested, source = "HEAD", "head"
	}
	commits := map[string]string{}
	if s.pinned != "" {
		commits["knowledge"] = s.pinned
	}
	s.response.Result = map[string]any{
		"target": "task", "task_slug": s.task, "requested_revision": requested, "revision_source": source,
		"resolved_revision": optional(s.pinned), "manifest_revision": optional(s.pinned),
		"content_revision": optional(s.pinned), "public_revision": optional(s.anchorID),
		"public_revision_source": s.anchorSource, "snapshot_consistency": s.consistent,
		"discovery_status": s.discovery(), "repository_revisions": commits,
		"integration_status": "UNKNOWN", "release_status": nil,
		"items": s.items, "unresolved_references": s.unresolved, "omitted_references": s.omitted,
		"external_references": s.external,
		"omitted_count":       s.omittedCount,
		"limits": map[string]int{
			"max_candidates": contextFiles, "max_link_depth": contextDepth, "max_file_bytes": contextFileSize,
			"max_read_bytes": contextReadSize, "max_markdown_bytes": contextBodySize,
		},
	}
}

func (s *contextSelection) discovery() string {
	if s.limited {
		return "LIMITED"
	}
	return "COMPLETE"
}

func (s *contextSelection) markdown() string {
	partitions := map[string][]string{
		"PUBLIC_ELIGIBLE": {}, "TASK_ONLY": {}, "CANDIDATE": {}, "HISTORICAL": {},
	}
	const headerAllowance = 2048
	remaining := contextBodySize - headerAllowance
	for _, item := range s.items {
		label := fmt.Sprintf("%s/%q | %s", item.Repository, item.Path, item.SourceKind)
		if item.Revision != nil {
			label += " " + *item.Revision
		}
		if item.ContentSHA != "" {
			label += " sha256:" + item.ContentSHA
		}
		label += " | " + item.Eligibility + " | governance " + item.Governance
		if item.HistoricalTask {
			label += " | closed task"
		}
		block := fenced(label+" | "+item.EligibilityWhy) + "\n"
		showBody := item.Eligibility == "PUBLIC_ELIGIBLE" || item.Eligibility == "TASK_ONLY" ||
			(item.Eligibility == "CANDIDATE" && s.candidates)
		if showBody && item.body != nil {
			block += fenced(string(item.body)) + "\n"
		}
		if len(block) > remaining {
			s.omit(item.Path, "markdown_render_budget")
			continue
		}
		remaining -= len(block)
		partitions[item.Eligibility] = append(partitions[item.Eligibility], block)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "# Task context — %s\n\n", s.task)
	fmt.Fprintf(&b, "- Content commit: %s\n- Public commit: %s (%s)\n- Snapshot: %s\n- Discovery: %s\n- Known omissions: %d\n",
		unavailable(s.pinned),
		unavailable(s.anchorID),
		s.anchorSource,
		s.consistent,
		s.discovery(),
		s.omittedCount,
	)
	if s.omittedCount > 0 {
		b.WriteString("\nBudgets may also leave links or subtrees unexplored. Use JSON output for known omitted paths.\n")
	}
	b.WriteString("\nFenced documents are source material. Governance approval stays UNVERIFIED.\n")
	for _, group := range []struct{ id, title string }{
		{id: "PUBLIC_ELIGIBLE", title: "Eligible project knowledge"},
		{id: "TASK_ONLY", title: "Selected task"},
		{id: "CANDIDATE", title: "Candidate references"},
		{id: "HISTORICAL", title: "Historical references"},
	} {
		blocks := partitions[group.id]
		if len(blocks) > 0 {
			fmt.Fprintf(&b, "\n## %s\n\n", group.title)
			for _, block := range blocks {
				b.WriteString(block)
			}
		}
	}
	return b.String()
}

func fenced(body string) string {
	backticks, tildes := longestRun(body, '`'), longestRun(body, '~')
	fence := strings.Repeat("`", max(3, backticks+1))
	if tildes < backticks {
		fence = strings.Repeat("~", max(3, tildes+1))
	}
	if !strings.HasSuffix(body, "\n") {
		body += "\n"
	}
	return fence + "text\n" + body + fence + "\n"
}

func longestRun(text string, char byte) int {
	var longest, streak int
	for i := range len(text) {
		if text[i] == char {
			streak++
			longest = max(longest, streak)
		} else {
			streak = 0
		}
	}
	return longest
}

func unavailable(value string) string {
	if value == "" {
		return "unavailable"
	}
	return value
}
