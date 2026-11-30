package cli

import (
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"path"
	"slices"
	"strings"

	"ket/internal/snapshot"
	"ket/schemas/v1"
)

const (
	contextFiles        = 256
	contextDepth        = 8
	contextFileSize     = 256 << 10
	contextReadSize     = 2 << 20
	contextBodySize     = 256 << 10
	contextMetaFiles    = 4096
	contextMetaReadSize = 16 << 20
)

var errContextLimit = errors.New("context resource limit")

type contextItem struct {
	Category        string          `json:"category"`
	Path            string          `json:"path"`
	SourceKind      string          `json:"source_kind"`
	Repository      string          `json:"repository_id"`
	Revision        *string         `json:"revision"`
	Reason          []string        `json:"selection_reason"`
	Scope           []string        `json:"scope"`
	Evidence        string          `json:"evidence_status"`
	Verification    string          `json:"verification_scope"`
	Governance      string          `json:"governance_status"`
	Eligibility     string          `json:"public_eligibility"`
	EligibilityWhy  string          `json:"eligibility_reason"`
	DecisionStatus  string          `json:"decision_status,omitempty"`
	ObjectID        string          `json:"object_id,omitempty"`
	ObjectStatus    string          `json:"object_status,omitempty"`
	Provenance      string          `json:"provenance,omitempty"`
	Owners          []string        `json:"owners,omitempty"`
	Sources         []ruleSourceRef `json:"sources,omitempty"`
	RecordingSource string          `json:"recording_source,omitempty"`
	ContentSHA      string          `json:"content_sha256,omitempty"`
	Blob            string          `json:"blob_sha,omitempty"`
	Overrides       *bool           `json:"overrides_snapshot,omitempty"`
	HistoricalTask  bool            `json:"historical_task,omitempty"`
	body            []byte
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
	usePublicAnchor          bool
	pinned                   string
	anchorID                 string
	anchorSource             string
	anchorWhy                string
	consistent               string
	taskRecords              []taskRecord
	taskCapabilities         map[string]bool
	taskContracts            map[string]bool
	directQuestions          map[string]bool
	decisionsByPath          map[string]decision
	anchorDecisions          map[string]decision
	currentDecisionsComplete bool
	rulesByPath              map[string]capabilityRule
	rulesByCap               map[string][]capabilityRule
	contractsByID            map[string]dataContract
	contractsByPath          map[string]dataContract
	questionsByID            map[string]questionRecord
	questionsByPath          map[string]questionRecord
	loadedRules              bool
	loadedContracts          bool
	loadedQuestions          bool
	selectedRules            map[string]capabilityRule
	selectedContracts        map[string]dataContract
	selectedQuestions        map[string]questionRecord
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
	metaReadBytes            int
	metaFileCount            int
	limited                  bool
}

func newContextSelection(a *invocation, p *project) contextSelection {
	return contextSelection{
		invocation: a, project: p, anchorSource: "none", anchorWhy: "no_public_anchor",
		consistent:        "fixed_git_commits",
		taskCapabilities:  map[string]bool{},
		taskContracts:     map[string]bool{},
		directQuestions:   map[string]bool{},
		rulesByPath:       map[string]capabilityRule{},
		rulesByCap:        map[string][]capabilityRule{},
		contractsByID:     map[string]dataContract{},
		contractsByPath:   map[string]dataContract{},
		questionsByID:     map[string]questionRecord{},
		questionsByPath:   map[string]questionRecord{},
		selectedRules:     map[string]capabilityRule{},
		selectedContracts: map[string]dataContract{},
		selectedQuestions: map[string]questionRecord{},
		items:             []*contextItem{}, byKey: map[contextKey]*contextItem{},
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
	if s.publicRev == "" && ref == nil {
		// V2 direct eligibility mode: fixed knowledge commit + managed long-term directories +
		// recorded status & written/oral_recorded provenance (no missing-public-anchor review).
		s.usePublicAnchor = false
		return true
	}
	s.usePublicAnchor = true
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
	s.taskRecords = records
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
	questions := map[string]bool{}
	refs := map[string]bool{}
	for _, record := range records {
		for _, cap := range record.Capabilities {
			capabilities[cap] = true
		}
		for _, contract := range record.Contracts {
			contracts[contract] = true
		}
		for _, qid := range record.Questions {
			questions[qid] = true
		}
		for _, ref := range record.Knowledge {
			refs[ref] = true
		}
	}
	s.taskCapabilities = capabilities
	s.taskContracts = contracts
	s.directQuestions = questions

	hasAnyInput := len(capabilities)+len(contracts)+len(questions)+len(refs) > 0
	if hasAnyInput {
		s.loadContextRules()
		s.loadContextContracts()
		s.loadContextQuestions()
		s.loadDecisions()
	}

	resolvedAny := len(refs) > 0
	scenarioQuestions := map[string]string{}

	for _, capability := range sortedKeys(capabilities) {
		capRules := s.rulesByCap[capability]
		for _, rule := range capRules {
			s.queue = append(s.queue, contextSeed{
				path: rule.Path, reason: "capability_rule", scope: capability, source: s.fixed, explicit: true,
			})
			resolvedAny = true
			for _, sc := range rule.Scenarios {
				if sc.Status == "open" && sc.QuestionID != "" {
					if _, exists := scenarioQuestions[sc.QuestionID]; !exists {
						scenarioQuestions[sc.QuestionID] = capability
					}
				}
			}
		}
		indexName := path.Join(s.fixed.cfg.Knowledge.References, capability, "index.md")
		_, indexErr := s.fixed.reader.Stat(s, indexName)
		if indexErr == nil || len(capRules) == 0 {
			s.queue = append(s.queue, contextSeed{
				path: indexName, reason: "capability_index", scope: capability, source: s.fixed, explicit: true,
			})
			if indexErr == nil {
				resolvedAny = true
			}
		}
	}

	// Related data contracts: explicit task related_contracts + contracts matching task capabilities.
	matchedDataContracts := map[string]bool{}
	for _, cid := range sortedKeys(contracts) {
		if c, ok := s.contractsByID[cid]; ok {
			s.queue = append(s.queue, contextSeed{
				path: c.Path, reason: "task_contract", scope: cid, source: s.fixed, explicit: true,
			})
			matchedDataContracts[cid] = true
			resolvedAny = true
		}
	}
	for _, cid := range sortedKeys(s.contractsByID) {
		c := s.contractsByID[cid]
		for _, cap := range c.Capabilities {
			if capabilities[cap] {
				s.queue = append(s.queue, contextSeed{
					path: c.Path, reason: "capability_contract", scope: cap, source: s.fixed, explicit: true,
				})
				matchedDataContracts[cid] = true
				resolvedAny = true
				break
			}
		}
	}

	// Related questions: explicit related_questions, rule scenario questions, and capability questions.
	for _, qid := range sortedKeys(questions) {
		if q, ok := s.questionsByID[qid]; ok {
			s.queue = append(s.queue, contextSeed{
				path: q.Path, reason: "task_question", scope: q.Capability, source: s.fixed, explicit: true,
			})
			resolvedAny = true
		} else {
			s.unresolved = append(s.unresolved, referenceIssue{
				Path:   path.Join(s.fixed.cfg.Knowledge.Questions, qid+".md"),
				Reason: "missing_question",
			})
			s.limited = true
			s.review("KET_EVIDENCE_INCOMPLETE", "", fmt.Sprintf("related question %q is missing from the selected commit", qid))
		}
	}
	for _, qid := range sortedKeys(scenarioQuestions) {
		if q, ok := s.questionsByID[qid]; ok {
			s.queue = append(s.queue, contextSeed{
				path: q.Path, reason: "rule_scenario_question", scope: scenarioQuestions[qid], source: s.fixed, explicit: true,
			})
		}
	}
	for _, qid := range sortedKeys(s.questionsByID) {
		q := s.questionsByID[qid]
		if capabilities[q.Capability] && q.Status != "dropped" {
			s.queue = append(s.queue, contextSeed{
				path: q.Path, reason: "capability_question", scope: q.Capability, source: s.fixed, explicit: true,
			})
		}
	}

	for _, ref := range sortedKeys(refs) {
		s.queue = append(s.queue, contextSeed{path: ref, reason: "task_knowledge_ref", source: s.fixed, explicit: true})
	}

	association := taskRecord{
		Capabilities: sortedKeys(capabilities),
		Contracts:    sortedKeys(contracts),
		Questions:    sortedKeys(questions),
	}
	matchedADRContracts := map[string]bool{}
	for _, name := range sortedKeys(s.decisionsByPath) {
		item := s.decisionsByPath[name]
		if item.Status == "accepted" && decisionMatchesContext(item, association) {
			s.queue = append(s.queue, contextSeed{path: name, reason: "related_decision", source: s.fixed})
			resolvedAny = true
			for _, contract := range item.Contracts {
				matchedADRContracts[contract] = true
			}
		}
	}

	for _, cid := range sortedKeys(contracts) {
		if !matchedDataContracts[cid] && !matchedADRContracts[cid] {
			s.unresolved = append(s.unresolved, referenceIssue{
				Path:   path.Join(s.fixed.cfg.Knowledge.Contracts, cid+".md"),
				Reason: "missing_contract",
			})
			s.limited = true
			s.review("KET_EVIDENCE_INCOMPLETE", "", fmt.Sprintf("related contract %q is missing from the selected commit", cid))
		}
	}

	if !hasAnyInput || (!resolvedAny && len(capabilities) == 0) {
		s.limited = true
		s.review("KET_EVIDENCE_INCOMPLETE", "", "task has no resolvable knowledge association; add a capability ID, contract ID, question ID, or knowledge reference")
	}
}

func decisionMatchesContext(item decision, record taskRecord) bool {
	if decisionMatches(item, record) {
		return true
	}
	for _, qid := range item.SourceQuestions {
		if slices.Contains(record.Questions, qid) {
			return true
		}
	}
	return false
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
	s.decisionsByPath = s.decisions(s.fixed.reader, s.fixed.cfg, s.readMeta)
	s.currentDecisionsComplete = count == s.omittedCount && len(s.response.Diagnostics) == start
	if s.anchor == nil {
		return
	}
	if s.anchor == s.fixed.reader {
		s.anchorDecisions = s.decisionsByPath
	} else {
		probe := &invocation{Context: s.Context, contracts: s.contracts}
		count := s.omittedCount
		s.anchorDecisions = probe.decisions(s.anchor, s.anchorCfg, s.readMeta)
		if probe.code != 0 || s.omittedCount != count {
			s.anchorDecisions = nil
			s.review("KET_PUBLIC_ANCHOR_UNAVAILABLE", "", "could not verify decision lifecycles at the public commit")
		}
	}
}

func (s *contextSelection) loadContextRules() {
	if s.loadedRules || s.fixed == nil {
		return
	}
	s.loadedRules = true
	dir := s.fixed.cfg.Knowledge.References
	root, err := s.fixed.reader.Stat(s, dir)
	if errors.Is(err, fs.ErrNotExist) || err != nil || root.Kind != snapshot.Directory {
		return
	}
	s.walk(s.fixed.reader, dir, func(entry snapshot.Entry) error {
		if entry.Kind != snapshot.File || s.fixed.cfg.historical(entry.Path) || !strings.HasSuffix(entry.Path, ".meta.json") {
			return nil
		}
		rel := strings.TrimPrefix(entry.Path, dir+"/")
		parts := strings.Split(rel, "/")
		if len(parts) != 2 || !idPattern.MatchString(parts[0]) || !ruleMetaPattern.MatchString(parts[1]) {
			return nil
		}
		data, err := s.readMeta(s.fixed.reader, entry.Path)
		if err != nil {
			if !errors.Is(err, errContextLimit) {
				s.readProblem(entry.Path, err)
			}
			return nil
		}
		var item capabilityRule
		if err := s.decode(v1.Rules, data.Bytes, &item); err != nil {
			s.schemaError(1, "KET_SCHEMA_INVALID", entry.Path, err)
			return nil
		}
		expectedDoc := strings.TrimSuffix(parts[1], ".meta.json") + ".md"
		docPath := path.Join(path.Dir(entry.Path), expectedDoc)
		if item.Document != expectedDoc || item.Capability != parts[0] || !safeDocument(docPath) {
			return nil
		}
		item.Path = docPath
		item.Metadata = entry.Path
		s.rulesByPath[docPath] = item
		s.rulesByCap[item.Capability] = append(s.rulesByCap[item.Capability], item)
		return nil
	})
	for capID, list := range s.rulesByCap {
		slices.SortFunc(list, func(x, y capabilityRule) int {
			return strings.Compare(x.Path, y.Path)
		})
		s.rulesByCap[capID] = list
	}
}

func (s *contextSelection) loadContextContracts() {
	if s.loadedContracts || s.fixed == nil {
		return
	}
	s.loadedContracts = true
	dir := s.fixed.cfg.Knowledge.Contracts
	root, err := s.fixed.reader.Stat(s, dir)
	if errors.Is(err, fs.ErrNotExist) || err != nil || root.Kind != snapshot.Directory {
		return
	}
	s.walk(s.fixed.reader, dir, func(entry snapshot.Entry) error {
		if entry.Kind != snapshot.File || s.fixed.cfg.historical(entry.Path) || !strings.HasSuffix(entry.Path, ".meta.json") {
			return nil
		}
		data, err := s.readMeta(s.fixed.reader, entry.Path)
		if err != nil {
			if !errors.Is(err, errContextLimit) {
				s.readProblem(entry.Path, err)
			}
			return nil
		}
		var item dataContract
		if err := s.decode(v1.Contract, data.Bytes, &item); err != nil {
			s.schemaError(1, "KET_SCHEMA_INVALID", entry.Path, err)
			return nil
		}
		base := strings.TrimSuffix(path.Base(entry.Path), ".meta.json")
		expectedDoc := base + ".md"
		docPath := path.Join(path.Dir(entry.Path), item.Document)
		if item.ID != base || item.Document != expectedDoc || !safeDocument(docPath) {
			return nil
		}
		item.Metadata = entry.Path
		item.Path = docPath
		s.contractsByID[item.ID] = item
		s.contractsByPath[docPath] = item
		return nil
	})
}

func (s *contextSelection) loadContextQuestions() {
	if s.loadedQuestions || s.fixed == nil {
		return
	}
	s.loadedQuestions = true
	dir := s.fixed.cfg.Knowledge.Questions
	root, err := s.fixed.reader.Stat(s, dir)
	if errors.Is(err, fs.ErrNotExist) || err != nil || root.Kind != snapshot.Directory {
		return
	}
	s.walk(s.fixed.reader, dir, func(entry snapshot.Entry) error {
		if entry.Kind != snapshot.File || s.fixed.cfg.historical(entry.Path) || !strings.HasSuffix(entry.Path, ".meta.json") {
			return nil
		}
		data, err := s.readMeta(s.fixed.reader, entry.Path)
		if err != nil {
			if !errors.Is(err, errContextLimit) {
				s.readProblem(entry.Path, err)
			}
			return nil
		}
		var item questionRecord
		if err := s.decode(v1.Question, data.Bytes, &item); err != nil {
			s.schemaError(1, "KET_SCHEMA_INVALID", entry.Path, err)
			return nil
		}
		base := strings.TrimSuffix(path.Base(entry.Path), ".meta.json")
		expectedDoc := base + ".md"
		docPath := path.Join(path.Dir(entry.Path), item.Document)
		if item.ID != base || item.Document != expectedDoc || !safeDocument(docPath) {
			return nil
		}
		item.Metadata = entry.Path
		item.Path = docPath
		s.questionsByID[item.ID] = item
		s.questionsByPath[docPath] = item
		return nil
	})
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
	case category == "knowledge_reference":
		s.loadContextRules()
		if _, ok := s.rulesByPath[name]; ok {
			return "capability_rule", false, nil
		}
		return "knowledge_reference", false, nil
	case category == "decision":
		s.loadDecisions()
		item, ok := s.decisionsByPath[name]
		if ok && item.Status == "accepted" {
			return "decision", false, nil
		}
		return "historical_reference", true, nil
	case category == "contract":
		s.loadContextContracts()
		return "contract", false, nil
	case category == "question":
		s.loadContextQuestions()
		return "question", false, nil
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
	switch category {
	case "capability_rule":
		if rule, ok := s.rulesByPath[seed.path]; ok {
			s.selectedRules[seed.path] = rule
			item.ObjectStatus = rule.Status
			item.Provenance = rule.Provenance
			item.Owners = slices.Clone(rule.Owners)
			item.Sources = slices.Clone(rule.Sources)
			if rule.Provenance == "oral_recorded" {
				item.RecordingSource = s.formatRuleRecordingSource(rule)
			}
		}
	case "contract":
		if c, ok := s.contractsByPath[seed.path]; ok {
			s.selectedContracts[c.ID] = c
			item.ObjectID = c.ID
			item.ObjectStatus = c.Status
			item.Provenance = c.Provenance
			item.Owners = slices.Clone(c.Owners)
			if c.Provenance == "oral_recorded" {
				item.RecordingSource = formatContractRecordingSource(c)
			}
		}
	case "question":
		if q, ok := s.questionsByPath[seed.path]; ok {
			s.selectedQuestions[q.ID] = q
			item.ObjectID = q.ID
			item.ObjectStatus = q.Status
			item.Owners = []string{q.Owner}
			if q.Status == "answered" && q.Answer != nil {
				item.RecordingSource = formatQuestionAnswerSource(q)
			}
		}
	case "decision":
		dec := s.decisionsByPath[seed.path]
		item.DecisionStatus = dec.Status
		item.ObjectID = dec.ID
		item.ObjectStatus = dec.Status
		item.Provenance = dec.Provenance
		if dec.Provenance == "oral_recorded" {
			item.RecordingSource = s.formatDecisionRecordingSource(dec)
		}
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
		if s.fixed != nil {
			if _, statErr := s.fixed.reader.Stat(s, seed.path); statErr == nil {
				overrides = true
			}
		}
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
		if item.Eligibility != "CANDIDATE" {
			continue
		}
		if !s.usePublicAnchor {
			s.classifyDirect(item)
			continue
		}
		if s.anchor == nil {
			continue
		}
		s.classifyWithAnchor(item)
	}
}

func isAuthoritativeRule(rule capabilityRule) bool {
	return rule.Status == "recorded" &&
		(rule.Provenance == "written" || rule.Provenance == "oral_recorded") &&
		len(rule.Owners) > 0 &&
		len(rule.Sources) > 0
}

func isAuthoritativeContract(c dataContract) bool {
	return c.Status == "recorded" &&
		(c.Provenance == "written" || c.Provenance == "oral_recorded") &&
		len(c.Owners) > 0
}

func isAuthoritativeDecision(dec decision) bool {
	if dec.Status != "accepted" {
		return false
	}
	if dec.Provenance == "code_derived" || dec.Provenance == "ai_draft" {
		return false
	}
	if dec.kind() == "product" && dec.Provenance != "written" && dec.Provenance != "oral_recorded" {
		return false
	}
	return true
}

func (s *contextSelection) classifyDirect(item *contextItem) {
	switch item.Category {
	case "capability_rule":
		rule, ok := s.rulesByPath[item.Path]
		if ok && isAuthoritativeRule(rule) {
			item.Eligibility = "PUBLIC_ELIGIBLE"
			item.EligibilityWhy = "recorded_" + rule.Provenance + "_rule"
		} else if ok {
			item.EligibilityWhy = candidateReason(rule.Status, rule.Provenance, "rule")
		} else {
			item.EligibilityWhy = "unstructured_reference"
		}
	case "contract":
		c, ok := s.contractsByPath[item.Path]
		if ok && isAuthoritativeContract(c) {
			item.Eligibility = "PUBLIC_ELIGIBLE"
			item.EligibilityWhy = "recorded_" + c.Provenance + "_contract"
		} else if ok {
			item.EligibilityWhy = candidateReason(c.Status, c.Provenance, "contract")
		} else {
			item.EligibilityWhy = "unstructured_contract"
		}
	case "decision":
		dec, ok := s.decisionsByPath[item.Path]
		if ok && dec.Status == "accepted" {
			if !isAuthoritativeDecision(dec) {
				item.EligibilityWhy = candidateReason(dec.Status, dec.Provenance, "decision")
			} else {
				item.Eligibility = "PUBLIC_ELIGIBLE"
				if dec.Provenance == "oral_recorded" {
					item.EligibilityWhy = "accepted_oral_recorded_decision"
				} else {
					item.EligibilityWhy = "accepted_decision"
				}
			}
		} else {
			item.EligibilityWhy = "unaccepted_decision"
		}
	case "question":
		item.EligibilityWhy = questionEligibilityReason(s.questionsByPath, item.Path)
	case "entrypoint", "capability_index":
		item.EligibilityWhy = "navigation_document"
	default:
		item.EligibilityWhy = "unstructured_reference"
	}
}

func (s *contextSelection) classifyWithAnchor(item *contextItem) {
	// Structured v2 drafts/candidates and questions never graduate to authoritative even when matched in an anchor.
	switch item.Category {
	case "capability_rule":
		if rule, ok := s.rulesByPath[item.Path]; ok {
			if !isAuthoritativeRule(rule) {
				item.EligibilityWhy = candidateReason(rule.Status, rule.Provenance, "rule")
				return
			}
			if !s.matchesAnchor(item.Path) || !s.matchesAnchor(rule.Metadata) {
				item.EligibilityWhy = "content_not_matched_in_public_anchor"
				return
			}
			if s.hasCapabilityIndex(item.Path) && !s.matchesIndexes(item.Path) {
				item.EligibilityWhy = "index_not_matched_in_public_anchor"
				return
			}
			item.Eligibility, item.EligibilityWhy = "PUBLIC_ELIGIBLE", "same_content_in_public_anchor"
			return
		}
	case "contract":
		if c, ok := s.contractsByPath[item.Path]; ok {
			if !isAuthoritativeContract(c) {
				item.EligibilityWhy = candidateReason(c.Status, c.Provenance, "contract")
				return
			}
			if !s.matchesAnchor(item.Path) || !s.matchesAnchor(c.Metadata) {
				item.EligibilityWhy = "content_not_matched_in_public_anchor"
				return
			}
			item.Eligibility, item.EligibilityWhy = "PUBLIC_ELIGIBLE", "same_content_in_public_anchor"
			return
		}
	case "decision":
		if dec, ok := s.decisionsByPath[item.Path]; ok && !isAuthoritativeDecision(dec) {
			item.EligibilityWhy = candidateReason(dec.Status, dec.Provenance, "decision")
			return
		}
	case "question":
		item.EligibilityWhy = questionEligibilityReason(s.questionsByPath, item.Path)
		return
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

func (s *contextSelection) hasCapabilityIndex(name string) bool {
	dir := s.fixed.cfg.Knowledge.References
	if tail, ok := strings.CutPrefix(name, dir+"/"); ok {
		if capID, _, nested := strings.Cut(tail, "/"); nested {
			index := path.Join(dir, capID, "index.md")
			if _, err := s.fixed.reader.Stat(s, index); err == nil {
				return true
			}
			if s.anchor != nil {
				if _, err := s.anchor.Stat(s, index); err == nil {
					return true
				}
			}
		}
	}
	return false
}

func candidateReason(status, provenance, kind string) string {
	switch provenance {
	case "code_derived":
		return "code_derived_candidate"
	case "ai_draft":
		return "ai_draft_candidate"
	}
	if status == "draft" {
		return "draft_" + kind
	}
	return "candidate_" + kind
}

func questionEligibilityReason(questions map[string]questionRecord, p string) string {
	q, ok := questions[p]
	if !ok {
		return "unstructured_question"
	}
	switch q.Status {
	case "open":
		return "open_question"
	case "answered":
		if len(q.WrittenBackTo) == 0 {
			return "answered_pending_writeback"
		}
		return "answered_written_back"
	case "dropped":
		return "dropped_question"
	default:
		return "question_reference"
	}
}

func (s *contextSelection) formatRuleRecordingSource(rule capabilityRule) string {
	parts := make([]string, 0, len(rule.Sources))
	for _, src := range rule.Sources {
		if src.Type == "question" {
			if q, ok := s.questionsByID[src.Ref]; ok && q.Answer != nil {
				parts = append(parts, fmt.Sprintf("%s (%s)", src.Ref, formatQuestionAnswerSource(q)))
				continue
			}
		}
		entry := src.Type + ":" + src.Ref
		if src.Note != "" {
			entry += " (" + src.Note + ")"
		}
		parts = append(parts, entry)
	}
	if len(parts) == 0 {
		return "oral_recorded"
	}
	return strings.Join(parts, "; ")
}

func formatContractRecordingSource(c dataContract) string {
	if len(c.Owners) == 0 {
		return "oral_recorded"
	}
	return "oral_recorded (owners: " + strings.Join(c.Owners, ", ") + ")"
}

func (s *contextSelection) formatDecisionRecordingSource(dec decision) string {
	parts := []string{}
	for _, qid := range dec.SourceQuestions {
		if q, ok := s.questionsByID[qid]; ok && q.Answer != nil {
			parts = append(parts, fmt.Sprintf("%s (%s)", qid, formatQuestionAnswerSource(q)))
		} else {
			parts = append(parts, qid)
		}
	}
	for _, ev := range dec.Evidence {
		parts = append(parts, ev.System+":"+ev.Reference)
	}
	if len(parts) == 0 {
		return "oral_recorded"
	}
	return strings.Join(parts, "; ")
}

func formatQuestionAnswerSource(q questionRecord) string {
	if q.Answer == nil {
		return ""
	}
	a := q.Answer
	prefix := ""
	if a.Channel == "oral" {
		prefix = "oral_recorded: "
	}
	out := fmt.Sprintf("%sanswered_by=%s answered_on=%s channel=%s recorded_by=%s",
		prefix, a.AnsweredBy, a.AnsweredOn, a.Channel, a.RecordedBy)
	if a.TraceRef != "" {
		out += " trace_ref=" + a.TraceRef
	}
	return out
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
	return s.readBudgeted(r, name, contextFiles, contextReadSize, &s.documentCount, &s.readBytes)
}

func (s *contextSelection) readMeta(r snapshot.SnapshotReader, name string) (snapshot.Content, error) {
	return s.readBudgeted(r, name, contextMetaFiles, contextMetaReadSize, &s.metaFileCount, &s.metaReadBytes)
}

func (s *contextSelection) readBudgeted(
	r snapshot.SnapshotReader,
	name string,
	maxFiles int,
	maxTotalBytes int,
	fileCount *int,
	readBytes *int,
) (snapshot.Content, error) {
	cache := s.reads[r]
	if cache == nil {
		cache = map[string]contextRead{}
		s.reads[r] = cache
	}
	if old, ok := cache[name]; ok {
		return old.content, old.err
	}
	limit := min(contextFileSize, maxTotalBytes-*readBytes)
	if limit <= 0 || *fileCount >= maxFiles {
		s.omit(name, "read_budget")
		return snapshot.Content{}, errContextLimit
	}
	content, err := r.ReadFileLimit(s, name, limit)
	if errors.Is(err, snapshot.ErrLimit) {
		*fileCount++
		*readBytes += limit
		s.omit(name, "file_size_or_total_read_budget")
		err = errContextLimit
	}
	if err == nil {
		*fileCount++
		*readBytes += len(content.Bytes)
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

type summaryOpenQuestion struct {
	ID                string `json:"question_id"`
	Capability        string `json:"capability"`
	Owner             string `json:"owner"`
	Due               string `json:"due,omitempty"`
	AskedTo           string `json:"asked_to,omitempty"`
	Direct            bool   `json:"direct_task_link"`
	InterimAssumption string `json:"interim_assumption,omitempty"`
	Path              string `json:"path"`
}

type summaryWritebackItem struct {
	ID         string `json:"question_id"`
	Capability string `json:"capability"`
	Owner      string `json:"owner"`
	Summary    string `json:"answer_summary"`
	AnsweredBy string `json:"answered_by"`
	AnsweredOn string `json:"answered_on"`
	Channel    string `json:"channel"`
	RecordedBy string `json:"recorded_by"`
	TraceRef   string `json:"trace_ref,omitempty"`
	Provenance string `json:"provenance,omitempty"`
	Path       string `json:"path"`
}

type summaryTable struct {
	Name            string   `json:"name"`
	ContractID      string   `json:"contract_id"`
	OwnerRepository string   `json:"owner_repository"`
	Owners          []string `json:"owners"`
	Writers         []string `json:"writers"`
	Readers         []string `json:"readers"`
}

type contextSummary struct {
	Capabilities            []string               `json:"capabilities"`
	OpenQuestionCount       int                    `json:"open_question_count"`
	OpenQuestions           []summaryOpenQuestion  `json:"open_questions"`
	DirectOpenQuestions     []string               `json:"direct_open_questions"`
	DesignConverged         bool                   `json:"design_converged"`
	DesignConvergencePrompt string                 `json:"design_convergence_prompt,omitempty"`
	PendingWritebackCount   int                    `json:"pending_writeback_count"`
	PendingWritebacks       []summaryWritebackItem `json:"pending_writebacks"`
	RelatedTables           []summaryTable         `json:"related_tables"`
	RelatedRepositories     []string               `json:"related_repositories"`
	Owners                  []string               `json:"owners"`
	ProvenanceCounts        map[string]int         `json:"provenance_counts"`
	OmissionReasons         map[string]int         `json:"omission_reasons"`
	NavigationHints         []string               `json:"navigation_hints"`
}

func (s *contextSelection) buildSummary() contextSummary {
	capSet := map[string]bool{}
	for c := range s.taskCapabilities {
		capSet[c] = true
	}
	for _, r := range s.selectedRules {
		capSet[r.Capability] = true
	}
	for _, c := range s.selectedContracts {
		for _, capID := range c.Capabilities {
			capSet[capID] = true
		}
	}
	for _, q := range s.selectedQuestions {
		capSet[q.Capability] = true
	}

	openQuestions := []summaryOpenQuestion{}
	directOpen := []string{}
	pendingWritebacks := []summaryWritebackItem{}
	for _, qid := range sortedKeys(s.selectedQuestions) {
		q := s.selectedQuestions[qid]
		switch q.Status {
		case "open":
			direct := s.directQuestions[q.ID]
			openQuestions = append(openQuestions, summaryOpenQuestion{
				ID:                q.ID,
				Capability:        q.Capability,
				Owner:             q.Owner,
				Due:               q.Due,
				AskedTo:           q.AskedTo,
				Direct:            direct,
				InterimAssumption: q.InterimAssumption,
				Path:              q.Path,
			})
			if direct {
				directOpen = append(directOpen, q.ID)
			}
		case "answered":
			if len(q.WrittenBackTo) == 0 && q.Answer != nil {
				prov := ""
				if q.Answer.Channel == "oral" {
					prov = "oral_recorded"
				}
				pendingWritebacks = append(pendingWritebacks, summaryWritebackItem{
					ID:         q.ID,
					Capability: q.Capability,
					Owner:      q.Owner,
					Summary:    q.Answer.Summary,
					AnsweredBy: q.Answer.AnsweredBy,
					AnsweredOn: q.Answer.AnsweredOn,
					Channel:    q.Answer.Channel,
					RecordedBy: q.Answer.RecordedBy,
					TraceRef:   q.Answer.TraceRef,
					Provenance: prov,
					Path:       q.Path,
				})
			}
		}
	}

	designConverged := len(directOpen) == 0
	var convergencePrompt string
	if !designConverged {
		convergencePrompt = fmt.Sprintf(
			"Design not converged: task directly links open question(s) %s; confirm owners and due dates before finalizing.",
			strings.Join(directOpen, ", "),
		)
	}

	contractSet := map[string]bool{}
	for cid := range s.taskContracts {
		contractSet[cid] = true
	}
	for cid := range s.selectedContracts {
		contractSet[cid] = true
	}

	tablesByName := map[string]summaryTable{}
	repoSet := map[string]bool{}
	ownerSet := map[string]bool{}

	for _, cid := range sortedKeys(s.selectedContracts) {
		c := s.selectedContracts[cid]
		repoSet[c.OwnerRepository] = true
		writers := make([]string, 0, len(c.DeclaredWriters))
		for _, w := range c.DeclaredWriters {
			repoSet[w.RepositoryID] = true
			if !slices.Contains(writers, w.RepositoryID) {
				writers = append(writers, w.RepositoryID)
			}
		}
		slices.Sort(writers)
		readers := make([]string, 0, len(c.DeclaredReaders))
		for _, r := range c.DeclaredReaders {
			repoSet[r.RepositoryID] = true
			if !slices.Contains(readers, r.RepositoryID) {
				readers = append(readers, r.RepositoryID)
			}
		}
		slices.Sort(readers)
		cOwners := slices.Clone(c.Owners)
		slices.Sort(cOwners)
		for _, o := range c.Owners {
			ownerSet[o] = true
		}
		for _, va := range c.VerifiedAgainst {
			repoSet[va.RepositoryID] = true
		}
		for _, tbl := range c.Tables {
			if _, exists := tablesByName[tbl.Name]; !exists {
				tablesByName[tbl.Name] = summaryTable{
					Name:            tbl.Name,
					ContractID:      c.ID,
					OwnerRepository: c.OwnerRepository,
					Owners:          cOwners,
					Writers:         writers,
					Readers:         readers,
				}
			}
		}
	}

	tables := make([]summaryTable, 0, len(tablesByName))
	for _, name := range sortedKeys(tablesByName) {
		tables = append(tables, tablesByName[name])
	}
	slices.SortFunc(tables, func(x, y summaryTable) int {
		return cmp.Or(strings.Compare(x.Name, y.Name), strings.Compare(x.ContractID, y.ContractID))
	})

	for _, rec := range s.taskRecords {
		if rec.Owner != nil && strings.TrimSpace(*rec.Owner) != "" {
			ownerSet[*rec.Owner] = true
		}
		for _, tr := range rec.Repositories {
			repoSet[tr.ID] = true
		}
	}
	for _, r := range s.selectedRules {
		for _, o := range r.Owners {
			ownerSet[o] = true
		}
		for _, va := range r.VerifiedAgainst {
			repoSet[va.RepositoryID] = true
		}
	}
	for _, q := range s.selectedQuestions {
		if q.Status == "open" || (q.Status == "answered" && len(q.WrittenBackTo) == 0) {
			if strings.TrimSpace(q.Owner) != "" {
				ownerSet[q.Owner] = true
			}
		}
		for _, repoID := range q.ImpactRepositories {
			repoSet[repoID] = true
		}
	}
	if s.fixed != nil {
		for _, capCfg := range s.fixed.cfg.Capabilities {
			if capSet[capCfg.ID] {
				for _, o := range capCfg.Owners {
					ownerSet[o] = true
				}
			}
		}
		for _, ir := range s.fixed.cfg.ImpactRules {
			matched := false
			for _, capID := range ir.Capabilities {
				if capSet[capID] {
					matched = true
					break
				}
			}
			if !matched {
				for _, cid := range ir.Contracts {
					if contractSet[cid] {
						matched = true
						break
					}
				}
			}
			if matched {
				repoSet[ir.Repository] = true
			}
		}
	}

	provCounts := map[string]int{
		"written":       0,
		"oral_recorded": 0,
		"code_derived":  0,
		"ai_draft":      0,
	}
	for _, item := range s.items {
		if item.Provenance != "" {
			provCounts[item.Provenance]++
		}
	}

	omissionReasons := map[string]int{}
	for _, om := range s.omitted {
		omissionReasons[om.Reason]++
	}

	navHints := []string{}
	if s.limited || s.code != 0 {
		if len(s.taskCapabilities) == 0 && len(s.taskContracts) == 0 && len(s.directQuestions) == 0 {
			navHints = append(navHints, fmt.Sprintf(
				"Add related_capabilities, related_contracts, related_questions, or knowledge_refs to %s",
				path.Join(s.taskDirForHints(), taskMetadata),
			))
		}
		if s.fixed != nil {
			if len(s.fixed.cfg.Knowledge.Entrypoints) > 0 {
				navHints = append(navHints, "Entrypoints: "+strings.Join(s.fixed.cfg.Knowledge.Entrypoints, ", "))
			}
			if len(s.fixed.cfg.Capabilities) > 0 {
				declared := make([]string, 0, len(s.fixed.cfg.Capabilities))
				for _, c := range s.fixed.cfg.Capabilities {
					declared = append(declared, fmt.Sprintf("%s (%s)", c.ID, strings.Join(c.Owners, ", ")))
				}
				slices.Sort(declared)
				navHints = append(navHints, "Declared capabilities: "+strings.Join(declared, "; "))
			}
		}
		if s.omittedCount > 0 {
			navHints = append(navHints, "Use --json to inspect omitted_references and unresolved_references")
		}
	}

	return contextSummary{
		Capabilities:            sortedKeys(capSet),
		OpenQuestionCount:       len(openQuestions),
		OpenQuestions:           openQuestions,
		DirectOpenQuestions:     directOpen,
		DesignConverged:         designConverged,
		DesignConvergencePrompt: convergencePrompt,
		PendingWritebackCount:   len(pendingWritebacks),
		PendingWritebacks:       pendingWritebacks,
		RelatedTables:           tables,
		RelatedRepositories:     sortedKeys(repoSet),
		Owners:                  sortedKeys(ownerSet),
		ProvenanceCounts:        provCounts,
		OmissionReasons:         omissionReasons,
		NavigationHints:         navHints,
	}
}

func (s *contextSelection) taskDirForHints() string {
	if s.fixed != nil {
		return path.Join(s.fixed.cfg.Knowledge.Tasks, s.task)
	}
	if s.draft != nil {
		return path.Join(s.draft.cfg.Knowledge.Tasks, s.task)
	}
	return path.Join("knowledge/iterations", s.task)
}
