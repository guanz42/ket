package cli

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"ket/internal/atomicfs"
	"ket/internal/snapshot"
	"ket/schemas/v1"
	"ket/skills"
)

type operation struct {
	Action string `json:"action"`
	Path   string `json:"path"`
}

const rootSkill = "SKILL.md"

var setupNextSteps = []string{
	"Read knowledge/SKILL.md, development/SKILL.md and review/SKILL.md",
	"Instantiate templates from knowledge/templates/ to build initial evidence-backed knowledge, then run ket validate",
	"Review and commit the configuration and knowledge through the project's Git workflow",
	"Run ket doctor and ket context --task SLUG --format markdown",
}

type setupTemplateFile struct {
	source string
	target string
}

var setupTemplateFiles = []setupTemplateFile{
	{source: "templates/rules/rules.md", target: "knowledge/templates/rules/rules.md"},
	{source: "templates/rules/rules.meta.json", target: "knowledge/templates/rules/rules.meta.json"},
	{source: "templates/question/Q-000.md", target: "knowledge/templates/question/Q-000.md"},
	{source: "templates/question/Q-000.meta.json", target: "knowledge/templates/question/Q-000.meta.json"},
	{source: "templates/decision/ADR-001.md", target: "knowledge/templates/decision/ADR-001.md"},
	{source: "templates/decision/ADR-001.meta.json", target: "knowledge/templates/decision/ADR-001.meta.json"},
	{source: "templates/contract/contract-id.md", target: "knowledge/templates/contract/contract-id.md"},
	{source: "templates/contract/contract-id.meta.json", target: "knowledge/templates/contract/contract-id.meta.json"},
	{source: "templates/task/00-index.md", target: "knowledge/templates/task/00-index.md"},
	{source: "templates/task/00-knowledge-changes.md", target: "knowledge/templates/task/00-knowledge-changes.md"},
	{source: "templates/task/iteration.json", target: "knowledge/templates/task/iteration.json"},
}

func (a *invocation) setup() {
	p := a.discover()
	if p == nil {
		return
	}
	w := a.worktree(p)
	if w == nil {
		return
	}
	defer w.Close()

	result := map[string]any{
		"outcome": "planned", "target_root": p.root, "git_top_level": p.repo.Root(),
		"knowledge_prefix": p.prefix, "head_revision": nil, "warnings": []string{},
		"operations": []operation{}, "next_steps": setupNextSteps,
	}
	a.response.Result = result
	head, err := a.head(p, "")
	if err != nil {
		a.problem(2, "KET_GIT_REV_UNAVAILABLE", "", err)
		return
	}
	result["head_revision"] = optional(head)
	if head == "" {
		result["warnings"] = []string{"The Git worktree has no commit yet; committed knowledge is unavailable."}
	}

	current, configErr := a.loadConfig(w)
	configured := configErr == nil
	if !configured && !errors.Is(configErr, fs.ErrNotExist) {
		result["operations"] = []operation{{Action: "conflict", Path: configFile}}
		a.schemaError(1, "KET_SETUP_CONFLICT", configFile, configErr)
		return
	}
	if configured && a.projectID != "" && a.projectID != current.Project.ID {
		a.problem(1, "KET_SETUP_CONFLICT", configFile, errors.New("existing project ID differs from --project-id"))
		return
	}
	if !configured {
		id := a.projectID
		if id == "" {
			id = strings.ToLower(strings.Join(strings.Fields(filepath.Base(p.repo.Root())), "-"))
		}
		if !idPattern.MatchString(id) {
			a.problem(2, "KET_INPUT_REQUIRED", configFile, errors.New("provide a valid --project-id"))
			return
		}
		current = defaultConfig(id)
	}

	result["detected_layout"] = current.Knowledge
	ops := make([]operation, 0, len(current.Knowledge.directories())+len(current.Knowledge.Entrypoints)+len(setupTemplateFiles)+1)
	for _, dir := range current.Knowledge.directories() {
		ops = append(ops, a.planEntry(w, dir, snapshot.Directory))
	}
	for _, name := range current.Knowledge.Entrypoints {
		op := a.planEntry(w, name, snapshot.File)
		if !configured && name == rootSkill && op.Action == "reuse" {
			if err := checkSetupNavigation(a, w, current.Project.ID); err != nil {
				op.Action = "conflict"
				a.problem(1, "KET_SETUP_CONFLICT", name, err)
			}
		}
		ops = append(ops, op)
	}
	if !configured {
		for _, tpl := range setupTemplateFiles {
			ops = append(ops, a.planEntry(w, tpl.target, snapshot.File))
		}
	}
	configAction := "create"
	if configured {
		configAction = "reuse"
	}
	ops = append(ops, operation{Action: configAction, Path: configFile})
	if configured {
		ops = slices.DeleteFunc(ops, func(op operation) bool { return op.Action == "create" })
	}
	result["operations"] = ops
	a.body = setupPreview(p.root, ops)
	if a.code != 0 {
		return
	}
	if a.dryRun {
		return
	}
	if configured {
		result["outcome"] = "already_configured"
		a.body = fmt.Sprintf("KET is already configured in %s\n", p.root)
		return
	}
	if !a.yes {
		if a.json || !a.terminal {
			a.problem(2, "KET_INPUT_REQUIRED", "", errors.New("setup needs --yes to write, or --dry-run to preview"))
			return
		}
		fmt.Fprint(a.out, a.body, "Create the listed KET files? [y/N] ")
		a.body = ""
		answer, _ := bufio.NewReader(a.in).ReadString('\n')
		if normalized := strings.ToLower(strings.TrimSpace(answer)); normalized != "y" && normalized != "yes" {
			return
		}
	}
	data, err := json.MarshalIndent(current, "", "  ")
	if err == nil {
		err = a.contracts.Validate(v1.Config, data)
	}
	if err != nil {
		a.schemaError(2, "KET_CONFIG_INVALID", configFile, err)
		return
	}
	if err := a.publishSetup(p, w, current, ops, append(data, '\n')); err != nil {
		a.problem(1, "KET_SETUP_CONFLICT", "", err)
		return
	}
	if result["outcome"] == "created" {
		a.body = fmt.Sprintf("Configured KET in %s\n%s\n", p.root, strings.Join(setupNextSteps, "\n"))
	}
}

func checkSetupNavigation(a *invocation, w snapshot.SnapshotReader, projectID string) error {
	actual, err := w.ReadFile(a, rootSkill)
	if err != nil {
		return err
	}
	template, err := setupTemplate(rootSkill, "{{project}}")
	if err != nil {
		return err
	}
	before, after, _ := strings.Cut(string(template), "{{project}}")
	id, hasPrefix := strings.CutPrefix(string(actual.Bytes), before)
	id, hasSuffix := strings.CutSuffix(id, after)
	if hasPrefix && hasSuffix && idPattern.MatchString(id) && id != projectID {
		return fmt.Errorf("generated navigation belongs to project %q; retry setup with that ID", id)
	}
	return nil
}

func (a *invocation) planEntry(w snapshot.SnapshotReader, name string, kind snapshot.Kind) operation {
	entry, err := w.Stat(a, name)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return operation{Action: "create", Path: name}
	case err == nil && entry.Kind == kind:
		return operation{Action: "reuse", Path: name}
	default:
		if err == nil {
			err = fmt.Errorf("expected %s, found %s", kind, entry.Kind)
		}
		a.problem(1, "KET_PATH_UNSAFE", name, err)
		return operation{Action: "conflict", Path: name}
	}
}

func setupPreview(root string, ops []operation) string {
	var b strings.Builder
	fmt.Fprintf(&b, "KET setup in %s\n", root)
	for _, op := range ops {
		fmt.Fprintf(&b, "  %s %s\n", op.Action, op.Path)
	}
	return b.String()
}

func publicationRoot(p *project) (*atomicfs.Directory, error) {
	repo, err := atomicfs.OpenCanonical(p.repo.Root())
	if err != nil {
		return nil, err
	}
	defer repo.Close()
	return repo.Subdirectory(p.prefix, false)
}

func (a *invocation) publishSetup(
	p *project,
	w snapshot.SnapshotReader,
	cfg configuration,
	ops []operation,
	config []byte,
) error {
	root, err := publicationRoot(p)
	if err != nil {
		return err
	}
	defer root.Close()
	for _, op := range ops {
		if op.Action != "create" || op.Path == configFile {
			continue
		}
		if err := a.Err(); err != nil {
			return err
		}
		if slices.Contains(cfg.Knowledge.directories(), op.Path) {
			dir, err := root.Subdirectory(op.Path, true)
			if err != nil {
				return fmt.Errorf("%s: %w", op.Path, err)
			}
			dir.Close()
			continue
		}
		data, err := setupTemplate(op.Path, cfg.Project.ID)
		if err != nil {
			return err
		}
		err = publishEntry(root, op.Path, data)
		if errors.Is(err, fs.ErrExist) {
			actual, readErr := w.ReadFile(a, op.Path)
			if readErr == nil && bytes.Equal(actual.Bytes, data) {
				continue
			}
		}
		if err != nil {
			return fmt.Errorf("%s: %w", op.Path, err)
		}
	}
	if err := a.Err(); err != nil {
		return err
	}
	err = root.PublishFile(configFile, config)
	if errors.Is(err, fs.ErrExist) {
		current, loadErr := a.loadConfig(w)
		if loadErr == nil && current.Project.ID == cfg.Project.ID &&
			slices.Equal(current.Knowledge.directories(), cfg.Knowledge.directories()) &&
			slices.Equal(current.Knowledge.Entrypoints, cfg.Knowledge.Entrypoints) {
			a.response.Result["outcome"] = "already_configured"
			a.body = fmt.Sprintf("KET is already configured in %s\n", p.root)
			return nil
		}
	}
	if err == nil {
		a.response.Result["outcome"] = "created"
	}
	return err
}

func setupTemplate(name, projectID string) ([]byte, error) {
	source := name
	for _, tpl := range setupTemplateFiles {
		if tpl.target == name {
			source = tpl.source
			break
		}
	}
	data, err := skills.Files.ReadFile(source)
	if err != nil {
		return nil, err
	}
	tokens := strings.NewReplacer("{{project}}", projectID, "{{version}}", version)
	return []byte(tokens.Replace(string(data))), nil
}

func publishEntry(root *atomicfs.Directory, name string, data []byte) error {
	parent, err := root.Subdirectory(path.Dir(name), true)
	if err != nil {
		return err
	}
	defer parent.Close()
	return parent.PublishFile(path.Base(name), data)
}
