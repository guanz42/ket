package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"slices"
	"strings"
	"time"

	"ket/internal/snapshot"
	"ket/schemas/v2"
)

type taskStatusCapability struct {
	ID                   string `json:"id"`
	Declared             bool   `json:"declared"`
	RuleCount            int    `json:"rule_count"`
	RecordedRuleCount    int    `json:"recorded_rule_count"`
	CoverageEnabledCount int    `json:"coverage_enabled_count"`
	VerifiedAgainstCount int    `json:"verified_against_count"`
}

type taskStatusContract struct {
	ID     string `json:"id"`
	Exists bool   `json:"exists"`
}

type taskStatusQuestion struct {
	ID                string   `json:"id"`
	Exists            bool     `json:"exists"`
	Status            string   `json:"status,omitempty"`
	SourceKind        string   `json:"source_kind,omitempty"`
	Owner             string   `json:"owner,omitempty"`
	Due               string   `json:"due,omitempty"`
	Overdue           bool     `json:"overdue"`
	InterimAssumption string   `json:"interim_assumption,omitempty"`
	PendingWriteback  bool     `json:"pending_writeback"`
	WrittenBackTo     []string `json:"written_back_to,omitempty"`
}

func (a *invocation) taskStatus() {
	p := a.discover()
	if p == nil {
		return
	}

	var reader snapshot.SnapshotReader
	var headTree *snapshot.GitTreeReader
	var worktree *snapshot.WorktreeReader
	var knowledgeRev string
	if a.revision != "" {
		tree, err := a.gitTree(p, a.revision)
		if err != nil {
			a.problem(2, "KET_GIT_REV_UNAVAILABLE", "", err)
			return
		}
		reader = tree
		knowledgeRev = tree.Identity().Revision
	} else {
		worktree = a.worktree(p)
		if worktree == nil {
			return
		}
		defer worktree.Close()
		reader = worktree
		headTree = a.optionalHeadTree(p)
		if headTree != nil {
			knowledgeRev = headTree.Identity().Revision
		}
	}

	cfg, err := a.loadConfig(reader)
	if err != nil {
		a.schemaError(2, "KET_CONFIG_INVALID", configFile, err)
		return
	}

	taskDir := path.Join(cfg.Knowledge.Tasks, a.task)
	iterPath := path.Join(taskDir, taskMetadata)
	iterFile, iterSource, err := a.readTaskStatusFile(worktree, headTree, reader, iterPath)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			a.problem(1, "KET_TASK_NOT_FOUND", iterPath, fmt.Errorf("task %q not found", a.task))
			return
		}
		a.problem(1, "KET_TASK_METADATA_INVALID", iterPath, err)
		return
	}
	if err := a.contracts.Validate(v2.Iteration, iterFile.Bytes); err != nil {
		a.schemaError(1, "KET_TASK_METADATA_INVALID", iterPath, err)
		return
	}
	var rec taskRecord
	if err := json.Unmarshal(iterFile.Bytes, &rec); err != nil {
		a.problem(1, "KET_TASK_METADATA_INVALID", iterPath, err)
		return
	}

	asOf := a.asOf
	asOfSource := ""
	if asOf != "" {
		asOfSource = "explicit"
	} else if a.revision == "" {
		asOf = time.Now().Format(time.DateOnly)
		asOfSource = "local_today"
	}
	var asOfDate time.Time
	hasAsOf := false
	if asOf != "" {
		if d, err := parseStrictDate(asOf); err == nil {
			asOfDate = d
			hasAsOf = true
		}
	}

	allRules := a.loadCapabilityRules(reader, cfg, a.readFile)
	rulesByCap := map[string][]capabilityRule{}
	for _, r := range allRules {
		rulesByCap[r.Capability] = append(rulesByCap[r.Capability], r)
	}

	caps := make([]taskStatusCapability, 0, len(rec.Capabilities))
	for _, capID := range rec.Capabilities {
		st := taskStatusCapability{
			ID:       capID,
			Declared: ruleHasCapability(cfg, capID),
		}
		for _, r := range rulesByCap[capID] {
			st.RuleCount++
			if r.Status == "recorded" {
				st.RecordedRuleCount++
			}
			if r.CoverageCheck {
				st.CoverageEnabledCount++
			}
			st.VerifiedAgainstCount += len(r.VerifiedAgainst)
		}
		caps = append(caps, st)
	}

	contracts := make([]taskStatusContract, 0, len(rec.Contracts))
	for _, cid := range rec.Contracts {
		metaPath := path.Join(cfg.Knowledge.Contracts, cid+".meta.json")
		exists := false
		if entry, err := reader.Stat(a, metaPath); err == nil && entry.Kind == snapshot.File {
			exists = true
		}
		contracts = append(contracts, taskStatusContract{ID: cid, Exists: exists})
	}

	questions := make([]taskStatusQuestion, 0, len(rec.Questions))
	counts := map[string]int{
		"open_questions":     0,
		"overdue_questions":  0,
		"pending_writebacks": 0,
		"answered_questions": 0,
		"dropped_questions":  0,
	}
	for _, qid := range rec.Questions {
		metaPath := path.Join(cfg.Knowledge.Questions, qid+".meta.json")
		qFile, qSource, err := a.readTaskStatusFile(worktree, headTree, reader, metaPath)
		if err != nil {
			questions = append(questions, taskStatusQuestion{ID: qid, Exists: false})
			continue
		}
		var q questionRecord
		if err := json.Unmarshal(qFile.Bytes, &q); err != nil {
			questions = append(questions, taskStatusQuestion{ID: qid, Exists: false})
			continue
		}
		wb := make([]string, 0, len(q.WrittenBackTo))
		for _, target := range q.WrittenBackTo {
			if target.Anchor != "" {
				wb = append(wb, target.Path+"#"+target.Anchor)
			} else {
				wb = append(wb, target.Path)
			}
		}
		overdue := false
		if q.Status == "open" && q.Due != "" && hasAsOf {
			if dueDate, err := parseStrictDate(q.Due); err == nil && dueDate.Before(asOfDate) {
				overdue = true
			}
		}
		pendingWB := q.Status == "answered" && len(q.WrittenBackTo) == 0
		switch q.Status {
		case "open":
			counts["open_questions"]++
			if overdue {
				counts["overdue_questions"]++
			}
		case "answered":
			counts["answered_questions"]++
			if pendingWB {
				counts["pending_writebacks"]++
			}
		case "dropped":
			counts["dropped_questions"]++
		}
		questions = append(questions, taskStatusQuestion{
			ID:                qid,
			Exists:            true,
			Status:            q.Status,
			SourceKind:        qSource,
			Owner:             q.Owner,
			Due:               q.Due,
			Overdue:           overdue,
			InterimAssumption: q.InterimAssumption,
			PendingWriteback:  pendingWB,
			WrittenBackTo:     wb,
		})
	}

	repos := make([]string, 0, len(rec.Repositories))
	for _, r := range rec.Repositories {
		repos = append(repos, r.ID)
	}

	nextSteps := []string{}
	if counts["overdue_questions"] > 0 {
		nextSteps = append(nextSteps, fmt.Sprintf("Follow up on %d overdue open question(s) before finalizing", counts["overdue_questions"]))
	}
	if counts["pending_writebacks"] > 0 {
		nextSteps = append(nextSteps, fmt.Sprintf("Write back %d answered question(s) to long-term rules or ADRs and record written_back_to", counts["pending_writebacks"]))
	}
	if rec.Status == "in_progress" {
		nextSteps = append(nextSteps, fmt.Sprintf("Run ket context --task %s --format markdown", a.task))
		nextSteps = append(nextSteps, fmt.Sprintf("Run ket validate --task %s before review or closure", a.task))
	} else {
		nextSteps = append(nextSteps, fmt.Sprintf("Run ket validate --task %s to verify closure evidence", a.task))
	}

	res := map[string]any{
		"task_slug":          rec.TaskSlug,
		"title":              rec.Title,
		"status":             rec.Status,
		"source_type":        rec.SourceType,
		"source":             rec.Source,
		"owner":              rec.Owner,
		"stages":             rec.Stages,
		"knowledge_base_sha": rec.KnowledgeBaseSHA,
		"repositories":       repos,
		"task_directory":     taskDir,
		"source_kind":        iterSource,
		"knowledge_revision": optional(knowledgeRev),
		"capabilities":       caps,
		"contracts":          contracts,
		"questions":          questions,
		"counts":             counts,
		"closure":            rec.Closure,
		"next_steps":         nextSteps,
	}
	if asOf != "" {
		res["as_of"] = asOf
		res["as_of_source"] = asOfSource
	}
	a.response.Result = res
	a.body = formatTaskStatusText(rec, iterSource, repos, caps, contracts, questions, counts, nextSteps)
}

func (a *invocation) readTaskStatusFile(
	worktree *snapshot.WorktreeReader,
	headTree *snapshot.GitTreeReader,
	fallback snapshot.SnapshotReader,
	relPath string,
) (snapshot.Content, string, error) {
	if worktree == nil {
		data, err := fallback.ReadFile(a, relPath)
		return data, "git_tree", err
	}
	wtData, wtErr := worktree.ReadFile(a, relPath)
	if wtErr == nil {
		if headTree != nil {
			if headData, headErr := headTree.ReadFile(a, relPath); headErr == nil && bytes.Equal(wtData.Bytes, headData.Bytes) {
				return wtData, "git_tree", nil
			}
		}
		return wtData, "task_worktree", nil
	}
	if errors.Is(wtErr, fs.ErrNotExist) && headTree != nil {
		headData, headErr := headTree.ReadFile(a, relPath)
		return headData, "git_tree", headErr
	}
	return snapshot.Content{}, "", wtErr
}

func formatTaskStatusText(
	rec taskRecord,
	sourceKind string,
	repos []string,
	caps []taskStatusCapability,
	contracts []taskStatusContract,
	questions []taskStatusQuestion,
	counts map[string]int,
	nextSteps []string,
) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Task %s [%s] (%s)\n", rec.TaskSlug, rec.Status, sourceKind)
	fmt.Fprintf(&b, "Title: %s\n", rec.Title)

	owner := "unassigned"
	if rec.Owner != nil && *rec.Owner != "" {
		owner = *rec.Owner
	}
	source := rec.SourceType
	if rec.Source != nil && *rec.Source != "" {
		source += " (" + *rec.Source + ")"
	}
	base := "none"
	if rec.KnowledgeBaseSHA != nil && *rec.KnowledgeBaseSHA != "" {
		base = shortOID(*rec.KnowledgeBaseSHA)
	}
	fmt.Fprintf(&b, "Owner: %s | Source: %s | Base: %s\n", owner, source, base)
	fmt.Fprintf(&b, "Repositories: %s | Stages: %s\n", orNone(repos), orNone(rec.Stages))

	if len(caps) > 0 {
		fmt.Fprintf(&b, "Capabilities (%d):\n", len(caps))
		for _, c := range caps {
			decl := "declared"
			if !c.Declared {
				decl = "undeclared"
			}
			fmt.Fprintf(&b, "  - %s (%s, recorded=%d/%d, coverage=%d, verified_against=%d)\n",
				c.ID, decl, c.RecordedRuleCount, c.RuleCount, c.CoverageEnabledCount, c.VerifiedAgainstCount)
		}
	}
	if len(contracts) > 0 {
		fmt.Fprintf(&b, "Contracts (%d):\n", len(contracts))
		for _, c := range contracts {
			state := "present"
			if !c.Exists {
				state = "missing"
			}
			fmt.Fprintf(&b, "  - %s (%s)\n", c.ID, state)
		}
	}
	if len(questions) > 0 {
		fmt.Fprintf(&b, "Questions (%d open, %d overdue, %d pending writeback):\n",
			counts["open_questions"], counts["overdue_questions"], counts["pending_writebacks"])
		for _, q := range questions {
			if !q.Exists {
				fmt.Fprintf(&b, "  - %s [missing]\n", q.ID)
				continue
			}
			tags := []string{q.Status}
			if q.SourceKind == "task_worktree" {
				tags = append(tags, "worktree")
			}
			if q.Overdue {
				tags = append(tags, "OVERDUE")
			}
			if q.PendingWriteback {
				tags = append(tags, "pending_writeback")
			}
			fmt.Fprintf(&b, "  - %s [%s]", q.ID, strings.Join(tags, ", "))
			if q.Owner != "" {
				fmt.Fprintf(&b, " owner=%s", q.Owner)
			}
			if q.Due != "" {
				fmt.Fprintf(&b, " due=%s", q.Due)
			}
			if len(q.WrittenBackTo) > 0 {
				fmt.Fprintf(&b, " written_back_to=%s", strings.Join(q.WrittenBackTo, ", "))
			}
			b.WriteByte('\n')
		}
	}
	if rec.Closure != nil {
		fmt.Fprintf(&b, "Closure: %s — %s\n", rec.Closure.Disposition, rec.Closure.Summary)
		if len(rec.Closure.Refs) > 0 {
			paths := make([]string, 0, len(rec.Closure.Refs))
			for _, ref := range rec.Closure.Refs {
				if ref.Revision != "" {
					paths = append(paths, fmt.Sprintf("%s@%s", ref.Path, shortOID(ref.Revision)))
				} else {
					paths = append(paths, ref.Path)
				}
			}
			slices.Sort(paths)
			fmt.Fprintf(&b, "  Refs: %s\n", strings.Join(paths, ", "))
		}
	}
	if len(nextSteps) > 0 {
		b.WriteString("Next steps:\n")
		for _, step := range nextSteps {
			fmt.Fprintf(&b, "  - %s\n", step)
		}
	}
	return b.String()
}
