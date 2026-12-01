package cli

import (
	"errors"
	"fmt"
	"io/fs"
	"strings"
)

func (a *invocation) doctor() {
	result := map[string]any{
		"environment_state": "GIT_UNAVAILABLE", "knowledge_readiness": "EMPTY",
		"governance_status": "UNVERIFIED", "head_revision": nil,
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
	if a.hasKnowledgeCandidate(w, cfg) {
		result["knowledge_readiness"] = "CANDIDATE"
	}
	if rev == "" {
		return
	}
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
	baseline, err := a.loadConfig(tree)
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
	switch {
	case a.hasRecordedKnowledge(tree, baseline):
		result["knowledge_readiness"] = "USABLE"
	case a.hasKnowledgeCandidate(tree, baseline):
		result["knowledge_readiness"] = "CANDIDATE"
		a.review("KET_EVIDENCE_INCOMPLETE", "", "record at least one long-term capability rule with written or oral_recorded provenance")
	default:
		result["knowledge_readiness"] = "EMPTY"
		a.review("KET_EVIDENCE_INCOMPLETE", "", "build initial knowledge with the Knowledge Skill")
	}
}

var errEnoughKnowledge = errors.New("knowledge readiness established")
