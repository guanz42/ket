package cli

import (
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"path"
	"slices"
	"strings"

	"ket/internal/snapshot"
)

const (
	contextFiles    = 256
	contextDepth    = 8
	contextFileSize = 256 << 10
	contextReadSize = 2 << 20
	contextBodySize = 256 << 10
)

var errContextLimit = errors.New("context resource limit")

type contextItem struct {
	Category       string   `json:"category"`
	Path           string   `json:"path"`
	SourceKind     string   `json:"source_kind"`
	Repository     string   `json:"repository_id"`
	Revision       *string  `json:"revision"`
	Reason         []string `json:"selection_reason"`
	Scope          []string `json:"scope"`
	Evidence       string   `json:"evidence_status"`
	Verification   string   `json:"verification_scope"`
	Governance     string   `json:"governance_status"`
	Eligibility    string   `json:"public_eligibility"`
	EligibilityWhy string   `json:"eligibility_reason"`
	DecisionStatus string   `json:"decision_status,omitempty"`
	ContentSHA     string   `json:"content_sha256,omitempty"`
	Blob           string   `json:"blob_sha,omitempty"`
	Overrides      *bool    `json:"overrides_snapshot,omitempty"`
	HistoricalTask bool     `json:"historical_task,omitempty"`
	body           []byte
}

type referenceIssue struct {
	Path   string `json:"path"`
	Reason string `json:"reason"`
}

type externalReference struct {
	Path string `json:"path"`
	URL  string `json:"url"`
}

type contextSource struct {
	reader snapshot.SnapshotReader
	cfg    configuration
	task   bool
	closed bool
}

type contextSeed struct {
	path, reason, scope string
	source              *contextSource
	depth               int
	explicit            bool
}

type contextKey struct {
	name   string
	source *contextSource
}

type contextRead struct {
	content snapshot.Content
	err     error
}

type contextSelection struct {
	*invocation
	project                  *project
	fixed                    *contextSource
	draft                    *contextSource
	anchor                   *snapshot.GitTreeReader
	anchorCfg                configuration
	pinned                   string
	anchorID                 string
	anchorSource             string
	anchorWhy                string
	consistent               string
	decisionsByPath          map[string]decision
	anchorDecisions          map[string]decision
	currentDecisionsComplete bool
	items                    []*contextItem
	byKey                    map[contextKey]*contextItem
	considered               map[contextKey]bool
	reads                    map[snapshot.SnapshotReader]map[string]contextRead
	queue                    []contextSeed
	taskDocuments            []contextSeed
	graph                    map[string][]string
	parents                  map[string][]string
	omitted                  []referenceIssue
	unresolved               []referenceIssue
	external                 []externalReference
	skipped                  map[string]bool
	omittedCount             int
	readBytes                int
	documentCount            int
	limited                  bool
}

func newContextSelection(a *invocation, p *project) contextSelection {
	return contextSelection{
		invocation: a, project: p, anchorSource: "none", anchorWhy: "no_public_anchor",
		consistent: "fixed_git_commits", items: []*contextItem{}, byKey: map[contextKey]*contextItem{},
		considered: map[contextKey]bool{},
		reads:      map[snapshot.SnapshotReader]map[string]contextRead{}, queue: []contextSeed{},
		taskDocuments: []contextSeed{},
		graph:         map[string][]string{}, parents: map[string][]string{}, skipped: map[string]bool{},
		omitted: []referenceIssue{}, unresolved: []referenceIssue{}, external: []externalReference{},
	}
}

func (a *invocation) taskContext() {
	p := a.discover()
	if p == nil {
		return
	}
	s := newContextSelection(a, p)
	defer s.emit()
	if !s.openFixed() {
		return
	}
	if a.revision == "" || a.includeWorktree {
		w := a.worktree(p)
		if w != nil {
			defer w.Close()
			s.openDraft(w)
		}
	}
	if s.fixed != nil {
		if !s.openAnchor() {
			return
		}
		for _, name := range s.fixed.cfg.Knowledge.Entrypoints {
			s.queue = append(s.queue, contextSeed{path: name, reason: "knowledge_entrypoint", source: s.fixed})
		}
	}
	records := s.seedTask()
	initial := len(s.queue)
	for i := 0; i < initial; i++ {
		s.selectItem(s.queue[i])
	}
	links := slices.Clone(s.queue[initial:])
	s.queue = s.queue[:0]
	s.seedRelated(records)
	s.queue = append(s.queue, s.taskDocuments...)
	s.queue = append(s.queue, links...)
	for i := 0; i < len(s.queue); i++ {
		s.selectItem(s.queue[i])
	}
	findCycles(s.graph, func(name string) {
		name, _, _ = strings.Cut(name, "\x00")
		s.limited = true
		s.review("KET_LINK_CYCLE", name, "cycle in context links")
	})
	s.classify()
}

func (s *contextSelection) openFixed() bool {
	root, err := snapshot.OpenGitTree(s, s.project.repo, "knowledge", s.revision, ".")
	if err != nil {
		s.problem(2, "KET_GIT_REV_UNAVAILABLE", "", err)
		return s.revision == ""
	}
	s.pinned = root.Identity().Revision
	tree, err := root.Subtree(s, s.project.prefix)
	if err != nil {
		s.problem(2, "KET_CONFIG_INVALID", configFile, err)
		return s.revision == ""
	}
	cfg, err := s.config(tree)
	if err != nil {
		s.schemaError(2, "KET_CONFIG_INVALID", configFile, err)
		return s.revision == ""
	}
	s.fixed = &contextSource{reader: tree, cfg: cfg}
	return true
}

func (s *contextSelection) openDraft(w *snapshot.WorktreeReader) {
	cfg, err := s.config(w)
	if err != nil {
		s.schemaError(2, "KET_CONFIG_INVALID", configFile, err)
		return
	}
	if s.fixed != nil && cfg.Project.ID != s.fixed.cfg.Project.ID {
		s.problem(2, "KET_CONFIG_INVALID", configFile, errors.New("worktree configuration belongs to a different project"))
		return
	}
	s.draft = &contextSource{reader: w, cfg: cfg, task: true}
}

func (s *contextSelection) openAnchor() bool {
	ref := s.fixed.cfg.Policy.PublicRef
	configured := s.revision == "" && ref != nil
	if s.publicRev == "" && !configured {
		s.review("KET_PUBLIC_ANCHOR_UNAVAILABLE", configFile, "select a public commit or configure policy.public_ref")
		return true
	}
	var err error
	if s.publicRev != "" {
		s.anchorSource = "explicit"
		s.anchorID = s.publicRev
	} else {
		s.anchorSource = "configured_ref"
		s.anchorID, err = s.project.repo.ResolveRef(s, *ref)
	}
	if err == nil && s.anchorID == s.pinned {
		s.anchor = s.fixed.reader.(*snapshot.GitTreeReader)
		s.anchorCfg = s.fixed.cfg
		return true
	}
	if err == nil {
		s.anchor, err = s.gitTree(s.project, s.anchorID)
	}
	if err != nil {
		s.anchorID = ""
		s.anchorWhy = "public_anchor_unavailable"
		if s.publicRev != "" {
			s.problem(2, "KET_PUBLIC_ANCHOR_UNAVAILABLE", configFile, err)
			return false
		}
		s.review("KET_PUBLIC_ANCHOR_UNAVAILABLE", configFile, err.Error())
		return true
	}
	s.anchorCfg, err = s.config(s.anchor)
	if err != nil || !matchingLayouts(s.anchorCfg, s.fixed.cfg) ||
		(s.publicRev == "" && (s.anchorCfg.Policy.PublicRef == nil || *s.anchorCfg.Policy.PublicRef != *ref)) {
		s.anchor = nil
		s.anchorWhy = "public_configuration_mismatch"
		s.review("KET_PUBLIC_ANCHOR_UNAVAILABLE", configFile, "public commit does not declare the same project and layout")
	}
	return true
}

func matchingLayouts(a, b configuration) bool {
	return a.Project.ID == b.Project.ID &&
		slices.Equal(a.Knowledge.directories(), b.Knowledge.directories()) &&
		slices.Equal(a.Knowledge.Entrypoints, b.Knowledge.Entrypoints) &&
		slices.Equal(a.Policy.Legacy, b.Policy.Legacy)
}

func (s *contextSelection) config(reader snapshot.SnapshotReader) (configuration, error) {
	content, err := s.read(reader, configFile)
	if err != nil {
		return configuration{}, err
	}
	return s.decodeConfig(content.Bytes)
}

func (s *contextSelection) seedTask() []taskRecord {
	records := []taskRecord{}
	for _, source := range []*contextSource{s.fixed, s.draft} {
		if source == nil {
			continue
		}
		dir := path.Join(source.cfg.Knowledge.Tasks, s.task)
		record, found := s.queueTask(source, dir)
		if found {
			records = append(records, record)
		}
	}
	if len(records) == 0 {
		s.problem(2, "KET_TASK_NOT_FOUND", "", fmt.Errorf("no usable record for task %q in the selected sources", s.task))
		s.limited = true
	}
	return records
}

func (s *contextSelection) seedRelated(records []taskRecord) {
	if len(records) == 0 || s.fixed == nil {
		s.limited = true
		return
	}
	capabilities := map[string]bool{}
	contracts := map[string]bool{}
	refs := map[string]bool{}
	for _, record := range records {
		for _, cap := range record.Capabilities {
			capabilities[cap] = true
		}
		for _, contract := range record.Contracts {
			contracts[contract] = true
		}
		for _, ref := range record.Knowledge {
			refs[ref] = true
		}
	}
	for _, capability := range sortedKeys(capabilities) {
		name := path.Join(s.fixed.cfg.Knowledge.References, capability, "index.md")
		s.queue = append(s.queue, contextSeed{
			path: name, reason: "capability_index", scope: capability, source: s.fixed, explicit: true,
		})
	}
	for _, ref := range sortedKeys(refs) {
		s.queue = append(s.queue, contextSeed{path: ref, reason: "task_knowledge_ref", source: s.fixed, explicit: true})
	}
	association := taskRecord{Capabilities: sortedKeys(capabilities), Contracts: sortedKeys(contracts)}
	// A task without tags may still refer to a decision by path.
	if len(capabilities)+len(contracts)+len(refs) > 0 {
		s.loadDecisions()
	}
	matchedContracts := map[string]bool{}
	for _, name := range sortedKeys(s.decisionsByPath) {
		item := s.decisionsByPath[name]
		if item.Status == "accepted" && decisionMatches(item, association) {
			s.queue = append(s.queue, contextSeed{path: name, reason: "related_decision", source: s.fixed})
			for _, contract := range item.Contracts {
				matchedContracts[contract] = true
			}
		}
	}
	if len(capabilities)+len(refs) == 0 && (len(contracts) == 0 || len(matchedContracts) == 0) {
		s.limited = true
		s.review("KET_EVIDENCE_INCOMPLETE", "", "task has no resolvable knowledge association; add a capability ID or knowledge reference")
	}
}

func (s *contextSelection) queueTask(source *contextSource, dir string) (taskRecord, bool) {
	entry, err := source.reader.Stat(s, dir)
	if errors.Is(err, fs.ErrNotExist) {
		return taskRecord{}, false
	}
	if err != nil {
		s.readProblem(dir, err)
		return taskRecord{}, false
	}
	if entry.Kind != snapshot.Directory {
		s.problem(1, "KET_PATH_UNSAFE", dir, fmt.Errorf("expected task directory, got %s", entry.Kind))
		return taskRecord{}, false
	}
	metadata := path.Join(dir, taskMetadata)
	record, err := s.readTask(source.reader, metadata, s.task, s.read)
	if err != nil {
		if !errors.Is(err, errContextLimit) {
			s.taskRecordError(metadata, err)
		}
		return taskRecord{}, false
	}
	if source.task {
		s.consistent = "best_effort"
	}
	source.closed = record.Status == "closed"
	for _, base := range []string{taskIndex, taskChanges} {
		s.queue = append(s.queue, contextSeed{path: path.Join(dir, base), reason: "task_process", source: source})
	}
	s.queue = append(s.queue, contextSeed{path: metadata, reason: "task_metadata", source: source})
	start := len(s.taskDocuments)
	s.walk(source.reader, dir, func(e snapshot.Entry) error {
		if e.Kind != snapshot.File || !markdownFile(e.Path) || e.Path == path.Join(dir, taskIndex) || e.Path == path.Join(dir, taskChanges) {
			return nil
		}
		if len(s.taskDocuments)-start >= contextFiles {
			s.omit(e.Path, "task_directory_candidate_limit")
			return fs.SkipAll
		}
		s.taskDocuments = append(s.taskDocuments, contextSeed{path: e.Path, reason: "task_process", source: source})
		return nil
	})
	return record, true
}

func (s *contextSelection) loadDecisions() {
	if s.decisionsByPath != nil {
		return
	}
	start, count := len(s.response.Diagnostics), s.omittedCount
	s.decisionsByPath = s.decisions(s.fixed.reader, s.fixed.cfg, s.read)
	s.currentDecisionsComplete = count == s.omittedCount && len(s.response.Diagnostics) == start
	if s.anchor == nil {
		return
	}
	if s.anchor == s.fixed.reader {
		s.anchorDecisions = s.decisionsByPath
	} else {
		probe := &invocation{Context: s.Context, contracts: s.contracts}
		count := s.omittedCount
		s.anchorDecisions = probe.decisions(s.anchor, s.anchorCfg, s.read)
		if probe.code != 0 || s.omittedCount != count {
			s.anchorDecisions = nil
			s.review("KET_PUBLIC_ANCHOR_UNAVAILABLE", "", "could not verify decision lifecycles at the public commit")
		}
	}
}

func (s *contextSelection) scope(seed contextSeed) (category string, historical bool, err error) {
	name, cfg := seed.path, seed.source.cfg
	taskDir := path.Join(cfg.Knowledge.Tasks, s.task)
	isTask := inside(name, taskDir)
	metadata := isTask && name == path.Join(taskDir, taskMetadata)
	if !safeDocument(name) && !metadata {
		return "", false, fmt.Errorf("not an allowed Markdown knowledge path: %q", name)
	}
	if inside(name, cfg.Knowledge.Tasks) {
		if isTask && (seed.reason == "task_process" || seed.reason == "task_metadata" || seed.reason == "task_link") {
			return "task", false, nil
		}
		return "", false, fmt.Errorf("task paths can only be read from their own task source: %q", name)
	}
	category = cfg.knowledgeCategory(name)
	switch {
	case category == "":
		return "", false, fmt.Errorf("reference is outside the managed knowledge scope: %q", name)
	case category == "knowledge_reference" && seed.reason == "capability_index":
		return "capability_index", false, nil
	case category == "decision":
		s.loadDecisions()
		item, ok := s.decisionsByPath[name]
		if ok && item.Status == "accepted" {
			return "decision", false, nil
		}
		return "historical_reference", true, nil
	}
	return category, category == "historical_reference", nil
}

func (s *contextSelection) selectItem(seed contextSeed) {
	key := contextKey{name: seed.path, source: seed.source}
	category, historical, err := s.scope(seed)
	if err != nil {
		s.reject(seed.path, "KET_CONTEXT_SCOPE", err)
		return
	}
	if historical && !seed.explicit {
		s.unresolved = append(s.unresolved, referenceIssue{Path: seed.path, Reason: "historical_scope"})
		s.limited = true
		s.review("KET_CONTEXT_SCOPE", seed.path, "historical material excluded from linked context")
		return
	}
	if item, found := s.byKey[key]; found {
		if !slices.Contains(item.Reason, seed.reason) {
			item.Reason = append(item.Reason, seed.reason)
		}
		if seed.scope != "" && !slices.Contains(item.Scope, seed.scope) {
			item.Scope = append(item.Scope, seed.scope)
		}
		return
	}
	if s.considered[key] {
		return
	}
	if seed.depth > contextDepth || len(s.considered) >= contextFiles {
		s.omit(seed.path, "selection_budget_or_link_depth")
		return
	}
	s.considered[key] = true
	entry, err := seed.source.reader.Stat(s, seed.path)
	if err != nil || entry.Kind != snapshot.File {
		s.missing(seed, err, entry.Kind)
		return
	}
	identity := seed.source.reader.Identity()
	item := &contextItem{
		Category: category, Path: seed.path, SourceKind: identity.Source, Repository: identity.Repository,
		Revision: optional(identity.Revision), Reason: []string{seed.reason}, Scope: []string{},
		Evidence: "VERIFIED", Verification: "local", Governance: "UNVERIFIED",
		Eligibility: "CANDIDATE", EligibilityWhy: s.anchorWhy, Blob: entry.OID,
	}
	if seed.scope != "" {
		item.Scope = append(item.Scope, seed.scope)
	}
	if category == "task" {
		item.Scope = append(item.Scope, s.task)
		item.Eligibility, item.EligibilityWhy = "TASK_ONLY", "selected_task"
		item.HistoricalTask = seed.source.closed
	}
	if category == "decision" {
		item.DecisionStatus = s.decisionsByPath[seed.path].Status
		s.review("KET_GOVERNANCE_UNVERIFIED", seed.path, "decision approval requires verification in the Git hosting platform")
	}
	if historical {
		item.Eligibility, item.EligibilityWhy = "HISTORICAL", "explicit_historical_reference"
		item.Evidence = "UNVERIFIED"
	} else if !s.itemBody(seed, item) {
		return
	}
	s.byKey[key] = item
	s.items = append(s.items, item)
	if markdownFile(item.Path) && !historical {
		s.expand(seed, item)
	}
}

func (s *contextSelection) itemBody(seed contextSeed, item *contextItem) bool {
	content, err := s.read(seed.source.reader, seed.path)
	if errors.Is(err, errContextLimit) {
		return false
	}
	if err != nil {
		s.readProblem(seed.path, err)
		s.limited = true
		return false
	}
	if !validText(content.Bytes) {
		s.reject(seed.path, "KET_PATH_UNSAFE", errors.New("expected a UTF-8 document"))
		return false
	}
	if seed.source.task {
		item.SourceKind, item.Verification, item.Evidence = "task_worktree", "worktree", "UNVERIFIED"
		item.ContentSHA = fmt.Sprintf("%x", content.SHA256)
		overrides := false
		item.Overrides = &overrides
	}
	item.body = content.Bytes
	return true
}

func (s *contextSelection) missing(seed contextSeed, err error, kind snapshot.Kind) {
	switch {
	case errors.Is(err, fs.ErrNotExist) && seed.reason == "capability_index":
		s.unresolved = append(s.unresolved, referenceIssue{Path: seed.path, Reason: "missing_capability_index"})
		s.limited = true
		s.review("KET_EVIDENCE_INCOMPLETE", seed.path, "capability index is missing from the selected commit")
	case errors.Is(err, fs.ErrNotExist):
		s.reject(seed.path, "KET_LINK_BROKEN", err)
	case err != nil:
		s.readProblem(seed.path, err)
		s.limited = true
	default:
		s.reject(seed.path, "KET_PATH_UNSAFE", fmt.Errorf("expected a regular file, found %s", kind))
	}
}

func (s *contextSelection) expand(seed contextSeed, item *contextItem) {
	for _, link := range markdownLinks(seed.path, item.body) {
		if link.Err != nil {
			s.reject(seed.path, "KET_CONTEXT_SCOPE", link.Err)
			continue
		}
		if link.External {
			if len(s.external) < contextFiles {
				u, err := url.Parse(link.Raw)
				if err == nil && u.Host != "" {
					u.User, u.RawQuery, u.Fragment, u.ForceQuery = nil, "", "", false
					s.external = append(s.external, externalReference{Path: seed.path, URL: u.String()})
				}
			}
			continue
		}
		dst := contextSeed{path: link.Path, reason: "linked_document", source: s.fixed, depth: seed.depth + 1}
		taskDir := path.Join(seed.source.cfg.Knowledge.Tasks, s.task)
		if item.Category == "task" && inside(link.Path, taskDir) {
			dst.source, dst.reason = seed.source, "task_link"
		}
		if dst.source == nil {
			s.limited = true
			continue
		}
		if item.Category == "entrypoint" && !slices.Contains(dst.source.cfg.Knowledge.Entrypoints, dst.path) {
			// Navigation is a starting point, not a request to expand all capabilities.
			if inside(dst.path, dst.source.cfg.Knowledge.References) {
				continue
			}
		}
		// Never cross the worktree layout's task boundary even if the fixed layout changed.
		if item.Category == "task" && dst.reason != "task_link" && inside(dst.path, seed.source.cfg.Knowledge.Tasks) {
			s.reject(seed.path, "KET_CONTEXT_SCOPE", fmt.Errorf("cross-task link %q", link.Raw))
			continue
		}
		if len(s.queue) >= 8*contextFiles {
			s.omit(dst.path, "link_expansion_budget")
			continue
		}
		s.queue = append(s.queue, dst)
		from, to := seed.path+"\x00"+item.SourceKind, dst.path+"\x00"+dst.source.reader.Identity().Source
		if dst.source.task {
			to = dst.path + "\x00task_worktree"
		}
		s.graph[from] = append(s.graph[from], to)
		if seed.source == s.fixed && dst.source == s.fixed {
			s.parents[dst.path] = append(s.parents[dst.path], seed.path)
		}
	}
}

func (s *contextSelection) classify() {
	for _, item := range s.items {
		if item.Eligibility != "CANDIDATE" || s.anchor == nil {
			continue
		}
		switch {
		case !s.matchesAnchor(item.Path):
			item.EligibilityWhy = "content_not_matched_in_public_anchor"
		case item.Category == "decision" && !s.matchesDecision(item.Path):
			item.EligibilityWhy = "decision_not_current_in_public_anchor"
		case !s.matchesIndexes(item.Path):
			item.EligibilityWhy = "index_not_matched_in_public_anchor"
		default:
			item.Eligibility, item.EligibilityWhy = "PUBLIC_ELIGIBLE", "same_content_in_public_anchor"
		}
	}
}

func (s *contextSelection) matchesAnchor(name string) bool {
	if s.anchorCfg.historical(name) {
		return false
	}
	entry, err := s.fixed.reader.Stat(s, name)
	if err != nil || entry.Kind != snapshot.File {
		return false
	}
	other, err := s.anchor.Stat(s, name)
	if err != nil && !errors.Is(err, fs.ErrNotExist) && !pathIssue(err) {
		s.review("KET_PUBLIC_ANCHOR_UNAVAILABLE", name, err.Error())
	}
	return err == nil && other.Kind == snapshot.File && entry.OID == other.OID
}

func (s *contextSelection) matchesDecision(name string) bool {
	public, exists := s.anchorDecisions[name]
	item := s.decisionsByPath[name]
	return s.currentDecisionsComplete && exists && public.Status == "accepted" && public.ID == item.ID &&
		public.Metadata == item.Metadata && s.matchesAnchor(item.Metadata)
}

func (s *contextSelection) matchesIndexes(name string) bool {
	dir := s.fixed.cfg.Knowledge.References
	if tail, ok := strings.CutPrefix(name, dir+"/"); ok {
		if cap, _, nested := strings.Cut(tail, "/"); nested {
			index := path.Join(dir, cap, "index.md")
			if name != index && !s.matchesAnchor(index) {
				return false
			}
		}
	}
	seen := map[string]bool{name: true}
	queue := []string{name}
	for i := 0; i < len(queue); i++ {
		for _, parent := range s.parents[queue[i]] {
			if seen[parent] {
				continue
			}
			seen[parent] = true
			if inside(parent, dir) && path.Base(parent) == "index.md" && !s.matchesAnchor(parent) {
				return false
			}
			queue = append(queue, parent)
		}
	}
	return true
}

func (s *contextSelection) read(r snapshot.SnapshotReader, name string) (snapshot.Content, error) {
	cache := s.reads[r]
	if cache == nil {
		cache = map[string]contextRead{}
		s.reads[r] = cache
	}
	if old, ok := cache[name]; ok {
		return old.content, old.err
	}
	limit := min(contextFileSize, contextReadSize-s.readBytes)
	if limit <= 0 || s.documentCount >= contextFiles {
		s.omit(name, "read_budget")
		return snapshot.Content{}, errContextLimit
	}
	content, err := r.ReadFileLimit(s, name, limit)
	if errors.Is(err, snapshot.ErrLimit) {
		s.documentCount++
		s.readBytes += limit
		s.omit(name, "file_size_or_total_read_budget")
		err = errContextLimit
	}
	if err == nil {
		s.documentCount++
		s.readBytes += len(content.Bytes)
	}
	cache[name] = contextRead{content: content, err: err}
	return content, err
}

func (s *contextSelection) omit(name, why string) {
	if s.skipped[why+"\x00"+name] {
		return
	}
	s.skipped[why+"\x00"+name] = true
	s.limited = true
	s.omittedCount++
	if len(s.omitted) < contextFiles {
		s.omitted = append(s.omitted, referenceIssue{Path: name, Reason: why})
	}
}

func (s *contextSelection) reject(name, code string, err error) {
	s.limited = true
	s.unresolved = append(s.unresolved, referenceIssue{Path: name, Reason: err.Error()})
	s.problem(1, code, name, err)
}
