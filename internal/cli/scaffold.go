package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"ket/internal/snapshot"
	"ket/schemas/v2"
	"ket/skills"
)

const maxScaffoldAllocationAttempts = 64

var (
	questionIDPattern     = regexp.MustCompile(`^Q-[0-9]{3,}$`)
	questionNumberPattern = regexp.MustCompile(`^Q-([0-9]+)(?:\.md|\.meta\.json)$`)
	adrNumberPattern      = regexp.MustCompile(`^ADR-([0-9]+)(?:\.md|\.meta\.json)$`)
)

// csvSliceFlag accepts repeatable flags and optional comma-separated values while deduplicating in order.
type csvSliceFlag struct {
	values   *[]string
	validate func(string) error
}

func (f *csvSliceFlag) String() string {
	if f.values == nil {
		return ""
	}
	return strings.Join(*f.values, ",")
}

func (f *csvSliceFlag) Set(value string) error {
	if strings.TrimSpace(value) == "" || !utf8.ValidString(value) {
		return errors.New("value must be nonempty UTF-8")
	}
	for part := range strings.SplitSeq(value, ",") {
		if part == "" || strings.TrimSpace(part) != part || !utf8.ValidString(part) {
			return fmt.Errorf("invalid list item %q", part)
		}
		if f.validate != nil {
			if err := f.validate(part); err != nil {
				return err
			}
		}
		if !slices.Contains(*f.values, part) {
			*f.values = append(*f.values, part)
		}
	}
	return nil
}

func isStrictDate(value string) bool {
	_, err := parseStrictDate(value)
	return err == nil
}

func (a *invocation) loadManagedTemplate(w *snapshot.WorktreeReader, worktreePath, embeddedPath string) ([]byte, error) {
	file, err := w.ReadFile(a, worktreePath)
	if err == nil {
		if !validText(file.Bytes) {
			a.problem(1, "KET_PATH_UNSAFE", worktreePath, errors.New("expected a UTF-8 template document"))
			return nil, errors.New("invalid template encoding")
		}
		return file.Bytes, nil
	}
	if !errors.Is(err, fs.ErrNotExist) {
		a.problem(1, "KET_PATH_UNSAFE", worktreePath, err)
		return nil, err
	}
	raw, err := skills.Files.ReadFile(embeddedPath)
	if err != nil {
		a.problem(2, "KET_CONFIG_INVALID", embeddedPath, err)
		return nil, err
	}
	return raw, nil
}

func (a *invocation) optionalHeadTree(p *project) *snapshot.GitTreeReader {
	head, err := a.head(p, "")
	if err != nil || head == "" {
		return nil
	}
	tree, err := a.gitTree(p, head)
	if err != nil {
		return nil
	}
	return tree
}

func (a *invocation) pathExistsInReaders(w *snapshot.WorktreeReader, headTree *snapshot.GitTreeReader, rel string) bool {
	if entry, err := w.Stat(a, rel); err == nil && entry.Kind == snapshot.File {
		return true
	}
	if headTree != nil {
		if entry, err := headTree.Stat(a, rel); err == nil && entry.Kind == snapshot.File {
			return true
		}
	}
	return false
}

func (a *invocation) nextSequentialNumber(w *snapshot.WorktreeReader, headTree *snapshot.GitTreeReader, dir string, pattern *regexp.Regexp) (int, error) {
	highest := 0
	scanReader := func(r snapshot.SnapshotReader) error {
		if r == nil {
			return nil
		}
		entry, err := r.Stat(a, dir)
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		if entry.Kind != snapshot.Directory {
			return fmt.Errorf("%s is not a directory", dir)
		}
		return r.Walk(a, dir, func(e snapshot.Entry) error {
			if e.Path == dir {
				return nil
			}
			if e.Kind == snapshot.Directory {
				return fs.SkipDir
			}
			if m := pattern.FindStringSubmatch(path.Base(e.Path)); m != nil {
				if n, err := strconv.Atoi(m[1]); err == nil && n > highest {
					highest = n
				}
			}
			return nil
		})
	}
	if err := scanReader(w); err != nil {
		return 0, err
	}
	if err := scanReader(headTree); err != nil {
		return 0, err
	}
	return highest + 1, nil
}

func (a *invocation) initQuestion() {
	p := a.discover()
	if p == nil {
		return
	}
	w := a.worktree(p)
	if w == nil {
		return
	}
	defer w.Close()
	cfg, err := a.loadConfig(w)
	if err != nil {
		a.schemaError(2, "KET_CONFIG_INVALID", configFile, err)
		return
	}

	capID := a.questionCapability
	if capID == "" {
		if len(cfg.Capabilities) == 1 {
			capID = cfg.Capabilities[0].ID
		} else {
			a.problem(2, "KET_INPUT_REQUIRED", "", errors.New("question init requires --capability ID"))
			return
		}
	}
	var capDecl *capability
	for i := range cfg.Capabilities {
		if cfg.Capabilities[i].ID == capID {
			capDecl = &cfg.Capabilities[i]
			break
		}
	}
	if capDecl == nil {
		a.problem(1, "KET_TASK_METADATA_INVALID", configFile, fmt.Errorf("capability %q is not declared in ket.json", capID))
		return
	}

	owner := strings.TrimSpace(a.owner)
	if owner == "" && len(capDecl.Owners) > 0 {
		owner = capDecl.Owners[0]
	}
	if owner == "" {
		a.problem(2, "KET_INPUT_REQUIRED", "", errors.New("question init requires --owner ID"))
		return
	}
	raisedBy := strings.TrimSpace(a.raisedBy)
	if raisedBy == "" {
		raisedBy = owner
	}
	raisedOn := a.raisedOn
	if raisedOn == "" {
		raisedOn = time.Now().Format(time.DateOnly)
	}

	impactRepos := slices.Clone(a.initRepos)
	if len(impactRepos) > 0 {
		for _, id := range impactRepos {
			if _, ok := cfg.repository(id); !ok {
				a.problem(1, "KET_REPOSITORY_UNKNOWN", configFile, fmt.Errorf("unknown repository %q", id))
			}
		}
	} else if len(cfg.Repositories) == 1 {
		impactRepos = []string{cfg.Repositories[0].ID}
	}

	headTree := a.optionalHeadTree(p)
	if a.task != "" {
		iterPath := path.Join(cfg.Knowledge.Tasks, a.task, taskMetadata)
		if !a.pathExistsInReaders(w, headTree, iterPath) {
			a.problem(1, "KET_TASK_METADATA_INVALID", iterPath, fmt.Errorf("source task %q does not exist", a.task))
		}
	}
	if a.code != 0 {
		return
	}

	tpl, err := a.loadManagedTemplate(w, "knowledge/templates/question/Q-000.md", "templates/question/Q-000.md")
	if err != nil {
		return
	}
	nextNum, err := a.nextSequentialNumber(w, headTree, cfg.Knowledge.Questions, questionNumberPattern)
	if err != nil {
		a.problem(1, "KET_PATH_UNSAFE", cfg.Knowledge.Questions, err)
		return
	}

	root, err := publicationRoot(p)
	if err != nil {
		a.problem(2, "KET_PATH_UNSAFE", cfg.Knowledge.Questions, err)
		return
	}
	defer root.Close()
	parent, err := root.Subdirectory(cfg.Knowledge.Questions, true)
	if err != nil {
		a.problem(2, "KET_PATH_UNSAFE", cfg.Knowledge.Questions, err)
		return
	}
	defer parent.Close()

	title := strings.TrimSpace(a.title)
	if title == "" {
		title = "待确认问题"
	}

	var published questionRecord
	var metaPath, docPath string
	for attempt := range maxScaffoldAllocationAttempts {
		qid := fmt.Sprintf("Q-%03d", nextNum+attempt)
		docName := qid + ".md"
		metaName := qid + ".meta.json"
		rec := questionRecord{
			SchemaVersion:      v2.Version,
			ID:                 qid,
			Document:           docName,
			Capability:         capID,
			Status:             "open",
			RaisedBy:           raisedBy,
			RaisedOn:           raisedOn,
			Owner:              owner,
			AskedTo:            strings.TrimSpace(a.askedTo),
			Due:                a.due,
			ImpactRepositories: impactRepos,
			SourceTask:         a.task,
			InterimAssumption:  strings.TrimSpace(a.interimAssumption),
		}
		metaRaw, err := json.MarshalIndent(rec, "", "  ")
		if err == nil {
			err = a.contracts.Validate(v2.Question, metaRaw)
		}
		if err != nil {
			a.schemaError(1, "KET_QUESTION_INVALID", path.Join(cfg.Knowledge.Questions, metaName), err)
			return
		}
		metaRaw = append(metaRaw, '\n')
		docRaw := renderQuestionTemplate(tpl, qid, title, capID, a.task)
		if err := parent.PublishFilePair(metaName, metaRaw, docName, docRaw); err != nil {
			if errors.Is(err, fs.ErrExist) {
				continue
			}
			a.problem(2, "KET_QUESTION_PUBLISH_FAILED", path.Join(cfg.Knowledge.Questions, metaName), err)
			return
		}
		published = rec
		metaPath = path.Join(cfg.Knowledge.Questions, metaName)
		docPath = path.Join(cfg.Knowledge.Questions, docName)
		break
	}
	if published.ID == "" {
		a.problem(2, "KET_QUESTION_PUBLISH_FAILED", cfg.Knowledge.Questions, errors.New("exhausted question ID allocation attempts"))
		return
	}

	nextSteps := []string{
		fmt.Sprintf("Fill in %s with concrete trigger conditions and candidate options", docPath),
	}
	if a.task != "" {
		nextSteps = append(nextSteps, fmt.Sprintf("Add %q to %s related_questions", published.ID, path.Join(cfg.Knowledge.Tasks, a.task, taskMetadata)))
	} else {
		nextSteps = append(nextSteps, fmt.Sprintf("Reference %q in the relevant iteration.json related_questions", published.ID))
	}
	nextSteps = append(nextSteps, "Run ket validate to verify the new question pair")

	a.response.Result = map[string]any{
		"question_id": published.ID,
		"directory":   cfg.Knowledge.Questions,
		"document":    docPath,
		"metadata":    metaPath,
		"files":       []string{docPath, metaPath},
		"question":    published,
		"next_steps":  nextSteps,
	}
	a.body = fmt.Sprintf("Created question %s (%s, %s)\n", published.ID, docPath, metaPath)
}

func renderQuestionTemplate(tpl []byte, qid, title, capID, taskSlug string) []byte {
	text := string(tpl)
	text = strings.ReplaceAll(text, "Q-000", qid)
	text = strings.ReplaceAll(text, "<具体问题标题>", title)
	text = strings.ReplaceAll(text, "`example-capability`", "`"+capID+"`")
	if taskSlug != "" {
		text = strings.ReplaceAll(text, "`<task-slug>`", "`"+taskSlug+"`")
		text = strings.ReplaceAll(text, "<task-slug>", taskSlug)
	} else {
		text = strings.ReplaceAll(text, "`<task-slug>`", "待补充")
	}
	return []byte(text)
}

type adrInitRecord struct {
	SchemaVersion   int      `json:"schema_version"`
	DecisionID      string   `json:"decision_id"`
	Document        string   `json:"document"`
	Status          string   `json:"status"`
	DecisionKind    string   `json:"decision_kind"`
	Provenance      string   `json:"provenance"`
	SourceQuestions []string `json:"source_questions,omitempty"`
	Capabilities    []string `json:"capabilities"`
	Contracts       []string `json:"contracts"`
	ReviewEvidence  []struct {
		System    string `json:"system"`
		Reference string `json:"reference"`
	} `json:"review_evidence"`
	Supersedes []string `json:"supersedes"`
}

func (a *invocation) initADR() {
	p := a.discover()
	if p == nil {
		return
	}
	w := a.worktree(p)
	if w == nil {
		return
	}
	defer w.Close()
	cfg, err := a.loadConfig(w)
	if err != nil {
		a.schemaError(2, "KET_CONFIG_INVALID", configFile, err)
		return
	}

	for _, capID := range a.initCapabilities {
		if !ruleHasCapability(cfg, capID) {
			a.problem(1, "KET_DECISION_INVALID", configFile, fmt.Errorf("capability %q is not declared in ket.json", capID))
		}
	}
	headTree := a.optionalHeadTree(p)
	for _, contractID := range a.initContracts {
		metaPath := path.Join(cfg.Knowledge.Contracts, contractID+".meta.json")
		if !a.pathExistsInReaders(w, headTree, metaPath) {
			a.problem(1, "KET_DECISION_INVALID", metaPath, fmt.Errorf("contract %q does not exist", contractID))
		}
	}
	for _, qid := range a.initQuestions {
		metaPath := path.Join(cfg.Knowledge.Questions, qid+".meta.json")
		if !a.pathExistsInReaders(w, headTree, metaPath) {
			a.problem(1, "KET_QUESTION_NOT_FOUND", metaPath, fmt.Errorf("source question %q does not exist", qid))
		}
	}
	for _, supID := range a.adrSupersedes {
		metaPath := path.Join(cfg.Knowledge.Decisions, supID+".meta.json")
		if !a.pathExistsInReaders(w, headTree, metaPath) {
			a.problem(1, "KET_DECISION_INVALID", metaPath, fmt.Errorf("superseded decision %q does not exist", supID))
		}
	}
	if a.adrKind == "product" && a.adrStatus == "accepted" && a.adrProvenance != "written" && a.adrProvenance != "oral_recorded" {
		a.problem(1, "KET_DECISION_EVIDENCE_MISSING", "", fmt.Errorf("accepted product decision must have written or oral_recorded provenance, got %q", a.adrProvenance))
	}
	if a.adrKind == "product" && a.adrProvenance == "oral_recorded" && len(a.initQuestions) == 0 {
		a.problem(1, "KET_DECISION_EVIDENCE_MISSING", "", errors.New("oral product decision without review_evidence requires at least one --question Q-NNN"))
	}
	if a.code != 0 {
		return
	}

	tpl, err := a.loadManagedTemplate(w, "knowledge/templates/decision/ADR-001.md", "templates/decision/ADR-001.md")
	if err != nil {
		return
	}
	nextNum, err := a.nextSequentialNumber(w, headTree, cfg.Knowledge.Decisions, adrNumberPattern)
	if err != nil {
		a.problem(1, "KET_PATH_UNSAFE", cfg.Knowledge.Decisions, err)
		return
	}

	root, err := publicationRoot(p)
	if err != nil {
		a.problem(2, "KET_PATH_UNSAFE", cfg.Knowledge.Decisions, err)
		return
	}
	defer root.Close()
	parent, err := root.Subdirectory(cfg.Knowledge.Decisions, true)
	if err != nil {
		a.problem(2, "KET_PATH_UNSAFE", cfg.Knowledge.Decisions, err)
		return
	}
	defer parent.Close()

	title := strings.TrimSpace(a.title)
	if title == "" {
		title = "待决策记录"
	}

	caps := slices.Clone(a.initCapabilities)
	if caps == nil {
		caps = []string{}
	}
	contracts := slices.Clone(a.initContracts)
	if contracts == nil {
		contracts = []string{}
	}
	supersedes := slices.Clone(a.adrSupersedes)
	if supersedes == nil {
		supersedes = []string{}
	}

	var published adrInitRecord
	var metaPath, docPath string
	for attempt := range maxScaffoldAllocationAttempts {
		id := fmt.Sprintf("ADR-%03d", nextNum+attempt)
		docName := id + ".md"
		metaName := id + ".meta.json"
		rec := adrInitRecord{
			SchemaVersion:   v2.Version,
			DecisionID:      id,
			Document:        docName,
			Status:          a.adrStatus,
			DecisionKind:    a.adrKind,
			Provenance:      a.adrProvenance,
			SourceQuestions: slices.Clone(a.initQuestions),
			Capabilities:    caps,
			Contracts:       contracts,
			ReviewEvidence: []struct {
				System    string `json:"system"`
				Reference string `json:"reference"`
			}{},
			Supersedes: supersedes,
		}
		metaRaw, err := json.MarshalIndent(rec, "", "  ")
		if err == nil {
			err = a.contracts.Validate(v2.ADR, metaRaw)
		}
		if err != nil {
			a.schemaError(1, "KET_DECISION_INVALID", path.Join(cfg.Knowledge.Decisions, metaName), err)
			return
		}
		metaRaw = append(metaRaw, '\n')
		docRaw := renderADRTemplate(tpl, id, title)
		if err := parent.PublishFilePair(metaName, metaRaw, docName, docRaw); err != nil {
			if errors.Is(err, fs.ErrExist) {
				continue
			}
			a.problem(2, "KET_DECISION_PUBLISH_FAILED", path.Join(cfg.Knowledge.Decisions, metaName), err)
			return
		}
		published = rec
		metaPath = path.Join(cfg.Knowledge.Decisions, metaName)
		docPath = path.Join(cfg.Knowledge.Decisions, docName)
		break
	}
	if published.DecisionID == "" {
		a.problem(2, "KET_DECISION_PUBLISH_FAILED", cfg.Knowledge.Decisions, errors.New("exhausted ADR ID allocation attempts"))
		return
	}

	nextSteps := []string{
		fmt.Sprintf("Document context, alternatives and rationale in %s", docPath),
		"Run ket validate to verify decision metadata and evidence links",
	}
	a.response.Result = map[string]any{
		"decision_id": published.DecisionID,
		"directory":   cfg.Knowledge.Decisions,
		"document":    docPath,
		"metadata":    metaPath,
		"files":       []string{docPath, metaPath},
		"decision":    published,
		"next_steps":  nextSteps,
	}
	a.body = fmt.Sprintf("Created decision %s (%s, %s)\n", published.DecisionID, docPath, metaPath)
}

func renderADRTemplate(tpl []byte, id, title string) []byte {
	text := string(tpl)
	text = strings.ReplaceAll(text, "ADR-001", id)
	text = strings.ReplaceAll(text, "<决策结论>", title)
	return []byte(text)
}
