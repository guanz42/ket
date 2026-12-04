package cli

import (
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

type check struct {
	ID     string `json:"id"`
	Status string `json:"status"`
}

type validation struct {
	*invocation
	project   *project
	reader    snapshot.SnapshotReader
	cfg       configuration
	asOf      string
	checks    []check
	present   map[string]bool
	graph     map[string][]string
	evidence  map[string]closureSnapshot
	questions map[string]questionRecord
}

type closureSnapshot struct {
	reader snapshot.SnapshotReader
	cfg    configuration
	err    error
}

func (a *invocation) validate() {
	p := a.discover()
	if p == nil {
		return
	}
	var reader snapshot.SnapshotReader
	if a.scope == "baseline" {
		r, err := a.gitTree(p, a.revision)
		if err != nil {
			a.problem(2, "KET_GIT_REV_UNAVAILABLE", "", err)
			return
		}
		reader = r
	} else {
		r := a.worktree(p)
		if r == nil {
			return
		}
		defer r.Close()
		reader = r
	}
	effectiveAsOf := a.asOf
	asOfSource := ""
	if effectiveAsOf != "" {
		asOfSource = "explicit"
	} else if a.scope == "worktree" {
		effectiveAsOf = time.Now().Format(time.DateOnly)
		asOfSource = "local_today"
	}
	v := validation{
		invocation: a, project: p, reader: reader, asOf: effectiveAsOf, checks: []check{},
		graph: map[string][]string{}, evidence: map[string]closureSnapshot{},
	}
	result := map[string]any{
		"scope":              a.scope,
		"knowledge_revision": optional(reader.Identity().Revision),
		"governance_status":  "UNVERIFIED",
	}
	if effectiveAsOf != "" {
		result["as_of"] = effectiveAsOf
		result["as_of_source"] = asOfSource
	}
	a.response.Result = result
	v.runCheck("config", func() {
		var err error
		v.cfg, err = a.loadConfig(reader)
		if err != nil {
			a.schemaError(2, "KET_CONFIG_INVALID", configFile, err)
		}
	})
	if a.code == 0 {
		v.runCheck("managed_directories", func() {
			v.present = a.checkDirectories(reader, v.cfg.Knowledge)
		})
		v.runCheck("entrypoints", v.entrypoints)
		v.runCheck("references", v.references)
		v.validateQuestions()
		v.validateCapabilityRules()
		v.runCheck("tasks", v.tasks)
		v.runCheck("decisions", v.validateDecisions)
		v.runCheck("contracts", v.validateContracts)
		v.runCheck("legacy", v.legacy)
		v.runCheck("markdown_cycles", func() {
			findCycles(v.graph, func(name string) {
				a.review("KET_LINK_CYCLE", name, "cycle in managed Markdown links")
			})
		})
	}
	v.checks = append(v.checks,
		check{ID: "manifest_immutability", Status: "NOT_RUN"},
		check{ID: "version_manifests", Status: "NOT_RUN"},
	)
	v.validatePR(result)
	result["checks"] = v.checks
	summary := map[string]int{"errors": 0, "warnings": 0, "review_required": 0, "not_run": 0}
	for _, d := range a.response.Diagnostics {
		switch d.Severity {
		case "ERROR":
			summary["errors"]++
		case "WARNING":
			summary["warnings"]++
		case "REVIEW_REQUIRED":
			summary["review_required"]++
		}
	}
	for _, check := range v.checks {
		if check.Status == "NOT_RUN" {
			summary["not_run"]++
		}
	}
	result["summary"] = summary
	a.body = formatValidateText(a.scope, effectiveAsOf, asOfSource, summary, v.checks)
}

func formatValidateText(scope, asOf, asOfSource string, summary map[string]int, checks []check) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Validated %s: %d error(s), %d warning(s), %d for review\n",
		scope, summary["errors"], summary["warnings"], summary["review_required"])
	if asOf != "" {
		fmt.Fprintf(&b, "Due-date check: as_of=%s (%s)\n", asOf, asOfSource)
	}
	failed, review, warned := []string{}, []string{}, []string{}
	dueDatesNotRun := false
	for _, c := range checks {
		switch c.Status {
		case "FAIL":
			failed = append(failed, c.ID)
		case "NEEDS_REVIEW":
			review = append(review, c.ID)
		case "WARN":
			warned = append(warned, c.ID)
		case "NOT_RUN":
			if c.ID == "question_due_dates" {
				dueDatesNotRun = true
			}
		}
	}
	if len(failed) > 0 {
		fmt.Fprintf(&b, "Failed checks: %s\n", strings.Join(failed, ", "))
	}
	if len(review) > 0 {
		fmt.Fprintf(&b, "Review required: %s\n", strings.Join(review, ", "))
	}
	if len(warned) > 0 {
		fmt.Fprintf(&b, "Warnings: %s\n", strings.Join(warned, ", "))
	}
	nextSteps := []string{}
	if len(failed) > 0 {
		nextSteps = append(nextSteps, "Fix ERROR diagnostics above and re-run ket validate")
	}
	if len(review) > 0 {
		nextSteps = append(nextSteps, "Address REVIEW_REQUIRED items (overdue questions, pending writebacks, or rule coverage gaps)")
	}
	if dueDatesNotRun {
		nextSteps = append(nextSteps, "Pass --as-of YYYY-MM-DD to evaluate open question due dates in baseline mode")
	}
	if len(nextSteps) > 0 {
		b.WriteString("Next steps:\n")
		for _, step := range nextSteps {
			fmt.Fprintf(&b, "  - %s\n", step)
		}
	}
	return b.String()
}

func (v *validation) runCheck(id string, run func()) {
	start := len(v.response.Diagnostics)
	run()
	status := "PASS"
	for _, d := range v.response.Diagnostics[start:] {
		switch d.Severity {
		case "ERROR":
			v.checks = append(v.checks, check{ID: id, Status: "FAIL"})
			return
		case "REVIEW_REQUIRED":
			status = "NEEDS_REVIEW"
		case "WARNING":
			if status == "PASS" {
				status = "WARN"
			}
		}
	}
	v.checks = append(v.checks, check{ID: id, Status: status})
}

func (v *validation) entrypoints() {
	for _, name := range v.cfg.Knowledge.Entrypoints {
		if v.checkFile(v.reader, name, "KET_ENTRY_MISSING") {
			v.document(name, "")
		}
	}
}

func (v *validation) references() {
	dir := v.cfg.Knowledge.References
	v.walkManaged(dir, func(entry snapshot.Entry) error {
		if entry.Kind == snapshot.Directory {
			if path.Dir(entry.Path) == dir && idPattern.MatchString(path.Base(entry.Path)) {
				name := path.Join(entry.Path, "index.md")
				if _, err := v.reader.Stat(v, name); errors.Is(err, fs.ErrNotExist) {
					v.review("KET_EVIDENCE_INCOMPLETE", name, "capability directory has no index")
				}
			}
			return nil
		}
		if markdownFile(entry.Path) {
			v.document(entry.Path, "")
		}
		return nil
	})
}

func (v *validation) tasks() {
	k := v.cfg.Knowledge
	targetFound := false
	v.walkManaged(k.Tasks, func(entry snapshot.Entry) error {
		if entry.Path == k.Tasks {
			return nil
		}
		relative := strings.TrimPrefix(entry.Path, k.Tasks+"/")
		slug, tail, _ := strings.Cut(relative, "/")
		if !validTaskSlug(slug) || tail == "" && entry.Kind != snapshot.Directory {
			v.problem(1, "KET_TASK_METADATA_INVALID", entry.Path, errors.New("expected an NNN-name task directory (001-999)"))
			if entry.Kind == snapshot.Directory {
				return fs.SkipDir
			}
			return nil
		}
		dir := path.Join(k.Tasks, slug)
		if tail == "" {
			targetFound = targetFound || slug == v.task
			v.taskRecord(dir, slug)
			return nil
		}
		if entry.Kind == snapshot.File && markdownFile(entry.Path) && (v.task == "" || slug == v.task) {
			v.document(entry.Path, dir)
		}
		return nil
	})
	if v.task != "" && !targetFound {
		v.problem(1, "KET_TASK_METADATA_INVALID", path.Join(k.Tasks, v.task), errors.New("requested task does not exist"))
	}
}

func (v *validation) taskRecord(dir, slug string) {
	name := path.Join(dir, taskMetadata)
	record, err := v.readTask(v.reader, name, slug, v.readFile)
	if err != nil {
		v.taskRecordError(name, err)
		return
	}
	for _, filename := range []string{taskIndex, taskChanges} {
		v.checkFile(v.reader, path.Join(dir, filename), "KET_ENTRY_MISSING")
	}
	for _, stage := range record.Stages {
		file, ok := v.cfg.Stages[stage]
		if !ok {
			v.problem(1, "KET_TASK_METADATA_INVALID", name, fmt.Errorf("unknown stage %q", stage))
			continue
		}
		v.checkFile(v.reader, path.Join(dir, file), "KET_ENTRY_MISSING")
	}
	seen := map[string]bool{}
	for _, repo := range record.Repositories {
		registered := slices.ContainsFunc(v.cfg.Repositories, func(r repository) bool { return r.ID == repo.ID })
		switch {
		case !registered:
			v.problem(1, "KET_REPOSITORY_UNKNOWN", name, fmt.Errorf("unknown repository %q", repo.ID))
		case seen[repo.ID]:
			v.problem(1, "KET_TASK_METADATA_INVALID", name, fmt.Errorf("duplicate repository %q", repo.ID))
		}
		seen[repo.ID] = true
	}
	for _, cap := range record.Capabilities {
		if !ruleHasCapability(v.cfg, cap) {
			v.review("KET_CAPABILITY_UNDECLARED", name, fmt.Sprintf("capability %q is not declared in ket.json capabilities", cap))
		}
		index := path.Join(v.cfg.Knowledge.References, cap, "index.md")
		_, err := v.reader.Stat(v, index)
		if errors.Is(err, fs.ErrNotExist) {
			v.review("KET_EVIDENCE_INCOMPLETE", name, fmt.Sprintf("capability %q has no index at %s", cap, index))
		} else {
			v.checkFile(v.reader, index, "KET_LINK_BROKEN")
		}
	}
	for _, qid := range record.Questions {
		if _, ok := v.questions[qid]; !ok {
			v.problem(1, "KET_QUESTION_NOT_FOUND", name, fmt.Errorf("related question %q does not exist", qid))
		}
	}
	for _, ref := range record.Knowledge {
		if !safeDocument(ref) || v.cfg.knowledgeCategory(ref) == "" {
			v.problem(1, "KET_CONTEXT_SCOPE", name, fmt.Errorf("knowledge reference is outside the managed scope: %q", ref))
			continue
		}
		v.checkFile(v.reader, ref, "KET_LINK_BROKEN")
	}
	if base := record.KnowledgeBaseSHA; base != nil && !v.project.repo.ValidOID(*base) {
		v.problem(1, "KET_TASK_METADATA_INVALID", name, errors.New("knowledge_base_sha does not match the repository object format"))
	}
	v.closure(name, record)
}

func (v *validation) closure(name string, record taskRecord) {
	closure := record.Closure
	if closure == nil {
		return
	}
	if strings.TrimSpace(closure.Summary) == "" {
		v.problem(1, "KET_TASK_CLOSURE_INVALID", name, errors.New("closure summary requires an explanation"))
	}
	if d := closure.Deferred; d != nil {
		if strings.TrimSpace(d.Issue) == "" || strings.TrimSpace(d.Owner) == "" || strings.TrimSpace(d.Target.Value) == "" {
			v.problem(1, "KET_TASK_CLOSURE_INVALID", name, errors.New("deferred closure requires an issue, owner and target value"))
		}
		switch d.Target.Type {
		case "date":
			if _, err := time.Parse(time.DateOnly, d.Target.Value); err != nil {
				v.problem(1, "KET_TASK_CLOSURE_INVALID", name, errors.New("deferred target date must use YYYY-MM-DD"))
			}
		case "iteration", "milestone":
		default:
			v.problem(1, "KET_TASK_CLOSURE_INVALID", name, errors.New("deferred target type must be date, iteration or milestone"))
		}
		for _, qid := range d.QuestionIDs {
			if _, ok := v.questions[qid]; !ok {
				v.problem(1, "KET_QUESTION_NOT_FOUND", name, fmt.Errorf("deferred closure references missing question %q", qid))
			}
		}
	}
	validWritebackRefs := map[string]bool{}
	unreachableRefs := map[string]bool{}
	for _, ref := range closure.Refs {
		var snap closureSnapshot
		if ref.Revision == "" {
			// Same-commit / current-snapshot reference: verify target directly in the active validated snapshot.
			snap = closureSnapshot{reader: v.reader, cfg: v.cfg}
		} else {
			var exists bool
			snap, exists = v.evidence[ref.Revision]
			if !exists {
				snap.reader, snap.err = v.gitTree(v.project, ref.Revision)
				if snap.err == nil {
					snap.cfg, snap.err = v.loadConfig(snap.reader)
				}
				v.evidence[ref.Revision] = snap
			}
		}
		if snap.err != nil {
			unreachableRefs[ref.Path] = true
			v.problem(2, "KET_GIT_REV_UNAVAILABLE", name, fmt.Errorf("closure reference at %s: %w", ref.Revision, snap.err))
			continue
		}
		k := snap.cfg.Knowledge
		inScope := inside(ref.Path, k.References) || inside(ref.Path, k.Decisions) || inside(ref.Path, k.Contracts) || slices.Contains(k.Entrypoints, ref.Path)
		if !inScope || !safeDocument(ref.Path) || snap.cfg.Project.ID != v.cfg.Project.ID || snap.cfg.historical(ref.Path) {
			v.problem(1, "KET_TASK_CLOSURE_INVALID", name, fmt.Errorf("closure reference outside this project's long-term knowledge: %q", ref.Path))
			continue
		}
		data, err := snap.reader.ReadFile(v, ref.Path)
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) || pathIssue(err) {
				v.problem(1, "KET_TASK_CLOSURE_INVALID", name, err)
			} else {
				v.readProblem(ref.Path, err)
			}
			continue
		}
		if !validText(data.Bytes) {
			v.problem(1, "KET_PATH_UNSAFE", ref.Path, errors.New("expected a UTF-8 Markdown document"))
			continue
		}
		if isManagedRuleOrADRPath(snap.cfg, ref.Path) {
			validWritebackRefs[ref.Path] = true
		}
	}
	switch closure.Disposition {
	case "updated":
		for _, qid := range record.Questions {
			q, ok := v.questions[qid]
			if !ok {
				continue
			}
			switch q.Status {
			case "open":
				v.problem(1, "KET_TASK_CLOSURE_INVALID", name,
					fmt.Errorf("updated closure requires related question %q to be answered or dropped", qid))
			case "answered":
				if len(q.WrittenBackTo) == 0 {
					v.problem(1, "KET_TASK_CLOSURE_INVALID", name,
						fmt.Errorf("updated closure requires answered related question %q to record written_back_to targets", qid))
					continue
				}
				for _, wb := range q.WrittenBackTo {
					if !validWritebackRefs[wb.Path] && !unreachableRefs[wb.Path] {
						v.problem(1, "KET_TASK_CLOSURE_INVALID", name,
							fmt.Errorf("updated closure knowledge_refs must cover readable writeback target %q for question %q", wb.Path, qid))
					}
				}
			}
		}
	case "no_update_needed":
		for _, qid := range record.Questions {
			q, ok := v.questions[qid]
			if !ok {
				continue
			}
			if q.Status == "answered" && (len(q.WrittenBackTo) == 0 || !q.WritebackValid) {
				v.problem(1, "KET_TASK_CLOSURE_INVALID", name,
					fmt.Errorf("no_update_needed closure requires answered related question %q to be written back to a valid target", qid))
			}
		}
	}
}

func (v *validation) validateDecisions() {
	if !v.present[v.cfg.Knowledge.Decisions] {
		return
	}
	decisions := v.decisions(v.reader, v.cfg, v.readFile)
	v.walkManaged(v.cfg.Knowledge.Decisions, func(e snapshot.Entry) error {
		if e.Kind != snapshot.File || !markdownFile(e.Path) {
			return nil
		}
		item, found := decisions[e.Path]
		if !found && !v.cfg.historical(e.Path) {
			v.review("KET_EVIDENCE_INCOMPLETE", e.Path, "Markdown decision has no valid machine metadata")
		}
		if found {
			for _, qid := range item.SourceQuestions {
				if _, ok := v.questions[qid]; !ok {
					v.problem(1, "KET_QUESTION_NOT_FOUND", item.Metadata,
						fmt.Errorf("decision %q references missing source question %q", item.ID, qid))
				}
			}
			if item.lacksOralEvidence(v.questions) {
				v.problem(1, "KET_DECISION_EVIDENCE_MISSING", item.Metadata,
					fmt.Errorf("oral product decision %q with empty review_evidence must link at least one answered question in source_questions", item.ID))
			}
			if item.DecisionKind == "product" && item.Status == "accepted" && item.Provenance != "written" && item.Provenance != "oral_recorded" {
				v.problem(1, "KET_DECISION_EVIDENCE_MISSING", item.Metadata,
					fmt.Errorf("accepted product decision %q must have written or oral_recorded provenance, got %q", item.ID, item.Provenance))
			}
		}
		v.document(e.Path, "")
		return nil
	})
}

func (v *validation) legacy() {
	v.walkManaged(v.cfg.Knowledge.Archive, func(e snapshot.Entry) error {
		if e.Kind == snapshot.File && markdownFile(e.Path) {
			v.diagnose("KET_LEGACY_UNVERIFIED", "WARNING", e.Path, "historical Markdown requires source review")
		}
		return nil
	})
}

func (v *validation) walkManaged(name string, visit func(snapshot.Entry) error) {
	if v.present[name] {
		v.walk(v.reader, name, visit)
	}
}

func (v *validation) document(name, taskDir string) {
	if v.cfg.historical(name) {
		v.diagnose("KET_LEGACY_UNVERIFIED", "WARNING", name, "historical Markdown requires source review")
		return
	}
	data, err := v.reader.ReadFile(v, name)
	if err != nil {
		v.readProblem(name, err)
		return
	}
	if !validText(data.Bytes) {
		v.problem(1, "KET_PATH_UNSAFE", name, errors.New("expected a UTF-8 Markdown document"))
		return
	}
	for _, link := range markdownLinks(name, data.Bytes) {
		if link.Err != nil {
			v.problem(1, "KET_PATH_UNSAFE", name, link.Err)
			continue
		}
		if link.External {
			continue
		}
		if inside(link.Path, v.cfg.Knowledge.Tasks) && (taskDir == "" || !inside(link.Path, taskDir)) {
			v.problem(1, "KET_CONTEXT_SCOPE", name, fmt.Errorf("cross-task link %q", link.Raw))
			continue
		}
		target, err := v.reader.Stat(v, link.Path)
		switch {
		case errors.Is(err, fs.ErrNotExist):
			v.problem(1, "KET_LINK_BROKEN", name, fmt.Errorf("link %q is missing", link.Raw))
		case err != nil:
			v.readProblem(link.Path, err)
		case target.Kind != snapshot.File && target.Kind != snapshot.Directory:
			v.problem(1, "KET_PATH_UNSAFE", name, fmt.Errorf("link %q points to %s", link.Raw, target.Kind))
		case target.Kind == snapshot.File && markdownFile(link.Path) && !v.cfg.historical(link.Path):
			v.graph[name] = append(v.graph[name], link.Path)
		}
	}
}

func (a *invocation) checkFile(r snapshot.SnapshotReader, name, missingCode string) bool {
	entry, err := r.Stat(a, name)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		a.problem(1, missingCode, name, err)
	case err != nil:
		a.readProblem(name, err)
	case entry.Kind != snapshot.File:
		a.problem(1, "KET_PATH_UNSAFE", name, fmt.Errorf("expected regular file, found %s", entry.Kind))
	default:
		return true
	}
	return false
}

func (a *invocation) readFile(r snapshot.SnapshotReader, name string) (snapshot.Content, error) {
	return r.ReadFile(a, name)
}

func (a *invocation) readProblem(name string, err error) {
	if pathIssue(err) {
		a.problem(1, "KET_PATH_UNSAFE", name, err)
		return
	}
	a.problem(2, "KET_ROOT_UNAVAILABLE", name, err)
}

func (a *invocation) readTask(
	r snapshot.SnapshotReader,
	name, slug string,
	read func(snapshot.SnapshotReader, string) (snapshot.Content, error),
) (taskRecord, error) {
	var record taskRecord
	data, err := read(r, name)
	if err != nil {
		return record, err
	}
	if err := a.decode(v2.Iteration, data.Bytes, &record); err != nil {
		return record, err
	}
	if record.TaskSlug != slug {
		return record, fmt.Errorf("task_slug %q does not match directory %q", record.TaskSlug, slug)
	}
	return record, nil
}

func (a *invocation) taskRecordError(name string, err error) {
	if pathIssue(err) {
		a.readProblem(name, err)
		return
	}
	var ioErr *fs.PathError
	if errors.As(err, &ioErr) && !errors.Is(err, fs.ErrNotExist) {
		a.readProblem(name, err)
		return
	}
	if errors.Is(err, snapshot.ErrLimit) {
		a.readProblem(name, err)
		return
	}
	code := "KET_TASK_METADATA_INVALID"
	if strings.Contains(err.Error(), "/closure") || strings.Contains(err.Error(), "'closure'") {
		code = "KET_TASK_CLOSURE_INVALID"
	}
	a.schemaError(1, code, name, err)
}
