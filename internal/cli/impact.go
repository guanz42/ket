package cli

import (
	"cmp"
	"context"
	"encoding/base64"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"slices"
	"strings"
	"time"

	"ket/internal/gitlocal"
	"ket/internal/pathguard"
	"ket/internal/snapshot"
)

const maxImpactEvidenceBytes = 8 << 20

type changeObservation struct {
	Change     string `json:"change"`
	Path       string `json:"path"`
	OldPath    string `json:"old_path,omitempty"`
	Similarity *int   `json:"similarity,omitempty"`
	Source     string `json:"source"`
}

type changedFile struct {
	Path         string              `json:"path"`
	Change       string              `json:"change,omitempty"`
	OldPath      string              `json:"old_path,omitempty"`
	Similarity   *int                `json:"similarity,omitempty"`
	Sources      []string            `json:"sources"`
	Mapped       bool                `json:"mapped"`
	Knowledge    bool                `json:"knowledge,omitempty"`
	Observations []changeObservation `json:"observations"`
}

type ruleMatch struct {
	ID     string `json:"rule_id"`
	Path   string `json:"path"`
	Reason string `json:"reason"`
}

type candidateImpact struct {
	Type  string      `json:"type"`
	ID    string      `json:"id"`
	Rules []ruleMatch `json:"matched_rules"`
}

type impactUnknown struct {
	Reason string `json:"reason"`
	Path   string `json:"path_bytes_base64,omitempty"`
}

type impactAnalysis struct {
	result  map[string]any
	repoID  string
	base    string
	head    string
	paths   []string
	repo    *gitlocal.Repository
	changes []gitlocal.Change
}

func (a *invocation) diffFlags(flags *flag.FlagSet) {
	flags.StringVar(&a.repoID, "repo", "", "")
	flags.StringVar(&a.base, "base", "", "")
	flags.StringVar(&a.compareHead, "head", "", "")
	a.repoPathFlag(flags)
}

func (a *invocation) impact() {
	p := a.discover()
	if p == nil {
		return
	}
	tree, err := a.gitTree(p, a.revision)
	if err != nil {
		if a.revision == "" {
			if unborn, branchErr := p.repo.Unborn(a); branchErr == nil && unborn {
				a.problem(2, "KET_CONFIG_MISSING", configFile, errors.New("commit ket.json before running impact"))
				return
			}
		}
		a.problem(2, "KET_GIT_REV_UNAVAILABLE", "", err)
		return
	}
	cfg, err := a.loadConfig(tree)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		a.problem(2, "KET_CONFIG_MISSING", configFile, errors.New("commit ket.json before running impact"))
		return
	case err != nil:
		a.schemaError(2, "KET_CONFIG_INVALID", configFile, err)
		return
	}
	if a.repoID == "" {
		if len(cfg.Repositories) != 1 {
			a.problem(2, "KET_INPUT_REQUIRED", "", errors.New("select a declared repository with --repo ID"))
			return
		}
		a.repoID = cfg.Repositories[0].ID
	}
	if !a.noTableImpact && !a.validateTableImpactFlags(cfg) {
		return
	}
	analysis, complete := a.analyzeImpact(p, cfg, tree)
	var tableImpact *tableImpactResult
	if complete && !a.noTableImpact {
		if cfg.hasTableSources() {
			tableImpact = a.analyzeTableImpact(p, cfg, tree, analysis)
			if tableImpact != nil {
				analysis.result["table_impact"] = tableImpact
			}
		} else if len(a.repoRevs) > 0 {
			ctx, cancel := context.WithTimeout(a, 60*time.Second)
			defer cancel()
			a.validateExplicitRevs(ctx, p, cfg, nil, map[string]*gitlocal.Repository{analysis.repoID: analysis.repo}, nil)
		}
	}
	a.response.Result = analysis.result
	if analysis.result != nil {
		coverage, complete := analysis.result["mapping_coverage"].(string)
		if !complete {
			coverage = "incomplete"
		}
		var body strings.Builder
		knowledgeCount := 0
		if kf, ok := analysis.result["knowledge_files"].([]string); ok {
			knowledgeCount = len(kf)
		}
		if knowledgeCount > 0 {
			fmt.Fprintf(&body, "%s impact | %d paths (%d knowledge) | mapping %s\n",
				a.repoID, len(analysis.paths)-knowledgeCount, knowledgeCount, coverage)
		} else {
			fmt.Fprintf(&body, "%s impact | %d paths | mapping %s\n",
				a.repoID, len(analysis.paths), coverage)
		}
		for _, item := range analysis.result["candidate_impacts"].([]candidateImpact) {
			fmt.Fprintf(&body, "%s\t%s\n", item.Type, item.ID)
		}
		if unmapped, ok := analysis.result["unmapped_files"].([]string); ok && len(unmapped) > 0 {
			const maxUnmappedDisplay = 10
			fmt.Fprintf(&body, "Unmapped files (%d):\n", len(unmapped))
			for i, p := range unmapped {
				if i >= maxUnmappedDisplay {
					fmt.Fprintf(&body, "  - ... and %d more (run with --json for full list)\n", len(unmapped)-maxUnmappedDisplay)
					break
				}
				fmt.Fprintf(&body, "  - %s\n", p)
			}
		}
		if tableText := formatTableImpactText(tableImpact); tableText != "" {
			body.WriteString(tableText)
		}
		unmappedCount := 0
		if unmapped, ok := analysis.result["unmapped_files"].([]string); ok {
			unmappedCount = len(unmapped)
		}
		unknownTableCount := 0
		if tableImpact != nil {
			unknownTableCount = len(tableImpact.UnknownTables)
		}
		if unmappedCount > 0 || unknownTableCount > 0 {
			body.WriteString("Next steps:\n")
			if unmappedCount > 0 {
				body.WriteString("  - Review unmapped files and add missing impact_rules in ket.json if they affect managed capabilities\n")
			}
			if unknownTableCount > 0 {
				body.WriteString("  - Inspect unknown table references directly in baseline SQL/migrations\n")
			}
		}
		a.body = body.String()
	}
}

func (a *invocation) analyzeImpact(
	p *project,
	cfg configuration,
	tree *snapshot.GitTreeReader,
) (impactAnalysis, bool) {
	r := a.resolver(p, cfg)
	if !r.checkOverrides() {
		return impactAnalysis{}, false
	}
	entry, ok := cfg.repository(a.repoID)
	if !ok {
		a.problem(1, "KET_REPOSITORY_UNKNOWN", configFile, fmt.Errorf("undeclared repository %q", a.repoID))
		return impactAnalysis{}, false
	}
	repo, source, err := r.locate(entry)
	if err != nil || repo == nil {
		message := fmt.Sprintf("repository %q needs a valid local worktree. Use ket repo bind or --repo-path", entry.ID)
		if err != nil {
			message += fmt.Sprintf(" (%s: %v)", source, err)
		}
		a.problem(2, "KET_REPOSITORY_MAPPING_REQUIRED", configFile, errors.New(message))
		return impactAnalysis{}, false
	}
	ctx, cancel := context.WithTimeout(a, 60*time.Second)
	defer cancel()
	base, head, ok := a.codeEndpoints(ctx, repo)
	if !ok {
		return impactAnalysis{}, false
	}

	rulesSource := "head"
	if a.revision != "" || a.governanceRev != "" {
		rulesSource = "explicit"
	}
	baseSource := "explicit"
	if a.base == "" {
		baseSource = "head"
	}
	result := map[string]any{
		"repository_id": entry.ID, "repository_source": source, "git_version": repo.Version,
		"compare_mode": "commits", "snapshot_consistency": "fixed_git_commits",
		"rules_revision": tree.Identity().Revision, "rules_revision_source": rulesSource,
		"requested_revision": optional(a.revision), "resolved_revision": tree.Identity().Revision,
		"revision_source": rulesSource, "base_revision": base, "head_revision": head,
		"base_requested_revision": optional(a.base), "base_revision_source": baseSource,
		"head_requested_revision": optional(a.compareHead),
		"impact_assessment": "UNDETERMINED", "mapping_coverage": nil,
		"changed_files": []changedFile{}, "candidate_impacts": []candidateImpact{},
		"knowledge_files": []string{}, "unmapped_files": []string{}, "unknowns": []impactUnknown{},
	}
	if a.governanceRev != "" {
		result["requested_revision"] = a.governanceRev
	}
	if a.scanWorktree {
		result["compare_mode"], result["snapshot_consistency"] = "worktree", "best_effort"
		result["head_revision"], result["worktree_head_revision"] = nil, head
		result["ignored_policy"] = "exclude"
	}

	changes, diffErr := repo.Changes(ctx, base, head, a.scanWorktree)
	analysis := impactAnalysis{result: result, repoID: entry.ID, base: base, head: head, repo: repo, changes: changes}
	complete := a.mapChanges(&analysis, tree.Identity().Prefix, entry, cfg, changes)
	if diffErr != nil {
		a.problem(2, "KET_IMPACT_INCOMPLETE", "", fmt.Errorf("repository %q: %w", entry.ID, diffErr))
		unknown := result["unknowns"].([]impactUnknown)
		result["unknowns"] = append(unknown, impactUnknown{Reason: "diff_incomplete"})
	}
	if diffErr != nil || !complete {
		result["mapping_coverage"] = nil
		return analysis, false
	}
	return analysis, true
}

func (a *invocation) codeEndpoints(ctx context.Context, repo *gitlocal.Repository) (string, string, bool) {
	resolve := repo.ResolveCode
	if a.governanceRev != "" {
		resolve = func(ctx context.Context, value string) (string, error) {
			id, _, err := repo.Resolve(ctx, value)
			return id, err
		}
	}
	baseRef := a.base
	if baseRef == "" && a.scanWorktree {
		baseRef = "HEAD"
	}
	base, baseErr := resolve(ctx, baseRef)
	head, headErr := resolve(ctx, a.compareHead)
	if baseErr != nil {
		a.problem(2, "KET_GIT_REV_UNAVAILABLE", "", fmt.Errorf("code base for %q: %w", a.repoID, baseErr))
	}
	if headErr != nil {
		a.problem(2, "KET_GIT_REV_UNAVAILABLE", "", fmt.Errorf("code head for %q: %w", a.repoID, headErr))
	}
	return base, head, baseErr == nil && headErr == nil
}

func (a *invocation) mapChanges(analysis *impactAnalysis, knowledgePrefix string, entry repository, cfg configuration, changes []gitlocal.Change) bool {
	files := map[string]*changedFile{}
	mapped := map[string]bool{}
	submodules := map[string]bool{}
	invalid := map[string]bool{}
	for _, change := range changes {
		for _, name := range changePaths(change) {
			if name == "." || !pathguard.Valid(name) {
				invalid[name] = true
				continue
			}
			mapped[name] = false
			if change.Gitlink {
				submodules[name] = true
			}
		}
		if invalid[change.Path] || invalid[change.OldPath] {
			continue
		}
		file, exists := files[change.Path]
		if !exists {
			file = &changedFile{Path: change.Path, Sources: []string{}, Observations: []changeObservation{}}
			files[change.Path] = file
		}
		obs := changeObservation{Change: change.Kind, Path: change.Path, OldPath: change.OldPath, Source: change.Source}
		if change.Kind == "R" {
			obs.Similarity = &change.Similarity
		}
		if !slices.ContainsFunc(file.Observations, func(other changeObservation) bool {
			return sameChange(obs, other) && obs.Source == other.Source
		}) {
			file.Observations = append(file.Observations, obs)
		}
		if !slices.Contains(file.Sources, change.Source) {
			file.Sources = append(file.Sources, change.Source)
		}
	}
	result := analysis.result
	analysis.paths = sortedKeys(mapped)
	candidates, err := matchImpacts(a.repoID, cfg.ImpactRules, analysis.paths, mapped)
	if err != nil {
		a.problem(2, "KET_IMPACT_INCOMPLETE", "", err)
		result["unknowns"] = []impactUnknown{{Reason: "mapping_limit"}}
		return false
	}
	result["candidate_impacts"] = candidates
	knowledgeFiles := []string{}
	knowledge := map[string]bool{}
	unmapped := []string{}
	for _, name := range analysis.paths {
		if !mapped[name] {
			if isManagedKnowledgePath(knowledgePrefix, entry, cfg, name) {
				knowledge[name] = true
				knowledgeFiles = append(knowledgeFiles, name)
			} else {
				unmapped = append(unmapped, name)
				a.review("KET_IMPACT_UNMAPPED", name, "the changed path has no knowledge mapping")
			}
		}
		if submodules[name] {
			a.review("KET_IMPACT_SUBMODULE", name, "Gitlink change covers only the parent repository path")
		}
	}
	result["knowledge_files"] = knowledgeFiles
	result["unmapped_files"] = unmapped
	codePaths := len(analysis.paths) - len(knowledgeFiles)
	result["mapping_coverage"] = mappingCoverage(codePaths, len(unmapped))
	result["changed_files"] = finalizeChanges(files, mapped, knowledge)
	if len(invalid) == 0 {
		return true
	}
	unknown := make([]impactUnknown, 0, len(invalid))
	for _, name := range sortedKeys(invalid) {
		unknown = append(unknown, impactUnknown{
			Reason: "unsupported_path", Path: base64.StdEncoding.EncodeToString([]byte(name)),
		})
	}
	result["unknowns"] = unknown
	a.problem(2, "KET_IMPACT_PATH_ENCODING", "", errors.New("Git returned paths outside the supported UTF-8 path syntax"))
	return false
}

func changePaths(change gitlocal.Change) []string {
	if change.Kind == "R" {
		return []string{change.OldPath, change.Path}
	}
	return []string{change.Path}
}

func sameChange(a, b changeObservation) bool {
	if a.Change != b.Change || a.OldPath != b.OldPath {
		return false
	}
	return a.Similarity == b.Similarity || a.Similarity != nil && b.Similarity != nil && *a.Similarity == *b.Similarity
}

func isManagedKnowledgePath(prefix string, entry repository, cfg configuration, name string) bool {
	if entry.Location != "self" {
		return false
	}
	rel := name
	if prefix != "" && prefix != "." {
		if !inside(name, prefix) {
			return false
		}
		rel = strings.TrimPrefix(name, prefix+"/")
	}
	if rel == configFile {
		return false
	}
	for _, dir := range cfg.Knowledge.directories() {
		if inside(rel, dir) {
			return true
		}
	}
	if slices.Contains(cfg.Knowledge.Entrypoints, rel) {
		return true
	}
	return inside(rel, templatesDir)
}

func finalizeChanges(files map[string]*changedFile, mapped, knowledge map[string]bool) []changedFile {
	result := make([]changedFile, 0, len(files))
	for _, name := range sortedKeys(files) {
		file := files[name]
		file.Mapped = mapped[name]
		file.Knowledge = knowledge[name]
		first := file.Observations[0]
		uniform := true
		for _, obs := range file.Observations {
			if obs.OldPath != "" {
				if !mapped[obs.OldPath] {
					file.Mapped = false
				}
				if !knowledge[obs.OldPath] {
					file.Knowledge = false
				}
			}
			uniform = uniform && sameChange(first, obs)
		}
		if uniform {
			file.Change, file.OldPath, file.Similarity = first.Change, first.OldPath, first.Similarity
		}
		result = append(result, *file)
	}
	return result
}

func mappingCoverage(total, unmapped int) string {
	switch {
	case total == 0:
		return "NO_CHANGES"
	case unmapped == 0:
		return "FULL"
	case unmapped == total:
		return "NONE"
	default:
		return "PARTIAL"
	}
}

func matchImpacts(
	repo string,
	rules []impactRule,
	paths []string,
	mapped map[string]bool,
) ([]candidateImpact, error) {
	type key struct{ kind, id string }
	matches := map[key][]ruleMatch{}
	var checks, references, evidenceBytes int
	for _, rule := range rules {
		if rule.Repository != repo {
			continue
		}
		labels := len(rule.Capabilities) + len(rule.Contracts)
		labelBytes := 0
		for _, id := range rule.Capabilities {
			labelBytes += len(id)
		}
		for _, id := range rule.Contracts {
			labelBytes += len(id)
		}
		for _, name := range paths {
			checks++
			if checks > 1000000 {
				return nil, errors.New("impact rule matching exceeded the comparison limit")
			}
			if !globMatches(rule.Glob, name) {
				continue
			}
			references += labels
			if references > 50000 {
				return nil, errors.New("impact rule matching exceeded the candidate limit")
			}
			// Each label repeats the rule evidence in the JSON response.
			matchBytes := len(rule.ID) + len(rule.Reason) + len(name)
			if labelBytes > maxImpactEvidenceBytes-evidenceBytes ||
				matchBytes > (maxImpactEvidenceBytes-evidenceBytes-labelBytes)/labels {
				return nil, errors.New("impact rule matching exceeded the evidence size limit")
			}
			evidenceBytes += labelBytes + matchBytes*labels
			mapped[name] = true
			match := ruleMatch{ID: rule.ID, Path: name, Reason: rule.Reason}
			for _, id := range rule.Capabilities {
				k := key{kind: "capability", id: id}
				matches[k] = append(matches[k], match)
			}
			for _, id := range rule.Contracts {
				k := key{kind: "contract", id: id}
				matches[k] = append(matches[k], match)
			}
		}
	}
	result := make([]candidateImpact, 0, len(matches))
	for k, rules := range matches {
		slices.SortFunc(rules, func(a, b ruleMatch) int {
			return cmp.Or(strings.Compare(a.ID, b.ID), strings.Compare(a.Path, b.Path))
		})
		result = append(result, candidateImpact{Type: k.kind, ID: k.id, Rules: rules})
	}
	slices.SortFunc(result, func(a, b candidateImpact) int {
		return cmp.Or(strings.Compare(a.Type, b.Type), strings.Compare(a.ID, b.ID))
	})
	return result, nil
}
