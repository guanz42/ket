package cli

import (
	"errors"
	"fmt"
	"io/fs"
	"path"
	"strings"

	"ket/internal/snapshot"
)

func (a *invocation) doctor() {
	result := map[string]any{
		"environment_state": "GIT_UNAVAILABLE", "knowledge_readiness": "EMPTY",
		"governance_status": "UNVERIFIED", "head_revision": nil, "public_revision": nil,
		"repository_mappings": []map[string]string{}, "next_steps": []string{},
	}
	a.response.Result = result
	defer func() {
		a.body = fmt.Sprintf("KET %s | knowledge %s | governance UNVERIFIED\n%s\n",
			result["environment_state"],
			result["knowledge_readiness"],
			strings.Join(result["next_steps"].([]string), "\n"),
		)
	}()
	p := a.discover()
	if p == nil {
		result["next_steps"] = []string{"Run inside a Git worktree or select its knowledge directory with --root"}
		return
	}
	result["target_root"], result["git_top_level"], result["knowledge_prefix"] = p.root, p.repo.Root(), p.prefix
	result["git_version"], result["object_format"] = p.repo.Version, p.repo.Format
	w := a.worktree(p)
	if w == nil {
		return
	}
	defer w.Close()

	cfg, cfgErr := a.loadConfig(w)
	switch {
	case errors.Is(cfgErr, fs.ErrNotExist):
		result["environment_state"] = "NOT_INITIALIZED"
		result["next_steps"] = []string{"Run ket setup"}
		a.review("KET_CONFIG_MISSING", configFile, "no KET configuration in the worktree")
	case cfgErr != nil:
		result["environment_state"] = "CONFIG_CONFLICT"
		result["next_steps"] = []string{"Fix ket.json and run ket validate"}
		a.schemaError(2, "KET_CONFIG_INVALID", configFile, cfgErr)
	default:
		start := a.code
		a.checkDirectories(w, cfg.Knowledge)
		for _, name := range cfg.Knowledge.Entrypoints {
			a.checkFile(w, name, "KET_ENTRY_MISSING")
		}
		if a.code > start {
			result["environment_state"] = "CONFIG_CONFLICT"
			result["next_steps"] = []string{"Restore the configured directory types and required entrypoints, then run ket validate"}
			a.code = 2
		} else {
			result["environment_state"] = "CONFIG_WORKTREE_ONLY"
			result["next_steps"] = []string{"Run ket validate and review and commit the configuration"}
		}
	}

	branch, branchErr := p.repo.Branch(a)
	if branchErr != nil {
		a.problem(2, "KET_GIT_REV_UNAVAILABLE", "", branchErr)
	}
	result["branch"] = optional(branch)
	dirty, err := p.repo.WorktreeStatus(a)
	if err != nil {
		a.problem(2, "KET_GIT_STATUS_UNAVAILABLE", "", err)
		result["worktree_dirty"] = nil
	} else {
		result["worktree_dirty"] = len(dirty) != 0
	}
	gitError := err != nil || branchErr != nil
	rev, err := a.head(p, "")
	if err != nil {
		a.problem(2, "KET_GIT_REV_UNAVAILABLE", "", err)
		gitError = true
	}
	if gitError && result["environment_state"] != "CONFIG_CONFLICT" {
		result["environment_state"] = "GIT_UNAVAILABLE"
		result["next_steps"] = []string{"Resolve the Git diagnostic and rerun ket doctor"}
	}
	result["head_revision"] = optional(rev)
	if cfgErr != nil {
		return
	}
	r := a.resolver(p, cfg)
	if !r.checkOverrides() {
		return
	}
	mappings, missing := r.mappings()
	result["repository_mappings"] = mappings
	if len(cfg.ImpactRules) == 0 {
		a.review("KET_IMPACT_UNMAPPED", configFile, "the project has no impact mappings")
	}
	if a.hasCandidate(w, cfg) {
		result["knowledge_readiness"] = "CANDIDATE"
	}
	if rev == "" {
		return
	}
	s := newContextSelection(a, p)
	s.pinned = rev
	tree, err := a.gitTree(p, rev)
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			a.problem(2, "KET_GIT_REV_UNAVAILABLE", "", err)
			if result["environment_state"] != "CONFIG_CONFLICT" {
				result["environment_state"] = "GIT_UNAVAILABLE"
			}
		}
		return
	}
	baseline, err := s.config(tree)
	if err != nil {
		a.review("KET_CONFIG_BASELINE_UNAVAILABLE", configFile, fmt.Sprintf("HEAD has no usable KET configuration: %v", err))
		return
	}
	if baseline.Project.ID != cfg.Project.ID {
		result["environment_state"] = "CONFIG_CONFLICT"
		result["next_steps"] = []string{"Resolve the project ID mismatch and rerun ket validate"}
		a.problem(2, "KET_CONFIG_INVALID", configFile, errors.New("worktree and HEAD project IDs differ"))
		return
	}
	probe := &invocation{Context: a.Context}
	probe.checkDirectories(tree, baseline.Knowledge)
	for _, name := range baseline.Knowledge.Entrypoints {
		probe.checkFile(tree, name, "KET_ENTRY_MISSING")
	}
	for _, d := range probe.response.Diagnostics {
		a.review("KET_CONFIG_BASELINE_UNAVAILABLE", d.File, d.Message)
	}
	if probe.code != 0 {
		return
	}
	if result["environment_state"] == "CONFIG_WORKTREE_ONLY" {
		result["environment_state"] = "READY"
		result["next_steps"] = []string{"Run ket validate or ket context --task SLUG --format markdown"}
		if missing {
			result["environment_state"] = "NEEDS_MAPPING"
			result["next_steps"] = []string{"Use ket repo bind ID ABS_PATH or pass --repo-path ID=ABS_PATH"}
		}
	}
	s.fixed = &contextSource{reader: tree, cfg: baseline}
	if baseline.Policy.PublicRef == nil {
		switch {
		case a.usableV2Knowledge(tree, baseline):
			result["knowledge_readiness"] = "USABLE"
		case a.hasV2Candidate(tree, baseline):
			result["knowledge_readiness"] = "CANDIDATE"
			a.review("KET_EVIDENCE_INCOMPLETE", "", "record at least one long-term capability rule with written or oral_recorded provenance")
		default:
			result["knowledge_readiness"] = "EMPTY"
			a.review("KET_EVIDENCE_INCOMPLETE", "", "build initial knowledge with the Knowledge Skill")
		}
		return
	}
	if result["knowledge_readiness"] == "EMPTY" && a.hasCandidate(tree, baseline) {
		result["knowledge_readiness"] = "CANDIDATE"
	}
	if result["knowledge_readiness"] == "EMPTY" {
		a.review("KET_EVIDENCE_INCOMPLETE", "", "build initial knowledge with the Knowledge Skill")
		return
	}
	if s.openAnchor() && s.anchor != nil && s.usableKnowledge() {
		result["knowledge_readiness"] = "USABLE"
	}
	result["public_revision"] = optional(s.anchorID)
	if s.omittedCount > 0 {
		a.review("KET_CONTEXT_LIMIT", "", "knowledge readiness scan reached its resource limit")
	}
}

var errEnoughKnowledge = errors.New("knowledge readiness established")

func (a *invocation) hasCandidate(r snapshot.SnapshotReader, cfg configuration) bool {
	err := r.Walk(a, cfg.Knowledge.References, func(e snapshot.Entry) error {
		if e.Kind == snapshot.File && safeDocument(e.Path) && !cfg.historical(e.Path) {
			return errEnoughKnowledge
		}
		return nil
	})
	if err != nil && !errors.Is(err, errEnoughKnowledge) && !errors.Is(err, fs.ErrNotExist) {
		a.readProblem(cfg.Knowledge.References, err)
	}
	return errors.Is(err, errEnoughKnowledge)
}

func (s *contextSelection) usableKnowledge() bool {
	r, cfg := s.fixed.reader, s.fixed.cfg
	root := cfg.Knowledge.References
	err := r.Walk(s, root, func(e snapshot.Entry) error {
		rel := strings.TrimPrefix(e.Path, root+"/")
		cap, base, _ := strings.Cut(rel, "/")
		if base != "index.md" || !idPattern.MatchString(cap) || !s.matchesAnchor(e.Path) {
			return nil
		}
		index, err := s.read(r, e.Path)
		if err != nil || !validText(index.Bytes) {
			return nil
		}
		for _, link := range markdownLinks(e.Path, index.Bytes) {
			if link.Err != nil || !inside(link.Path, root) || !safeDocument(link.Path) || path.Base(link.Path) == "index.md" {
				continue
			}
			if s.matchesAnchor(link.Path) && s.matchesIndexes(link.Path) {
				data, err := s.read(r, link.Path)
				if err == nil && validText(data.Bytes) && strings.TrimSpace(string(data.Bytes)) != "" {
					return errEnoughKnowledge
				}
			}
		}
		return nil
	})
	if err != nil && !errors.Is(err, errEnoughKnowledge) && !errors.Is(err, fs.ErrNotExist) {
		s.readProblem(root, err)
	}
	return errors.Is(err, errEnoughKnowledge)
}
