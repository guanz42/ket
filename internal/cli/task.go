package cli

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"slices"
	"strings"

	"ket/internal/snapshot"
	"ket/schemas/v2"
)

const (
	taskMetadata = "iteration.json"
	taskIndex    = "00-index.md"
	taskChanges  = "00-knowledge-changes.md"
)

type taskRecord struct {
	v2.TaskInitRecord
	Capabilities []string     `json:"related_capabilities,omitempty"`
	Contracts    []string     `json:"related_contracts,omitempty"`
	Questions    []string     `json:"related_questions,omitempty"`
	Knowledge    []string     `json:"knowledge_refs,omitempty"`
	Closure      *taskClosure `json:"closure,omitempty"`
}

type taskClosure struct {
	Disposition string `json:"disposition"`
	Summary     string `json:"summary"`
	Refs        []struct {
		Revision string `json:"knowledge_revision,omitempty"`
		Path     string `json:"path"`
	} `json:"knowledge_refs"`
	Deferred *struct {
		Issue  string `json:"issue_ref"`
		Owner  string `json:"owner"`
		Target struct {
			Type  string `json:"type"`
			Value string `json:"value"`
		} `json:"target"`
		QuestionIDs []string `json:"question_ids,omitempty"`
	} `json:"deferred"`
}

func (a *invocation) initTask() {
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
	dir := path.Join(cfg.Knowledge.Tasks, a.task)
	entry, err := w.Stat(a, dir)
	if err == nil {
		code := "KET_TASK_EXISTS"
		if entry.Kind != snapshot.Directory {
			code = "KET_PATH_UNSAFE"
		}
		a.problem(1, code, dir, fs.ErrExist)
		return
	}
	if !errors.Is(err, fs.ErrNotExist) {
		a.problem(1, "KET_PATH_UNSAFE", dir, err)
		return
	}
	record, files := a.taskFiles(p, w, cfg)
	if a.code != 0 {
		return
	}
	branch, err := p.repo.Branch(a)
	if err != nil {
		a.problem(2, "KET_GIT_REV_UNAVAILABLE", "", err)
		return
	}
	protected := slices.Contains(cfg.Policy.Protected, branch) ||
		slices.Contains(cfg.Policy.Protected, "refs/heads/"+branch)
	if branch == "" || protected {
		message := "current branch is detached or listed as protected; use an isolated task branch"
		if cfg.Policy.Isolation {
			a.problem(1, "KET_GIT_ISOLATION_REQUIRED", "", errors.New(message))
			return
		}
		a.diagnose("KET_GIT_ISOLATION_RECOMMENDED", "WARNING", "", message)
	}
	head, err := a.head(p, "")
	if err != nil {
		a.problem(2, "KET_GIT_REV_UNAVAILABLE", "", err)
		return
	}
	base := head
	if a.revision != "" {
		base, err = a.head(p, a.revision)
		if err != nil {
			a.problem(2, "KET_GIT_REV_UNAVAILABLE", "", err)
			return
		}
	}
	status, err := p.repo.WorktreeStatus(a)
	if err != nil {
		a.problem(2, "KET_GIT_STATUS_UNAVAILABLE", "", err)
		return
	}
	if len(status) > 0 {
		a.diagnose("KET_GIT_DIRTY", "WARNING", "", "Git worktree is dirty")
	}
	record.KnowledgeBaseSHA = optional(base)
	raw, err := json.MarshalIndent(record, "", "  ")
	if err == nil {
		err = a.contracts.Validate(v2.Iteration, raw)
	}
	if err != nil {
		a.schemaError(1, "KET_TASK_METADATA_INVALID", path.Join(dir, taskMetadata), err)
		return
	}
	files[taskMetadata] = append(raw, '\n')
	if err := a.Err(); err != nil {
		a.problem(2, "KET_ROOT_UNAVAILABLE", dir, err)
		return
	}
	root, err := publicationRoot(p)
	if err != nil {
		a.problem(2, "KET_PATH_UNSAFE", dir, err)
		return
	}
	defer root.Close()
	parent, err := root.Subdirectory(cfg.Knowledge.Tasks, true)
	if err != nil {
		a.problem(2, "KET_PATH_UNSAFE", dir, err)
		return
	}
	defer parent.Close()
	if err := parent.PublishDirectory(a.task, files); err != nil {
		if errors.Is(err, fs.ErrExist) {
			a.problem(1, "KET_TASK_EXISTS", dir, err)
			return
		}
		a.problem(2, "KET_TASK_PUBLISH_FAILED", dir, err)
		return
	}
	a.response.Result = map[string]any{
		"task_slug": a.task, "task_directory": dir, "files": sortedKeys(files),
		"iteration": record, "head_revision": optional(head), "branch": optional(branch),
		"worktree_dirty": len(status) != 0, "isolation_verified": false,
	}
	a.body = fmt.Sprintf("Created task %s\nContext: ket context --task %s --format markdown\n", dir, a.task)
}

func (a *invocation) taskFiles(p *project, w *snapshot.WorktreeReader, cfg configuration) (taskRecord, map[string][]byte) {
	reader := bufio.NewReader(a.in)
	for _, field := range cfg.Policy.Required {
		value := map[string]*string{"source": &a.source, "owner": &a.owner, "source_type": &a.sourceType}[field]
		if *value != "" && !(field == "source_type" && *value == "unspecified") {
			continue
		}
		if a.terminal && !a.json {
			fmt.Fprintf(a.out, "%s: ", field)
			line, _ := reader.ReadString('\n')
			*value = strings.TrimSpace(line)
		}
		if *value == "" || field == "source_type" && *value == "unspecified" {
			a.problem(2, "KET_INPUT_REQUIRED", "", fmt.Errorf("project policy requires --%s", strings.ReplaceAll(field, "_", "-")))
			location := "/" + field
			a.response.Diagnostics[len(a.response.Diagnostics)-1].Location = &location
		}
	}
	repos := []v2.TaskRepository{}
	if len(a.initRepos) > 0 {
		for _, id := range a.initRepos {
			if _, ok := cfg.repository(id); !ok {
				a.problem(1, "KET_REPOSITORY_UNKNOWN", configFile, fmt.Errorf("unknown repository %q", id))
				continue
			}
			repos = append(repos, v2.TaskRepository{ID: id})
		}
	} else if len(cfg.Repositories) == 1 {
		repos = append(repos, v2.TaskRepository{ID: cfg.Repositories[0].ID})
	}
	for _, capID := range a.initCapabilities {
		if !ruleHasCapability(cfg, capID) {
			a.problem(1, "KET_TASK_METADATA_INVALID", configFile, fmt.Errorf("capability %q is not declared in ket.json", capID))
		}
	}
	var headTree *snapshot.GitTreeReader
	if len(a.initContracts) > 0 || len(a.initQuestions) > 0 {
		headTree = a.optionalHeadTree(p)
	}
	for _, contractID := range a.initContracts {
		metaPath := path.Join(cfg.Knowledge.Contracts, contractID+".meta.json")
		if !a.pathExistsInReaders(w, headTree, metaPath) {
			a.problem(1, "KET_TASK_METADATA_INVALID", metaPath, fmt.Errorf("related contract %q does not exist", contractID))
		}
	}
	for _, qid := range a.initQuestions {
		metaPath := path.Join(cfg.Knowledge.Questions, qid+".meta.json")
		if !a.pathExistsInReaders(w, headTree, metaPath) {
			a.problem(1, "KET_QUESTION_NOT_FOUND", metaPath, fmt.Errorf("related question %q does not exist", qid))
		}
	}

	title := a.title
	if title == "" {
		title = a.task
	}
	record := taskRecord{
		TaskInitRecord: v2.TaskInitRecord{
			SchemaVersion: v2.Version, TaskSlug: a.task, Title: title, SourceType: a.sourceType,
			Source: optional(a.source), Owner: optional(a.owner), Status: "in_progress",
			Stages: []string{}, Repositories: repos,
		},
		Capabilities: slices.Clone(a.initCapabilities),
		Contracts:    slices.Clone(a.initContracts),
		Questions:    slices.Clone(a.initQuestions),
	}

	indexTpl, err := a.loadManagedTemplate(w, "knowledge/templates/task/00-index.md", "templates/task/00-index.md")
	if err != nil {
		return record, nil
	}
	changesTpl, err := a.loadManagedTemplate(w, "knowledge/templates/task/00-knowledge-changes.md", "templates/task/00-knowledge-changes.md")
	if err != nil {
		return record, nil
	}
	files := map[string][]byte{
		taskIndex:   renderTaskIndexTemplate(indexTpl, a.task, a.source, a.initCapabilities, a.initQuestions),
		taskChanges: changesTpl,
	}
	if a.stages == "" {
		return record, files
	}
	for id := range strings.SplitSeq(a.stages, ",") {
		name, ok := cfg.Stages[id]
		if !ok || slices.Contains(record.Stages, id) {
			a.problem(1, "KET_TASK_METADATA_INVALID", "", fmt.Errorf("unknown or duplicate stage %q", id))
			continue
		}
		record.Stages = append(record.Stages, id)
		files[name] = []byte("# " + id + "\n")
	}
	return record, files
}

func renderTaskIndexTemplate(tpl []byte, slug, source string, capabilities, questions []string) []byte {
	text := string(tpl)
	text = strings.ReplaceAll(text, "<task-slug>", slug)
	text = strings.ReplaceAll(text, "`example-task`", "`"+slug+"`")
	if len(capabilities) > 0 {
		text = strings.ReplaceAll(text, "`example-capability`", formatInlineCodes(capabilities))
	} else {
		text = strings.ReplaceAll(text, "`example-capability`", "待补充")
	}
	if source != "" {
		text = strings.ReplaceAll(text, "链接或概述本次已授权的需求或 Issue。", source)
	}
	if len(questions) > 0 {
		text = strings.ReplaceAll(text, "列出 `iteration.json` 的 `related_questions` 中引用的 `Q-NNN` 列表。", formatInlineCodes(questions))
	}
	return []byte(text)
}

func formatInlineCodes(items []string) string {
	quoted := make([]string, len(items))
	for i, item := range items {
		quoted[i] = "`" + item + "`"
	}
	return strings.Join(quoted, "、")
}
