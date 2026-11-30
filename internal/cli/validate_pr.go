package cli

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"github.com/santhosh-tekuri/jsonschema/v6/kind"

	"ket/internal/snapshot"
	"ket/schemas/v1"
)

const declarationLimit = 1 << 20

type changeDeclaration struct {
	Repository   string   `json:"repository_id"`
	Base         string   `json:"base_revision"`
	Head         string   `json:"head_revision"`
	Governance   string   `json:"governance_revision"`
	Kind         string   `json:"change_kind"`
	Assessment   string   `json:"impact_assessment"`
	Action       string   `json:"knowledge_action"`
	ADR          string   `json:"adr_id"`
	Capabilities []string `json:"affected_capabilities"`
	Refs         []struct {
		Revision string `json:"knowledge_revision"`
		Path     string `json:"path"`
	} `json:"knowledge_refs"`
	Deferred *struct {
		Target declarationTarget `json:"target"`
	} `json:"deferred"`
	Emergency *struct {
		Target declarationTarget `json:"target"`
	} `json:"emergency_exception"`
}

type declarationTarget struct {
	Type  string `json:"type"`
	Value string `json:"value"`
}

type reviewItem struct {
	ID       string `json:"id"`
	Code     string `json:"code"`
	File     string `json:"file,omitempty"`
	Location string `json:"location,omitempty"`
	Message  string `json:"message"`
}

func (a *invocation) codePR() bool {
	return a.repoID != "" || a.base != "" || a.compareHead != "" ||
		a.governanceRev != "" || a.declarationPath != "" || len(a.repoPaths) > 0
}

func (v *validation) validatePR(result map[string]any) {
	if !v.codePR() {
		v.checks = append(v.checks,
			check{ID: "change_governance", Status: "NOT_RUN"},
			check{ID: "external_approval", Status: "NOT_RUN"},
		)
		return
	}
	result["governance_status"] = "UNVERIFIED"
	var tree *snapshot.GitTreeReader
	var cfg configuration
	v.runCheck("governance_baseline", func() {
		var err error
		tree, err = v.gitTree(v.project, v.governanceRev)
		if err == nil {
			cfg, err = v.loadConfig(tree)
		}
		if err != nil {
			tree = nil
			v.schemaError(2, "KET_GOVERNANCE_BASELINE_REQUIRED", configFile, err)
			return
		}
		result["governance_revision"] = tree.Identity().Revision
		if v.cfg.Project.ID != "" && v.cfg.Project.ID != cfg.Project.ID {
			v.problem(1, "KET_CONFIG_INVALID", configFile, errors.New("candidate and governance project IDs differ"))
		}
	})
	var analysis impactAnalysis
	var complete bool
	requiredPaths := []string{}
	if tree != nil {
		v.runCheck("pr_impact", func() {
			analysis, complete = v.analyzeImpact(v.project, cfg, tree)
			result["impact"] = analysis.result
			var err error
			requiredPaths, err = declarationPaths(cfg, v.repoID, analysis.paths)
			if err != nil {
				complete = false
				v.problem(2, "KET_IMPACT_INCOMPLETE", configFile, err)
			}
		})
	}
	result["declaration_required_paths"] = requiredPaths
	required := len(requiredPaths) != 0
	if v.declarationPath != "" || required {
		v.runCheck("change_governance", func() {
			v.validateDeclaration(tree, cfg, analysis, requiredPaths)
		})
		if !complete && v.checks[len(v.checks)-1].Status == "PASS" {
			v.checks[len(v.checks)-1].Status = "FAIL"
		}
	} else if complete {
		v.checks = append(v.checks, check{ID: "change_governance", Status: "NOT_RUN"})
	}
	reviews := v.reviewItems()
	result["review_items"] = reviews
	status := "NOT_RUN"
	if len(reviews) != 0 {
		status = "NEEDS_REVIEW"
	}
	v.checks = append(v.checks, check{ID: "external_approval", Status: status})
}

func declarationPaths(cfg configuration, repo string, changed []string) ([]string, error) {
	paths := []string{}
	if cfg.Policy.CI == nil {
		return paths, nil
	}
	patterns := []string{}
	for _, rule := range cfg.Policy.CI.Declarations {
		if rule.Repository == repo {
			patterns = append(patterns, rule.Glob)
		}
	}
	if len(changed) > 0 && len(patterns) > 1000000/len(changed) {
		return paths, errors.New("declaration path matching exceeded the comparison limit")
	}
	for _, name := range changed {
		if slices.ContainsFunc(patterns, func(pattern string) bool { return globMatches(pattern, name) }) {
			paths = append(paths, name)
		}
	}
	return paths, nil
}

func (v *validation) validateDeclaration(
	tree *snapshot.GitTreeReader,
	cfg configuration,
	impact impactAnalysis,
	requiredPaths []string,
) {
	if v.declarationPath == "" {
		v.problem(1, "KET_CHANGE_DECLARATION_REQUIRED", "", errors.New("changed paths require --change-declaration PATH|-"))
		return
	}
	data, err := v.declarationInput()
	if err != nil {
		v.problem(2, "KET_INPUT_REQUIRED", "", err)
		return
	}
	var decl changeDeclaration
	if err := v.decode(v1.Declaration, data, &decl); err != nil {
		v.declarationSchemaError(err)
		return
	}
	stale := decl.Repository != v.repoID || decl.Governance != v.governanceRev ||
		(impact.base != "" && decl.Base != impact.base) || (impact.head != "" && decl.Head != impact.head)
	if stale {
		v.problem(1, "KET_CHANGE_DECLARATION_STALE", "",
			errors.New("declaration must match the repository, code endpoints and governance revision"))
		return
	}

	switch decl.Assessment {
	case "needs_review":
		v.review("KET_CHANGE_REVIEW_REQUIRED", "", "the declaration requests a review of knowledge impact")
	case "no_impact":
		if len(requiredPaths) > 0 {
			v.review("KET_CHANGE_REVIEW_REQUIRED", "", "review the no_impact declaration for policy-covered paths")
		}
	}

	if decl.Deferred != nil {
		v.checkDeclarationTarget(decl.Deferred.Target, "KET_DEFERRED_INVALID")
	}
	v.validateKnowledgeRefs(decl)
	if tree != nil {
		v.validateDeclaredCapabilities(tree, cfg, decl.Capabilities)
	}
	if decl.Emergency != nil {
		if decl.Kind != "breaking_contract" {
			v.problem(1, "KET_EMERGENCY_EXCEPTION_INVALID", "",
				errors.New("an emergency exception applies only to a breaking contract's ADR prerequisite"))
			return
		}
		if v.checkDeclarationTarget(decl.Emergency.Target, "KET_EMERGENCY_EXCEPTION_INVALID") {
			v.review("KET_EMERGENCY_REVIEW_REQUIRED", "", "the emergency exception requires authorized approval")
		}
		return
	}
	if decl.Kind == "breaking_contract" && tree != nil {
		v.validatePrerequisiteADR(tree, cfg, decl.ADR)
	}
}

func (v *validation) validateDeclaredCapabilities(tree *snapshot.GitTreeReader, cfg configuration, ids []string) {
	for _, id := range ids {
		index := path.Join(cfg.Knowledge.References, id, "index.md")
		entry, err := tree.Stat(v, index)
		switch {
		case errors.Is(err, fs.ErrNotExist), err == nil && entry.Kind != snapshot.File:
			v.review("KET_EVIDENCE_INCOMPLETE", index, "declared capability has no regular index in the governance baseline")
		case err != nil:
			v.readProblem(index, err)
		}
	}
}

func (v *validation) checkDeclarationTarget(target declarationTarget, code string) bool {
	if target.Type == "date" {
		if _, err := time.Parse(time.DateOnly, target.Value); err != nil {
			v.problem(1, code, "", errors.New("target must be a valid YYYY-MM-DD date"))
			return false
		}
	}
	return true
}

func (v *validation) validateKnowledgeRefs(decl changeDeclaration) {
	for _, ref := range decl.Refs {
		tree, err := v.gitTree(v.project, ref.Revision)
		if err != nil {
			v.problem(2, "KET_GIT_REV_UNAVAILABLE", "", errors.New("declaration knowledge revision is unavailable"))
			continue
		}
		_, err = tree.ReadFile(v, ref.Path)
		switch {
		case errors.Is(err, fs.ErrNotExist), pathIssue(err):
			v.problem(1, "KET_CHANGE_DECLARATION_INVALID", "",
				fmt.Errorf("knowledge reference %q does not resolve to a regular file at its declared revision", ref.Path))
		case err != nil:
			v.problem(2, "KET_GIT_REV_UNAVAILABLE", "", fmt.Errorf("cannot read declaration knowledge reference %q", ref.Path))
		}
	}
}

func (v *validation) validatePrerequisiteADR(tree *snapshot.GitTreeReader, cfg configuration, id string) {
	if id != "" {
		items := v.decisions(tree, cfg, v.readFile)
		for _, name := range sortedKeys(items) {
			item := items[name]
			if item.ID != id || item.Status != "accepted" || cfg.historical(item.Path) {
				continue
			}
			data, err := tree.ReadFile(v, item.Path)
			if err != nil {
				v.readProblem(item.Path, err)
				return
			}
			if validText(data.Bytes) && strings.TrimSpace(string(data.Bytes)) != "" {
				v.review("KET_GOVERNANCE_UNVERIFIED", item.Metadata,
					"the governance baseline contains the accepted ADR. Verify authorization in the hosting platform")
				return
			}
		}
	}
	v.problem(1, "KET_ADR_REQUIRED", cfg.Knowledge.Decisions,
		errors.New("a breaking contract requires an accepted ADR in the fixed governance baseline or an emergency exception"))
}

func (a *invocation) declarationInput() ([]byte, error) {
	input := a.in
	if a.declarationPath != "-" {
		file, err := os.OpenFile(a.declarationPath, os.O_RDONLY|syscall.O_NONBLOCK|syscall.O_NOFOLLOW, 0)
		if err != nil {
			return nil, errors.New("cannot open the change declaration file")
		}
		defer file.Close()
		info, err := file.Stat()
		if err != nil || !info.Mode().IsRegular() {
			return nil, errors.New("change declaration input must be a regular file or stdin")
		}
		input = file
	}
	data, err := io.ReadAll(io.LimitReader(input, declarationLimit+1))
	if err != nil {
		return nil, errors.New("cannot read the change declaration input")
	}
	if len(data) > declarationLimit {
		return nil, fmt.Errorf("change declaration input exceeds %d bytes", declarationLimit)
	}
	return data, nil
}

func (a *invocation) declarationSchemaError(err error) {
	// Schema errors can include caller-provided strings, so only emit known field names.
	var validation *jsonschema.ValidationError
	if !errors.As(err, &validation) {
		a.problem(1, "KET_CHANGE_DECLARATION_INVALID", "", errors.New("expected one strict UTF-8 JSON declaration"))
		return
	}
	fields := map[string]string{}
	collectDeclarationFields(validation, fields)
	for _, field := range sortedKeys(fields) {
		a.problem(1, fields[field], "", errors.New("change declaration violates the v1 schema"))
		a.response.Diagnostics[len(a.response.Diagnostics)-1].Location = optional(field)
	}
}

func collectDeclarationFields(err *jsonschema.ValidationError, fields map[string]string) {
	if len(err.Causes) > 0 {
		for _, cause := range err.Causes {
			collectDeclarationFields(cause, fields)
		}
		return
	}
	field := ""
	if len(err.InstanceLocation) > 0 {
		field = err.InstanceLocation[0]
	} else if req, ok := err.ErrorKind.(*kind.Required); ok && len(req.Missing) == 1 {
		field = req.Missing[0]
	}
	code := "KET_CHANGE_DECLARATION_INVALID"
	switch field {
	case "deferred":
		code = "KET_DEFERRED_INVALID"
	case "emergency_exception":
		code = "KET_EMERGENCY_EXCEPTION_INVALID"
	case "knowledge_action":
		if _, missing := err.ErrorKind.(*kind.Required); missing {
			code = "KET_CHANGE_DISPOSITION_MISSING"
		}
	case "schema_version", "repository_id", "base_revision", "head_revision", "governance_revision",
		"change_kind", "impact_assessment", "affected_capabilities", "affected_contracts",
		"knowledge_refs", "adr_id", "pr_ref":
	default:
		field = ""
	}
	if field != "" {
		field = "/" + field
	}
	fields[field] = code
}

func (a *invocation) reviewItems() []reviewItem {
	seen := map[string]bool{}
	reviews := []reviewItem{}
	for _, d := range a.response.Diagnostics {
		if d.Severity != "REVIEW_REQUIRED" {
			continue
		}
		location := diagnosticLocation(d)
		fields := []string{a.repoID, d.Code, d.File, location, d.Message}
		id := fmt.Sprintf("ket-%x", sha256.Sum256([]byte(strings.Join(fields, "\x00"))))
		if !seen[id] {
			reviews = append(reviews, reviewItem{
				ID: id, Code: d.Code, File: d.File, Location: location, Message: d.Message,
			})
			seen[id] = true
		}
	}
	slices.SortFunc(reviews, func(a, b reviewItem) int { return strings.Compare(a.ID, b.ID) })
	return reviews
}
