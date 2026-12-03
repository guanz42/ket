package cli

import (
	"errors"
	"fmt"
	"io/fs"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"

	"ket/internal/snapshot"
	"ket/schemas/v2"
)

const (
	maxCoverageCombinations = 10_000
	maxCoverageGapSamples   = 10
)

var (
	ruleDocPattern        = regexp.MustCompile(`^rules(?:-[A-Za-z0-9][A-Za-z0-9_-]*)?\.md$`)
	ruleMetaPattern       = regexp.MustCompile(`^rules(?:-[A-Za-z0-9][A-Za-z0-9_-]*)?\.meta\.json$`)
	ruleQuestionIDPattern = regexp.MustCompile(`^Q-[0-9]{3,}$`)
)

type ruleSourceRef struct {
	Type string `json:"type"`
	Ref  string `json:"ref"`
	Note string `json:"note,omitempty"`
}

type ruleScenario struct {
	ID         string            `json:"id"`
	Status     string            `json:"status"`
	When       map[string]string `json:"when"`
	Summary    string            `json:"summary,omitempty"`
	Sources    []ruleSourceRef   `json:"sources,omitempty"`
	QuestionID string            `json:"question_id,omitempty"`
}

type capabilityRule struct {
	SchemaVersion           int                 `json:"schema_version"`
	Document                string              `json:"document"`
	Capability              string              `json:"capability"`
	Owners                  []string            `json:"owners"`
	Status                  string              `json:"status"`
	Provenance              string              `json:"provenance"`
	Sources                 []ruleSourceRef     `json:"sources,omitempty"`
	InteractingCapabilities []string            `json:"interacting_capabilities,omitempty"`
	Contracts               []string            `json:"contracts,omitempty"`
	VerifiedAgainst         []verifiedAgainst   `json:"verified_against,omitempty"`
	CoverageCheck           bool                `json:"coverage_check,omitempty"`
	Dimensions              map[string][]string `json:"dimensions,omitempty"`
	Scenarios               []ruleScenario      `json:"scenarios,omitempty"`
	Path                    string              `json:"-"`
	Metadata                string              `json:"-"`
}

func ruleHasCapability(cfg configuration, id string) bool {
	return slices.ContainsFunc(cfg.Capabilities, func(c capability) bool { return c.ID == id })
}

func (a *invocation) loadCapabilityRules(
	r snapshot.SnapshotReader,
	cfg configuration,
	read func(snapshot.SnapshotReader, string) (snapshot.Content, error),
) []capabilityRule {
	dir := cfg.Knowledge.References
	root, err := r.Stat(a, dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		a.readProblem(dir, err)
		return nil
	}
	if root.Kind != snapshot.Directory {
		a.problem(1, "KET_PATH_UNSAFE", dir, fmt.Errorf("expected references directory, found %s", root.Kind))
		return nil
	}

	metaFiles := map[string]bool{}
	ruleDocs := map[string]bool{}
	var loaded []capabilityRule

	a.walk(r, dir, func(entry snapshot.Entry) error {
		if entry.Kind != snapshot.File || cfg.historical(entry.Path) {
			return nil
		}
		rel := strings.TrimPrefix(entry.Path, dir+"/")
		parts := strings.Split(rel, "/")

		if strings.HasSuffix(entry.Path, ".meta.json") {
			metaFiles[entry.Path] = true
			if len(parts) != 2 || !idPattern.MatchString(parts[0]) || !ruleMetaPattern.MatchString(parts[1]) {
				a.problem(1, "KET_RULE_INVALID", entry.Path,
					errors.New("rule metadata must be placed at <references_directory>/<capability-id>/rules[-<topic>].meta.json"))
				return nil
			}
			data, err := read(r, entry.Path)
			if err != nil {
				if !errors.Is(err, errContextLimit) {
					a.readProblem(entry.Path, err)
				}
				return nil
			}
			var item capabilityRule
			if err := a.decode(v2.Rules, data.Bytes, &item); err != nil {
				a.schemaError(1, "KET_SCHEMA_INVALID", entry.Path, err)
				return nil
			}

			expectedDoc := strings.TrimSuffix(parts[1], ".meta.json") + ".md"
			docPath := path.Join(path.Dir(entry.Path), expectedDoc)
			valid := true

			if item.Document != expectedDoc {
				a.problem(1, "KET_RULE_INVALID", entry.Path,
					fmt.Errorf("rule document %q must match paired filename %q", item.Document, expectedDoc))
				valid = false
			}
			st, statErr := r.Stat(a, docPath)
			switch {
			case errors.Is(statErr, fs.ErrNotExist):
				a.problem(1, "KET_RULE_PAIR_MISSING", entry.Path, fmt.Errorf("paired rule document %q is missing", docPath))
				valid = false
			case statErr != nil:
				a.readProblem(docPath, statErr)
				valid = false
			case st.Kind != snapshot.File:
				a.problem(1, "KET_PATH_UNSAFE", docPath, fmt.Errorf("expected regular file, found %s", st.Kind))
				valid = false
			case !safeDocument(docPath):
				a.problem(1, "KET_PATH_UNSAFE", docPath, fmt.Errorf("unsafe rule document path %q", docPath))
				valid = false
			}
			if item.Capability != parts[0] {
				a.problem(1, "KET_RULE_INVALID", entry.Path,
					fmt.Errorf("rule capability %q does not match directory %q", item.Capability, parts[0]))
				valid = false
			}
			if !validateRuleSemantics(a, cfg, entry.Path, item) {
				valid = false
			}
			if valid {
				item.Path = docPath
				item.Metadata = entry.Path
				loaded = append(loaded, item)
			}
			return nil
		}

		if len(parts) == 2 && idPattern.MatchString(parts[0]) && ruleDocPattern.MatchString(parts[1]) {
			ruleDocs[entry.Path] = true
		}
		return nil
	})

	for _, docPath := range sortedKeys(ruleDocs) {
		metaPath := strings.TrimSuffix(docPath, ".md") + ".meta.json"
		if !metaFiles[metaPath] {
			a.problem(1, "KET_RULE_PAIR_MISSING", docPath, fmt.Errorf("paired rule metadata %q is missing", metaPath))
		}
	}

	slices.SortFunc(loaded, func(x, y capabilityRule) int {
		return strings.Compare(x.Metadata, y.Metadata)
	})
	return loaded
}

func validateRuleSemantics(a *invocation, cfg configuration, metaPath string, rule capabilityRule) bool {
	ok := true
	for _, owner := range rule.Owners {
		if strings.TrimSpace(owner) == "" {
			a.problem(1, "KET_RULE_INVALID", metaPath, errors.New("rule owners must not contain blank entries"))
			ok = false
		}
	}
	if !validateRuleSources(a, metaPath, "rule", rule.Sources) {
		ok = false
	}
	if rule.Status == "recorded" {
		if len(rule.Owners) == 0 {
			a.problem(1, "KET_RULE_INVALID", metaPath, errors.New("recorded rule requires non-empty owners"))
			ok = false
		}
		if rule.Provenance != "written" && rule.Provenance != "oral_recorded" {
			a.problem(1, "KET_RULE_INVALID", metaPath,
				fmt.Errorf("recorded rule provenance %q must be written or oral_recorded", rule.Provenance))
			ok = false
		}
		if len(rule.Sources) == 0 {
			a.problem(1, "KET_RULE_INVALID", metaPath, errors.New("recorded rule requires at least one source"))
			ok = false
		}
	}
	if (rule.Provenance == "code_derived" || rule.Provenance == "ai_draft") && rule.Status != "draft" {
		a.problem(1, "KET_RULE_INVALID", metaPath,
			fmt.Errorf("rule with provenance %q must remain draft", rule.Provenance))
		ok = false
	}

	for i, va := range rule.VerifiedAgainst {
		repoDecl, registered := cfg.repository(va.RepositoryID)
		if !registered {
			a.problem(1, "KET_REPOSITORY_UNKNOWN", metaPath,
				fmt.Errorf("unknown repository %q in verified_against[%d]", va.RepositoryID, i))
			ok = false
		} else if va.Revision == "" && repoDecl.Location != "self" {
			a.problem(1, "KET_RULE_INVALID", metaPath,
				fmt.Errorf("verified_against[%d].revision is required for non-self repository %q", i, va.RepositoryID))
			ok = false
		}
		if _, err := time.Parse(time.DateOnly, va.VerifiedOn); err != nil {
			a.problem(1, "KET_RULE_INVALID", metaPath,
				fmt.Errorf("verified_against[%d].verified_on %q is not a valid YYYY-MM-DD date", i, va.VerifiedOn))
			ok = false
		}
	}

	dimValues := make(map[string]map[string]bool, len(rule.Dimensions))
	for _, dim := range sortedKeys(rule.Dimensions) {
		vals := rule.Dimensions[dim]
		seen := make(map[string]bool, len(vals))
		for _, val := range vals {
			if strings.TrimSpace(val) == "" || val == "*" {
				a.problem(1, "KET_RULE_INVALID", metaPath,
					fmt.Errorf("dimension %q contains invalid value %q", dim, val))
				ok = false
				continue
			}
			if seen[val] {
				a.problem(1, "KET_RULE_INVALID", metaPath,
					fmt.Errorf("dimension %q contains duplicate value %q", dim, val))
				ok = false
			}
			seen[val] = true
		}
		dimValues[dim] = seen
	}

	seenScenarios := make(map[string]bool, len(rule.Scenarios))
	for _, sc := range rule.Scenarios {
		if seenScenarios[sc.ID] {
			a.problem(1, "KET_RULE_INVALID", metaPath, fmt.Errorf("duplicate scenario id %q", sc.ID))
			ok = false
		}
		seenScenarios[sc.ID] = true

		for _, dim := range sortedKeys(sc.When) {
			allowed, declared := dimValues[dim]
			if !declared {
				a.problem(1, "KET_RULE_INVALID", metaPath,
					fmt.Errorf("scenario %q references undeclared dimension %q", sc.ID, dim))
				ok = false
				continue
			}
			val := sc.When[dim]
			if val != "*" && !allowed[val] {
				a.problem(1, "KET_RULE_INVALID", metaPath,
					fmt.Errorf("scenario %q uses undeclared value %q for dimension %q", sc.ID, val, dim))
				ok = false
			}
		}

		if len(sc.Sources) > 0 && !validateRuleSources(a, metaPath, "scenario "+sc.ID, sc.Sources) {
			ok = false
		}
		switch sc.Status {
		case "defined":
			if len(sc.Sources) == 0 {
				a.problem(1, "KET_RULE_INVALID", metaPath,
					fmt.Errorf("defined scenario %q requires at least one source", sc.ID))
				ok = false
			}
		case "open":
			if !ruleQuestionIDPattern.MatchString(sc.QuestionID) {
				a.problem(1, "KET_RULE_INVALID", metaPath,
					fmt.Errorf("open scenario %q requires a valid question_id", sc.ID))
				ok = false
			}
		case "undefined":
		default:
			a.problem(1, "KET_RULE_INVALID", metaPath,
				fmt.Errorf("scenario %q has invalid status %q", sc.ID, sc.Status))
			ok = false
		}
	}
	return ok
}

func validateRuleSources(a *invocation, metaPath, label string, sources []ruleSourceRef) bool {
	ok := true
	for i, src := range sources {
		if strings.TrimSpace(src.Ref) == "" {
			a.problem(1, "KET_RULE_INVALID", metaPath, fmt.Errorf("%s sources[%d].ref must be non-empty", label, i))
			ok = false
		}
		if src.Note != "" && strings.TrimSpace(src.Note) == "" {
			a.problem(1, "KET_RULE_INVALID", metaPath, fmt.Errorf("%s sources[%d].note must not be blank", label, i))
			ok = false
		}
		if src.Type == "question" && !ruleQuestionIDPattern.MatchString(src.Ref) {
			a.problem(1, "KET_RULE_INVALID", metaPath,
				fmt.Errorf("%s sources[%d].ref %q must be a valid Q-xxx identifier", label, i, src.Ref))
			ok = false
		}
	}
	return ok
}

func (v *validation) validateCapabilityRules() {
	var rules []capabilityRule
	v.runCheck("capability_rules", func() {
		if !v.present[v.cfg.Knowledge.References] {
			return
		}
		rules = v.loadCapabilityRules(v.reader, v.cfg, v.readFile)
		for _, rule := range rules {
			if !ruleHasCapability(v.cfg, rule.Capability) {
				v.review("KET_CAPABILITY_UNDECLARED", rule.Metadata,
					fmt.Sprintf("capability %q is not declared in ket.json capabilities", rule.Capability))
			}
			for _, ic := range rule.InteractingCapabilities {
				if !ruleHasCapability(v.cfg, ic) {
					v.review("KET_CAPABILITY_UNDECLARED", rule.Metadata,
						fmt.Sprintf("interacting capability %q is not declared in ket.json capabilities", ic))
				}
			}
			for _, src := range rule.Sources {
				if src.Type == "question" {
					if _, ok := v.questions[src.Ref]; !ok {
						v.problem(1, "KET_QUESTION_NOT_FOUND", rule.Metadata,
							fmt.Errorf("rule source references missing question %q", src.Ref))
					}
				}
			}
			for _, sc := range rule.Scenarios {
				if sc.Status == "open" && sc.QuestionID != "" {
					q, ok := v.questions[sc.QuestionID]
					switch {
					case !ok:
						v.problem(1, "KET_QUESTION_NOT_FOUND", rule.Metadata,
							fmt.Errorf("open scenario %q references missing question %q", sc.ID, sc.QuestionID))
					case q.Status == "dropped":
						v.problem(1, "KET_RULE_INVALID", rule.Metadata,
							fmt.Errorf("open scenario %q references dropped question %q", sc.ID, sc.QuestionID))
					}
				}
				for _, src := range sc.Sources {
					if src.Type == "question" {
						if _, ok := v.questions[src.Ref]; !ok {
							v.problem(1, "KET_QUESTION_NOT_FOUND", rule.Metadata,
								fmt.Errorf("scenario %q source references missing question %q", sc.ID, src.Ref))
						}
					}
				}
			}
		}
	})
	v.validateRuleCoverage(rules)
}

func (v *validation) validateRuleCoverage(rules []capabilityRule) {
	enabledCount := 0
	anyNotRun := false
	anyGap := false
	anyWarn := false

	for _, rule := range rules {
		if !rule.CoverageCheck {
			if rule.Status == "recorded" {
				v.diagnose(
					"KET_RULE_COVERAGE_DISABLED",
					"WARNING",
					rule.Metadata,
					"recorded capability rule has coverage_check disabled; dimension combinations are not checked",
				)
			}
			continue
		}
		enabledCount++
		if len(rule.Dimensions) == 0 {
			anyNotRun = true
			continue
		}
		if rule.Status == "recorded" {
			if len(rule.Dimensions) == 1 {
				anyWarn = true
				v.diagnose(
					"KET_RULE_COVERAGE_SINGLE_DIMENSION",
					"WARNING",
					rule.Metadata,
					"recorded capability rule checks only 1 dimension; add orthogonal dimensions (e.g. subject state, lifecycle action, channel) to detect interaction gaps",
				)
			} else if len(rule.Scenarios) > 0 && allScenariosFullWildcard(rule) {
				anyWarn = true
				v.diagnose(
					"KET_RULE_COVERAGE_TRIVIAL",
					"WARNING",
					rule.Metadata,
					"recorded capability rule covers all combinations only via full-wildcard scenario(s); specify concrete boundary combinations",
				)
			}
		}
		dimNames := sortedKeys(rule.Dimensions)
		total, exceeded := ruleCombinationCount(dimNames, rule.Dimensions)
		if exceeded {
			anyNotRun = true
			continue
		}
		if total == 0 {
			continue
		}

		strides := make([]int, len(dimNames))
		stride := 1
		for i := len(dimNames) - 1; i >= 0; i-- {
			strides[i] = stride
			stride *= len(rule.Dimensions[dimNames[i]])
		}
		valueIndex := make([]map[string]int, len(dimNames))
		for i, dim := range dimNames {
			m := make(map[string]int, len(rule.Dimensions[dim]))
			for j, val := range rule.Dimensions[dim] {
				m[val] = j
			}
			valueIndex[i] = m
		}

		covered := make([]bool, total)
		for _, sc := range rule.Scenarios {
			markScenarioCoverage(covered, dimNames, rule.Dimensions, valueIndex, strides, sc.When, 0, 0)
		}

		missingCount := 0
		samples := make([]string, 0, maxCoverageGapSamples)
		for idx, ok := range covered {
			if ok {
				continue
			}
			missingCount++
			if len(samples) < maxCoverageGapSamples {
				samples = append(samples, formatCombination(idx, dimNames, rule.Dimensions, strides))
			}
		}
		if missingCount > 0 {
			anyGap = true
			msg := fmt.Sprintf("uncovered scenario combination(s) (%d of %d): %s",
				missingCount, total, strings.Join(samples, "; "))
			if missingCount > len(samples) {
				msg += fmt.Sprintf(" (and %d more)", missingCount-len(samples))
			}
			v.review("KET_RULE_COVERAGE_GAP", rule.Metadata, msg)
		}
	}

	switch {
	case enabledCount == 0 || anyNotRun:
		v.checks = append(v.checks, check{ID: "rule_coverage", Status: "NOT_RUN"})
	case anyGap:
		v.checks = append(v.checks, check{ID: "rule_coverage", Status: "NEEDS_REVIEW"})
	case anyWarn:
		v.checks = append(v.checks, check{ID: "rule_coverage", Status: "WARN"})
	default:
		v.checks = append(v.checks, check{ID: "rule_coverage", Status: "PASS"})
	}
}

func allScenariosFullWildcard(rule capabilityRule) bool {
	if len(rule.Scenarios) == 0 || len(rule.Dimensions) == 0 {
		return false
	}
	for _, sc := range rule.Scenarios {
		for dim := range rule.Dimensions {
			if val, present := sc.When[dim]; present && val != "*" {
				return false
			}
		}
	}
	return true
}

func ruleCombinationCount(dimNames []string, dims map[string][]string) (int, bool) {
	total := 1
	for _, dim := range dimNames {
		n := len(dims[dim])
		if n == 0 {
			return 0, false
		}
		if n > maxCoverageCombinations || total > maxCoverageCombinations/n {
			return 0, true
		}
		total *= n
	}
	return total, false
}

func markScenarioCoverage(
	covered []bool,
	dimNames []string,
	dims map[string][]string,
	valueIndex []map[string]int,
	strides []int,
	when map[string]string,
	dimIdx int,
	offset int,
) {
	if dimIdx == len(dimNames) {
		covered[offset] = true
		return
	}
	dim := dimNames[dimIdx]
	val, present := when[dim]
	if !present || val == "*" {
		for i := range len(dims[dim]) {
			markScenarioCoverage(covered, dimNames, dims, valueIndex, strides, when, dimIdx+1, offset+i*strides[dimIdx])
		}
		return
	}
	idx, ok := valueIndex[dimIdx][val]
	if !ok {
		return
	}
	markScenarioCoverage(covered, dimNames, dims, valueIndex, strides, when, dimIdx+1, offset+idx*strides[dimIdx])
}

func formatCombination(flatIdx int, dimNames []string, dims map[string][]string, strides []int) string {
	parts := make([]string, len(dimNames))
	for i, dim := range dimNames {
		vals := dims[dim]
		valIdx := (flatIdx / strides[i]) % len(vals)
		parts[i] = dim + "=" + vals[valIdx]
	}
	return strings.Join(parts, ", ")
}

func (a *invocation) hasRecordedKnowledge(r snapshot.SnapshotReader, cfg configuration) bool {
	probe := &invocation{Context: a.Context, contracts: a.contracts}
	rules := probe.loadCapabilityRules(r, cfg, probe.readFile)
	for _, rule := range rules {
		if rule.Status != "recorded" {
			continue
		}
		if rule.Provenance != "written" && rule.Provenance != "oral_recorded" {
			continue
		}
		if cfg.historical(rule.Path) || !safeDocument(rule.Path) {
			continue
		}
		data, err := r.ReadFile(a, rule.Path)
		if err != nil {
			continue
		}
		if validText(data.Bytes) && strings.TrimSpace(string(data.Bytes)) != "" {
			return true
		}
	}
	return false
}

func (a *invocation) hasKnowledgeCandidate(r snapshot.SnapshotReader, cfg configuration) bool {
	for _, dir := range []string{cfg.Knowledge.References, cfg.Knowledge.Decisions, cfg.Knowledge.Contracts} {
		err := r.Walk(a, dir, func(e snapshot.Entry) error {
			if e.Kind != snapshot.File || cfg.historical(e.Path) {
				return nil
			}
			if safeDocument(e.Path) || strings.HasSuffix(e.Path, ".meta.json") {
				return errEnoughKnowledge
			}
			return nil
		})
		if errors.Is(err, errEnoughKnowledge) {
			return true
		}
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			a.readProblem(dir, err)
		}
	}
	return false
}
