package cli

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"slices"
	"strings"
	"time"

	"ket/internal/gitlocal"
	"ket/internal/pathguard"
	"ket/internal/snapshot"
)

const (
	staleObjectTypeRule     = "capability_rule"
	staleObjectTypeContract = "data_contract"

	staleVerdictCandidate = "STALE_CANDIDATE"
	staleVerdictNoChange  = "NO_MAPPED_CHANGE"
	staleVerdictUnknown   = "UNKNOWN"

	maxStaleSamplePaths = 10
	maxStaleMatchChecks = 1_000_000
)

type staleRepository struct {
	RepositoryID      string  `json:"repository_id"`
	Source            string  `json:"source"`
	TargetRevision    *string `json:"target_revision"`
	RequestedRevision *string `json:"requested_revision,omitempty"`
	Available         bool    `json:"available"`
	Reason            string  `json:"reason,omitempty"`
}

type staleObject struct {
	Type        string            `json:"type"`
	ID          string            `json:"id"`
	Path        string            `json:"path"`
	Comparisons []staleComparison `json:"comparisons"`
}

type staleComparison struct {
	RepositoryID     string   `json:"repository_id"`
	VerifiedRevision string   `json:"verified_revision"`
	TargetRevision   *string  `json:"target_revision"`
	Verdict          string   `json:"verdict"`
	MatchedFiles     *int     `json:"matched_files"`
	SamplePaths      []string `json:"sample_paths"`
	Reason           string   `json:"reason,omitempty"`
}

type staleCheckpoint struct {
	RepositoryID string
	Revision     string
}

type staleCandidateObject struct {
	Type        string
	ID          string
	Path        string
	MetaPath    string
	Checkpoints []staleCheckpoint
}

type staleOptions struct {
	capabilities      []string
	contracts         []string
	defaultAll        bool // true for `ket stale` (when no filters), false for PR mode (only explicit sets)
	pinnedRepos       map[string]*gitlocal.Repository
	pinnedRevs        map[string]string
	explicitRevs      map[string]bool
	resolveUnusedRevs bool // true for `ket stale` so explicit invalid --rev always exits 2
	emitUnknownReview bool
	emitRepoDiag      bool
}

type staleEvaluation struct {
	KnowledgeRevision string
	StalenessEnabled  bool
	Repositories      []staleRepository
	Objects           []staleObject
	StaleCandidates   []staleObject
}

type resolvedStaleRepo struct {
	repo    *gitlocal.Repository
	summary staleRepository
}

type staleDiffKey struct {
	repoID      string
	verifiedRev string
	targetRev   string
}

type staleDiffOutcome struct {
	paths          []string
	hasInvalidPath bool
	reason         string
}

func (a *invocation) stale() {
	p := a.discover()
	if p == nil {
		return
	}
	tree, err := a.gitTree(p, a.revision)
	if err != nil {
		if a.revision == "" {
			if unborn, branchErr := p.repo.Unborn(a); branchErr == nil && unborn {
				a.problem(2, "KET_CONFIG_MISSING", configFile, errors.New("commit ket.json before running stale"))
				return
			}
		}
		a.problem(2, "KET_GIT_REV_UNAVAILABLE", "", err)
		return
	}
	cfg, err := a.loadConfig(tree)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		a.problem(2, "KET_CONFIG_MISSING", configFile, errors.New("commit ket.json before running stale"))
		return
	case err != nil:
		a.schemaError(2, "KET_CONFIG_INVALID", configFile, err)
		return
	}

	res := a.resolver(p, cfg)
	if !res.checkOverrides() {
		return
	}
	for _, id := range sortedKeys(a.repoRevs) {
		if _, ok := cfg.repository(id); !ok {
			a.problem(1, "KET_REPOSITORY_UNKNOWN", configFile, fmt.Errorf("undeclared repository %q", id))
			return
		}
	}

	rules := a.loadCapabilityRules(tree, cfg, a.readFile)
	contracts, _ := a.loadContracts(tree, cfg)

	explicitRevs := make(map[string]bool, len(a.repoRevs))
	pinnedRevs := make(map[string]string, len(a.repoRevs))
	for id, rev := range a.repoRevs {
		explicitRevs[id] = true
		pinnedRevs[id] = rev
	}

	eval := a.evaluateStaleness(p, cfg, tree, rules, contracts, staleOptions{
		capabilities:      a.staleCapabilities,
		contracts:         a.staleContracts,
		defaultAll:        true,
		pinnedRevs:        pinnedRevs,
		explicitRevs:      explicitRevs,
		resolveUnusedRevs: true,
		emitUnknownReview: true,
		emitRepoDiag:      true,
	})

	a.response.Result = map[string]any{
		"knowledge_revision": eval.KnowledgeRevision,
		"staleness_enabled":  eval.StalenessEnabled,
		"repositories":       eval.Repositories,
		"objects":            eval.Objects,
	}
	explicitFilter := len(a.staleCapabilities) > 0 || len(a.staleContracts) > 0
	a.body = formatStaleText(eval, explicitFilter)
}

func (a *invocation) evaluateStaleness(
	p *project,
	cfg configuration,
	tree *snapshot.GitTreeReader,
	rules []capabilityRule,
	contracts []dataContract,
	opts staleOptions,
) staleEvaluation {
	eval := staleEvaluation{
		KnowledgeRevision: tree.Identity().Revision,
		StalenessEnabled:  cfg.stalenessEnabled(),
		Repositories:      []staleRepository{},
		Objects:           []staleObject{},
		StaleCandidates:   []staleObject{},
	}

	explicitFilter := len(opts.capabilities) > 0 || len(opts.contracts) > 0
	candidates := []staleCandidateObject{}

	if explicitFilter || (opts.defaultAll && eval.StalenessEnabled) {
		capSet := make(map[string]bool, len(opts.capabilities))
		for _, id := range opts.capabilities {
			capSet[id] = true
		}
		contractSet := make(map[string]bool, len(opts.contracts))
		for _, id := range opts.contracts {
			contractSet[id] = true
		}

		for _, rule := range rules {
			if len(rule.VerifiedAgainst) == 0 {
				continue
			}
			if explicitFilter && !capSet[rule.Capability] {
				continue
			}
			cps := make([]staleCheckpoint, 0, len(rule.VerifiedAgainst))
			for _, va := range rule.VerifiedAgainst {
				cps = append(cps, staleCheckpoint{RepositoryID: va.RepositoryID, Revision: va.Revision})
			}
			candidates = append(candidates, staleCandidateObject{
				Type:        staleObjectTypeRule,
				ID:          rule.Capability,
				Path:        rule.Path,
				MetaPath:    rule.Metadata,
				Checkpoints: normalizeCheckpoints(cps),
			})
		}

		for _, contract := range contracts {
			if len(contract.VerifiedAgainst) == 0 {
				continue
			}
			if explicitFilter && !contractSet[contract.ID] {
				continue
			}
			cps := make([]staleCheckpoint, 0, len(contract.VerifiedAgainst))
			for _, va := range contract.VerifiedAgainst {
				cps = append(cps, staleCheckpoint{RepositoryID: va.RepositoryID, Revision: va.Revision})
			}
			candidates = append(candidates, staleCandidateObject{
				Type:        staleObjectTypeContract,
				ID:          contract.ID,
				Path:        contract.Path,
				MetaPath:    contract.Metadata,
				Checkpoints: normalizeCheckpoints(cps),
			})
		}
	}

	slices.SortFunc(candidates, func(x, y staleCandidateObject) int {
		return cmp.Or(
			strings.Compare(x.ID, y.ID),
			strings.Compare(x.Type, y.Type),
			strings.Compare(x.Path, y.Path),
		)
	})

	// Collect all repositories that must be resolved.
	repoIDSet := map[string]bool{}
	for _, cand := range candidates {
		for _, cp := range cand.Checkpoints {
			repoIDSet[cp.RepositoryID] = true
		}
	}
	if opts.resolveUnusedRevs {
		for id := range opts.explicitRevs {
			repoIDSet[id] = true
		}
	}

	if len(repoIDSet) == 0 {
		return eval
	}

	ctx, cancel := context.WithTimeout(a, 2*time.Minute)
	defer cancel()

	res := a.resolver(p, cfg)
	repoStates := make(map[string]resolvedStaleRepo, len(repoIDSet))
	for _, repoID := range sortedKeys(repoIDSet) {
		st := a.resolveStaleRepository(ctx, cfg, res, repoID, opts)
		repoStates[repoID] = st
		eval.Repositories = append(eval.Repositories, st.summary)
	}

	diffCache := map[staleDiffKey]staleDiffOutcome{}
	selfRevCache := map[string]struct {
		rev    string
		reason string
	}{}

	for _, cand := range candidates {
		obj := staleObject{
			Type:        cand.Type,
			ID:          cand.ID,
			Path:        cand.Path,
			Comparisons: make([]staleComparison, 0, len(cand.Checkpoints)),
		}
		hasCandidate := false

		for _, cp := range cand.Checkpoints {
			st := repoStates[cp.RepositoryID]
			comp := a.compareStaleCheckpoint(ctx, tree.Identity().Prefix, cfg, eval.KnowledgeRevision, cand, cp, st, diffCache, selfRevCache, opts)
			if comp.Verdict == staleVerdictCandidate {
				hasCandidate = true
			}
			obj.Comparisons = append(obj.Comparisons, comp)
		}

		eval.Objects = append(eval.Objects, obj)
		if hasCandidate {
			eval.StaleCandidates = append(eval.StaleCandidates, obj)
		}
	}

	return eval
}

func normalizeCheckpoints(cps []staleCheckpoint) []staleCheckpoint {
	slices.SortFunc(cps, func(x, y staleCheckpoint) int {
		return cmp.Or(strings.Compare(x.RepositoryID, y.RepositoryID), strings.Compare(x.Revision, y.Revision))
	})
	return slices.Compact(cps)
}

func (a *invocation) resolveStaleRepository(
	ctx context.Context,
	cfg configuration,
	res *resolver,
	repoID string,
	opts staleOptions,
) resolvedStaleRepo {
	reqRev := opts.pinnedRevs[repoID]
	isExplicitRev := opts.explicitRevs[repoID]
	var requested *string
	if isExplicitRev {
		requested = optional(reqRev)
	}
	state := resolvedStaleRepo{
		summary: staleRepository{
			RepositoryID:      repoID,
			RequestedRevision: requested,
		},
	}

	decl, ok := cfg.repository(repoID)
	if !ok {
		state.summary.Source = "unknown"
		state.summary.Reason = "unknown_repository"
		return state
	}

	var repo *gitlocal.Repository
	var source string
	var locErr error
	if pinned, hasPinned := opts.pinnedRepos[repoID]; hasPinned && pinned != nil {
		repo = pinned
		source = "pinned"
	} else {
		repo, source, locErr = res.locate(decl)
	}
	state.summary.Source = source

	if locErr != nil {
		state.summary.Reason = "mapping_invalid"
		if source == "override" || isExplicitRev {
			a.problem(2, "KET_REPOSITORY_MAPPING_INVALID", configFile,
				fmt.Errorf("repository %q (%s): %v", decl.ID, source, locErr))
		} else if opts.emitRepoDiag {
			a.review("KET_REPOSITORY_MAPPING_INVALID", configFile,
				fmt.Sprintf("repository %q (%s): %v", decl.ID, source, locErr))
		}
		return state
	}
	if repo == nil {
		state.summary.Reason = "unbound"
		if isExplicitRev {
			a.problem(2, "KET_REPOSITORY_MAPPING_REQUIRED", configFile,
				fmt.Errorf("repository %q requires local binding for --rev %s", decl.ID, reqRev))
		} else if opts.emitRepoDiag {
			a.review("KET_REPOSITORY_MAPPING_REQUIRED", configFile,
				fmt.Sprintf("repository %q needs ket repo bind or --repo-path", decl.ID))
		}
		return state
	}

	commitOID, _, revErr := repo.Resolve(ctx, reqRev)
	if revErr != nil {
		state.summary.Reason = "revision_unavailable"
		if isExplicitRev {
			a.problem(2, "KET_GIT_REV_UNAVAILABLE", "",
				fmt.Errorf("repository %q revision %q: %w", decl.ID, reqRev, revErr))
		} else if opts.emitRepoDiag {
			a.review("KET_GIT_REV_UNAVAILABLE", configFile,
				fmt.Sprintf("repository %q target revision unavailable: %v", decl.ID, revErr))
		}
		return state
	}

	state.repo = repo
	state.summary.TargetRevision = &commitOID
	state.summary.Available = true
	return state
}

func (a *invocation) compareStaleCheckpoint(
	ctx context.Context,
	knowledgePrefix string,
	cfg configuration,
	knowledgeRev string,
	obj staleCandidateObject,
	cp staleCheckpoint,
	st resolvedStaleRepo,
	diffCache map[staleDiffKey]staleDiffOutcome,
	selfRevCache map[string]struct {
		rev    string
		reason string
	},
	opts staleOptions,
) staleComparison {
	comp := staleComparison{
		RepositoryID:     cp.RepositoryID,
		VerifiedRevision: cp.Revision,
		SamplePaths:      []string{},
	}

	if !st.summary.Available || st.repo == nil || st.summary.TargetRevision == nil {
		comp.Verdict = staleVerdictUnknown
		comp.Reason = st.summary.Reason
		if comp.Reason == "" {
			comp.Reason = "repository_unavailable"
		}
		if opts.emitUnknownReview {
			a.review("KET_STALE_UNKNOWN", obj.Path,
				fmt.Sprintf("%s %q cannot be checked against %q (%s)", obj.Type, obj.ID, cp.RepositoryID, comp.Reason))
		}
		return comp
	}

	targetRev := *st.summary.TargetRevision
	comp.TargetRevision = &targetRev

	verifiedRev := cp.Revision
	if verifiedRev == "" {
		decl, ok := cfg.repository(cp.RepositoryID)
		if !ok || decl.Location != "self" {
			comp.Verdict = staleVerdictUnknown
			comp.Reason = "verified_revision_missing"
			if opts.emitUnknownReview {
				a.review("KET_STALE_UNKNOWN", obj.Path,
					fmt.Sprintf("%s %q is missing verified_against revision for %q (%s)", obj.Type, obj.ID, cp.RepositoryID, comp.Reason))
			}
			return comp
		}
		repoMetaPath := obj.MetaPath
		if knowledgePrefix != "" && knowledgePrefix != "." {
			repoMetaPath = path.Join(knowledgePrefix, obj.MetaPath)
		}
		resolved, cached := selfRevCache[repoMetaPath]
		if !cached {
			oid, err := st.repo.LastCommitForPath(ctx, knowledgeRev, repoMetaPath)
			if err != nil {
				if errors.Is(err, gitlocal.ErrShallowHistory) {
					resolved.reason = "shallow_history"
				} else {
					resolved.reason = "verified_revision_unavailable"
				}
			} else {
				resolved.rev = oid
			}
			selfRevCache[repoMetaPath] = resolved
		}
		if resolved.reason != "" {
			comp.Verdict = staleVerdictUnknown
			comp.Reason = resolved.reason
			if opts.emitUnknownReview {
				a.review("KET_STALE_UNKNOWN", obj.Path,
					fmt.Sprintf("%s %q cannot resolve self verified_against commit in %q (%s)", obj.Type, obj.ID, cp.RepositoryID, comp.Reason))
			}
			return comp
		}
		verifiedRev = resolved.rev
		comp.VerifiedRevision = verifiedRev
	}

	rules := matchingImpactRules(cfg.ImpactRules, obj.Type, obj.ID, cp.RepositoryID)
	if len(rules) == 0 {
		comp.Verdict = staleVerdictUnknown
		comp.Reason = "missing_impact_rules"
		if opts.emitUnknownReview {
			a.review("KET_STALE_UNKNOWN", obj.Path,
				fmt.Sprintf("%s %q has no impact_rules for repository %q", obj.Type, obj.ID, cp.RepositoryID))
		}
		return comp
	}

	key := staleDiffKey{repoID: cp.RepositoryID, verifiedRev: verifiedRev, targetRev: targetRev}
	diffOut, cached := diffCache[key]
	if !cached {
		diffOut = computeStaleDiff(ctx, st.repo, verifiedRev, targetRev)
		diffCache[key] = diffOut
	}
	if diffOut.reason != "" {
		comp.Verdict = staleVerdictUnknown
		comp.Reason = diffOut.reason
		if opts.emitUnknownReview {
			a.review("KET_STALE_UNKNOWN", obj.Path,
				fmt.Sprintf("%s %q cannot compare %s..%s in %q (%s)", obj.Type, obj.ID, shortOID(verifiedRev), shortOID(targetRev), cp.RepositoryID, diffOut.reason))
		}
		return comp
	}

	matched, limitErr := filterStalePaths(rules, diffOut.paths)
	if limitErr {
		comp.Verdict = staleVerdictUnknown
		comp.Reason = "mapping_limit"
		if opts.emitUnknownReview {
			a.review("KET_STALE_UNKNOWN", obj.Path,
				fmt.Sprintf("%s %q exceeded impact_rules comparison limit in %q", obj.Type, obj.ID, cp.RepositoryID))
		}
		return comp
	}

	if len(matched) > 0 {
		count := len(matched)
		samples := matched
		if len(samples) > maxStaleSamplePaths {
			samples = samples[:maxStaleSamplePaths]
		}
		comp.Verdict = staleVerdictCandidate
		comp.MatchedFiles = &count
		comp.SamplePaths = samples
		a.review("KET_STALE_CANDIDATE", obj.Path,
			fmt.Sprintf("%s %q has %d mapped file change(s) in %q (%s..%s)", obj.Type, obj.ID, count, cp.RepositoryID, shortOID(verifiedRev), shortOID(targetRev)))
		return comp
	}

	if diffOut.hasInvalidPath {
		comp.Verdict = staleVerdictUnknown
		comp.Reason = "unsupported_path"
		if opts.emitUnknownReview {
			a.review("KET_STALE_UNKNOWN", obj.Path,
				fmt.Sprintf("%s %q encountered unsupported diff path encoding in %q", obj.Type, obj.ID, cp.RepositoryID))
		}
		return comp
	}

	zero := 0
	comp.Verdict = staleVerdictNoChange
	comp.MatchedFiles = &zero
	return comp
}

func matchingImpactRules(rules []impactRule, objType, objID, repoID string) []impactRule {
	var out []impactRule
	for _, r := range rules {
		if r.Repository != repoID {
			continue
		}
		switch objType {
		case staleObjectTypeRule:
			if slices.Contains(r.Capabilities, objID) {
				out = append(out, r)
			}
		case staleObjectTypeContract:
			if slices.Contains(r.Contracts, objID) {
				out = append(out, r)
			}
		}
	}
	return out
}

func computeStaleDiff(ctx context.Context, repo *gitlocal.Repository, verifiedRev, targetRev string) staleDiffOutcome {
	if verifiedRev == targetRev {
		return staleDiffOutcome{paths: []string{}}
	}
	if _, _, err := repo.Resolve(ctx, verifiedRev); err != nil {
		return staleDiffOutcome{reason: "verified_revision_unavailable"}
	}
	changes, err := repo.Changes(ctx, verifiedRev, targetRev, false)
	if err != nil {
		return staleDiffOutcome{reason: "diff_unavailable"}
	}
	pathSet := map[string]bool{}
	hasInvalid := false
	for _, ch := range changes {
		for _, name := range changePaths(ch) {
			if name == "." || !pathguard.Valid(name) {
				hasInvalid = true
				continue
			}
			pathSet[name] = true
		}
	}
	return staleDiffOutcome{
		paths:          sortedKeys(pathSet),
		hasInvalidPath: hasInvalid,
	}
}

func filterStalePaths(rules []impactRule, paths []string) ([]string, bool) {
	if len(paths) > 0 && len(rules) > maxStaleMatchChecks/len(paths) {
		return nil, true
	}
	matched := []string{}
	for _, name := range paths {
		if slices.ContainsFunc(rules, func(r impactRule) bool { return globMatches(r.Glob, name) }) {
			matched = append(matched, name)
		}
	}
	return matched, false
}

func shortOID(oid string) string {
	if len(oid) > 12 {
		return oid[:12]
	}
	return oid
}

func formatStaleText(eval staleEvaluation, explicitFilter bool) string {
	var b strings.Builder
	if !eval.StalenessEnabled && !explicitFilter {
		fmt.Fprintf(&b, "Staleness check disabled in ket.json (knowledge %s); pass --capability or --contract to check specific objects.\n",
			shortOID(eval.KnowledgeRevision))
		return b.String()
	}
	attentionObjs := []staleObject{}
	cleanObjs := []staleObject{}
	candidateCount, unknownCount, cleanCount := 0, 0, 0
	for _, obj := range eval.Objects {
		needsAttention := false
		for _, c := range obj.Comparisons {
			switch c.Verdict {
			case staleVerdictCandidate:
				candidateCount++
				needsAttention = true
			case staleVerdictUnknown:
				unknownCount++
				needsAttention = true
			case staleVerdictNoChange:
				cleanCount++
			}
		}
		if needsAttention {
			attentionObjs = append(attentionObjs, obj)
		} else {
			cleanObjs = append(cleanObjs, obj)
		}
	}
	fmt.Fprintf(&b, "Staleness check (knowledge %s, enabled=%t): %d object(s) (%d stale candidate(s), %d unknown, %d up-to-date)\n",
		shortOID(eval.KnowledgeRevision), eval.StalenessEnabled, len(eval.Objects), candidateCount, unknownCount, cleanCount)

	writeObj := func(obj staleObject) {
		fmt.Fprintf(&b, "  %s\t%s\t(%s)\n", obj.Type, obj.ID, obj.Path)
		for _, c := range obj.Comparisons {
			target := "unavailable"
			if c.TargetRevision != nil {
				target = shortOID(*c.TargetRevision)
			}
			verified := shortOID(c.VerifiedRevision)
			if verified == "" {
				verified = "unresolved"
			}
			fmt.Fprintf(&b, "    - %s\t%s..%s\t%s", c.RepositoryID, verified, target, c.Verdict)
			if c.MatchedFiles != nil {
				fmt.Fprintf(&b, "\tmatched_files=%d", *c.MatchedFiles)
			}
			if len(c.SamplePaths) > 0 {
				fmt.Fprintf(&b, "\tsamples=%s", strings.Join(c.SamplePaths, ", "))
			}
			if c.Reason != "" {
				fmt.Fprintf(&b, "\treason=%s", c.Reason)
			}
			b.WriteByte('\n')
		}
	}

	if len(attentionObjs) > 0 {
		b.WriteString("Needs attention:\n")
		for _, obj := range attentionObjs {
			writeObj(obj)
		}
	}
	if len(cleanObjs) > 0 {
		if len(attentionObjs) > 0 {
			b.WriteString("Up to date:\n")
		}
		for _, obj := range cleanObjs {
			writeObj(obj)
		}
	}
	if candidateCount > 0 || unknownCount > 0 {
		b.WriteString("Next steps:\n")
		if candidateCount > 0 {
			b.WriteString("  - Review stale candidate rules/contracts against the listed sample paths and refresh verified_against\n")
		}
		if unknownCount > 0 {
			b.WriteString("  - Resolve UNKNOWN checkpoints (bind missing repos with ket repo bind, add impact_rules, or fetch full Git history for shallow clones)\n")
		}
	}
	return b.String()
}
