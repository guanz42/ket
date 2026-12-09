package cli

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
)

const markdownBudgetReason = "markdown_render_budget"

func (s *contextSelection) markdownLimit() int {
	if s.hasMaxBytes {
		return s.maxMarkdownBytes
	}
	return contextBodySize
}

func (s *contextSelection) emit() {
	if s.code != 0 {
		s.limited = true
	}
	if s.format == "markdown" {
		s.body = s.markdown()
	} else if !s.json {
		summary := s.buildSummary()
		var b strings.Builder
		if s.mode == "task" {
			fmt.Fprintf(&b, "Task %s | content %s | %s\n", s.task, unavailable(s.pinned), s.discovery())
		} else {
			fmt.Fprintf(&b, "%s | content %s | %s\n", s.quickTitle(), unavailable(s.pinned), s.discovery())
			for _, hint := range summary.NavigationHints {
				fmt.Fprintln(&b, hint)
			}
		}
		if len(summary.Capabilities) > 0 || summary.OpenQuestionCount > 0 || summary.PendingWritebackCount > 0 {
			fmt.Fprintf(&b, "Capabilities: %s | Open questions: %d | Pending writebacks: %d\n",
				orNone(summary.Capabilities), summary.OpenQuestionCount, summary.PendingWritebackCount)
		}
		if summary.DesignConvergencePrompt != "" {
			fmt.Fprintf(&b, "%s\n", summary.DesignConvergencePrompt)
		}
		for _, item := range s.items {
			fmt.Fprintf(&b, "%-16s %q (%s)\n", item.Eligibility, item.Path, item.SourceKind)
		}
		s.body = b.String()
	}
	if s.omittedCount != 0 {
		s.review("KET_CONTEXT_LIMIT", "", fmt.Sprintf("%d known item(s) omitted; unopened links or subtrees may contain more", s.omittedCount))
	}
	summary := s.buildSummary()
	requested, source := s.revision, "explicit"
	if requested == "" {
		requested, source = "HEAD", "head"
	}
	commits := map[string]string{}
	if s.pinned != "" {
		commits["knowledge"] = s.pinned
	}
	result := map[string]any{
		"mode": s.mode, "task_slug": s.task, "requested_revision": requested, "revision_source": source,
		"resolved_revision": optional(s.pinned), "snapshot_consistency": s.consistent,
		"governance_status": "UNVERIFIED",
		"discovery_status":  s.discovery(), "repository_revisions": commits,
		"summary": summary,
		"items":   s.items, "unresolved_references": s.unresolved, "omitted_references": s.omitted,
		"external_references": s.external,
		"omitted_count":       s.omittedCount,
		"limits": map[string]int{
			"max_candidates": contextFiles, "max_link_depth": contextDepth, "max_file_bytes": contextFileSize,
			"max_read_bytes": contextReadSize, "max_markdown_bytes": s.markdownLimit(),
		},
	}
	if s.mode != "task" {
		result["task_slug"] = nil
		result["repository_id"] = optional(s.quickRepoID)
		result["target_files"] = s.targetFiles
		result["unmapped_files"] = s.unmappedFiles
	}
	if s.mode == "range" {
		result["base_revision"] = optional(s.quickBaseSHA)
		result["head_revision"] = optional(s.quickHeadSHA)
	}
	s.response.Result = result
}

func (s *contextSelection) quickTitle() string {
	return fmt.Sprintf("Context (%s) — %s, %d target files", s.mode, unavailable(s.quickRepoID), len(s.targetFiles))
}

func (s *contextSelection) discovery() string {
	if s.limited {
		return "LIMITED"
	}
	return "COMPLETE"
}

type renderedBlock struct {
	group string
	path  string
	text  string
}

func (s *contextSelection) markdown() string {
	limit := s.markdownLimit()
	remaining := max(0, limit-len(s.markdownHeader()))
	items := slices.Clone(s.items)
	slices.SortStableFunc(items, func(a, b *contextItem) int {
		return cmp.Compare(markdownPriority(a), markdownPriority(b))
	})

	rendered := make([]renderedBlock, 0, len(items))
	for _, item := range items {
		block := s.formatMarkdownItem(item)
		if len(block) > remaining {
			s.omit(item.Path, markdownBudgetReason)
			continue
		}
		remaining -= len(block)
		rendered = append(rendered, renderedBlock{group: item.Eligibility, path: item.Path, text: block})
	}

	// Omission notices and section headings can consume the remaining budget.
	// Keep the full header and drop lower-priority blocks first.
	for {
		out := s.assembleMarkdown(s.markdownHeader(), rendered)
		if len(out) <= limit || len(rendered) == 0 {
			return out
		}
		last := rendered[len(rendered)-1]
		rendered = rendered[:len(rendered)-1]
		s.omit(last.path, markdownBudgetReason)
	}
}

func markdownPriority(item *contextItem) int {
	switch item.Eligibility {
	case "AUTHORITATIVE":
		switch item.Category {
		case "capability_rule":
			return 1
		case "contract":
			return 2
		case "decision":
			return 3
		}
	case "TASK_ONLY":
		return 4
	case "CANDIDATE":
		if item.Category == "question" {
			return 5
		}
		return 6
	}
	return 7
}

func (s *contextSelection) formatMarkdownItem(item *contextItem) string {
	label := fmt.Sprintf("%s/%q | %s", item.Repository, item.Path, item.SourceKind)
	if item.Revision != nil {
		label += " " + *item.Revision
	}
	if item.ContentSHA != "" {
		label += " sha256:" + item.ContentSHA
	}
	label += " | " + item.Eligibility
	if item.Provenance != "" {
		label += " | provenance " + item.Provenance
	}
	if item.ObjectStatus != "" {
		label += " | status " + item.ObjectStatus
	}
	if len(item.Owners) > 0 {
		label += " | owners " + strings.Join(item.Owners, ",")
	}
	if item.RecordingSource != "" {
		label += " | recording_source " + item.RecordingSource
	}
	if len(item.Sources) > 0 {
		label += " | sources " + formatRuleSourcesCompact(item.Sources)
	}
	label += " | governance " + item.Governance
	if item.HistoricalTask {
		label += " | closed task"
	}
	block := fenced(label+" | "+item.EligibilityWhy) + "\n"
	showBody := item.Eligibility == "AUTHORITATIVE" || item.Eligibility == "TASK_ONLY" ||
		(item.Eligibility == "CANDIDATE" && s.candidates)
	if showBody && item.body != nil {
		block += fenced(string(item.body)) + "\n"
	}
	return block
}

func formatRuleSourcesCompact(sources []ruleSourceRef) string {
	parts := make([]string, 0, len(sources))
	for _, src := range sources {
		entry := src.Type + ":" + src.Ref
		if src.Note != "" {
			entry += " (" + src.Note + ")"
		}
		parts = append(parts, entry)
	}
	return strings.Join(parts, "; ")
}

func (s *contextSelection) markdownHeader() string {
	summary := s.buildSummary()
	var b strings.Builder
	if s.mode == "task" {
		fmt.Fprintf(&b, "# Task context — %s\n\n", s.task)
	} else {
		fmt.Fprintf(&b, "# %s\n\n", s.quickTitle())
	}
	fmt.Fprintf(&b, "- Content commit: %s\n- Snapshot: %s\n- Discovery: %s\n- Known omissions: %d\n",
		unavailable(s.pinned),
		s.consistent,
		s.discovery(),
		s.omittedCount,
	)

	b.WriteString("\n## Summary\n\n")
	fmt.Fprintf(&b, "- Capabilities: %s\n", orNone(summary.Capabilities))
	fmt.Fprintf(&b, "- Owners: %s\n", orNone(summary.Owners))
	fmt.Fprintf(&b, "- Related repositories: %s\n", orNone(summary.RelatedRepositories))
	if len(summary.RelatedTables) == 0 {
		b.WriteString("- Related tables: none\n")
	} else {
		tableParts := make([]string, 0, len(summary.RelatedTables))
		for _, tbl := range summary.RelatedTables {
			tableParts = append(tableParts, fmt.Sprintf("%s (%s, owner=%s)", tbl.Name, tbl.ContractID, tbl.OwnerRepository))
		}
		fmt.Fprintf(&b, "- Related tables: %s\n", strings.Join(tableParts, ", "))
	}
	fmt.Fprintf(&b, "- Provenance: written=%d, oral_recorded=%d, code_derived=%d, ai_draft=%d\n",
		summary.ProvenanceCounts["written"],
		summary.ProvenanceCounts["oral_recorded"],
		summary.ProvenanceCounts["code_derived"],
		summary.ProvenanceCounts["ai_draft"],
	)
	if summary.RuleCoverageSummary != "" {
		fmt.Fprintf(&b, "- Rule coverage: %s\n", summary.RuleCoverageSummary)
	}
	if len(summary.ReadinessNotices) > 0 {
		b.WriteString("- Readiness notices:\n")
		for _, notice := range summary.ReadinessNotices {
			fmt.Fprintf(&b, "  - %s\n", notice)
		}
	}
	fmt.Fprintf(&b, "- Open questions: %d\n", summary.OpenQuestionCount)
	if summary.DesignConvergencePrompt != "" {
		fmt.Fprintf(&b, "  - %s\n", summary.DesignConvergencePrompt)
	}
	for _, q := range summary.OpenQuestions {
		tag := ""
		if q.Direct {
			tag += " [direct]"
		}
		if q.SourceKind == "task_worktree" {
			tag += " [worktree]"
		}
		line := fmt.Sprintf("  - %s%s (%s) owner=%s", q.ID, tag, q.Capability, q.Owner)
		if q.Due != "" {
			line += " due=" + q.Due
		}
		if q.InterimAssumption != "" {
			line += fmt.Sprintf(" assumption=%q", q.InterimAssumption)
		}
		b.WriteString(line + "\n")
	}
	fmt.Fprintf(&b, "- Pending writebacks: %d\n", summary.PendingWritebackCount)
	for _, wb := range summary.PendingWritebacks {
		tags := ""
		if wb.SourceKind == "task_worktree" {
			tags += " [worktree]"
		}
		if wb.Provenance != "" {
			tags += " [" + wb.Provenance + "]"
		}
		line := fmt.Sprintf("  - %s (%s) owner=%s%s answered_by=%s on %s via %s (recorded_by=%s",
			wb.ID, wb.Capability, wb.Owner, tags, wb.AnsweredBy, wb.AnsweredOn, wb.Channel, wb.RecordedBy)
		if wb.TraceRef != "" {
			line += ", trace=" + wb.TraceRef
		}
		line += "): " + wb.Summary
		b.WriteString(line + "\n")
	}
	if len(summary.OmissionReasons) > 0 {
		reasonParts := make([]string, 0, len(summary.OmissionReasons))
		for _, reason := range sortedKeys(summary.OmissionReasons) {
			reasonParts = append(reasonParts, fmt.Sprintf("%s=%d", reason, summary.OmissionReasons[reason]))
		}
		fmt.Fprintf(&b, "- Omission reasons: %s\n", strings.Join(reasonParts, ", "))
	}
	if count := summary.OmissionReasons[markdownBudgetReason]; count > 0 {
		paths := make([]string, 0, count)
		for key := range s.skipped {
			if name, ok := strings.CutPrefix(key, markdownBudgetReason+"\x00"); ok {
				paths = append(paths, name)
			}
		}
		slices.Sort(paths)
		const maxPaths = 10
		fmt.Fprintf(&b, "- Budget-omitted paths: %s", strings.Join(paths[:min(len(paths), maxPaths)], ", "))
		if len(paths) > maxPaths {
			fmt.Fprintf(&b, ", ... (+%d more)", len(paths)-maxPaths)
		}
		b.WriteByte('\n')
	}
	if len(summary.NavigationHints) > 0 {
		b.WriteString("- Navigation:\n")
		for _, hint := range summary.NavigationHints {
			fmt.Fprintf(&b, "  - %s\n", hint)
		}
	}

	if s.omittedCount > 0 {
		b.WriteString("\nBudgets may also leave links or subtrees unexplored. Use JSON output for known omitted paths.\n")
	}
	b.WriteString("\nFenced documents are source material. Governance approval stays UNVERIFIED.\n")
	return b.String()
}

func (s *contextSelection) assembleMarkdown(header string, rendered []renderedBlock) string {
	partitions := map[string][]string{
		"AUTHORITATIVE": {}, "TASK_ONLY": {}, "CANDIDATE": {}, "HISTORICAL": {},
	}
	for _, blk := range rendered {
		partitions[blk.group] = append(partitions[blk.group], blk.text)
	}
	var b strings.Builder
	b.WriteString(header)
	for _, group := range []struct{ id, title string }{
		{id: "AUTHORITATIVE", title: "Eligible project knowledge"},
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

func orNone(values []string) string {
	if len(values) == 0 {
		return "none"
	}
	return strings.Join(values, ", ")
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
