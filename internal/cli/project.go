package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/santhosh-tekuri/jsonschema/v6"

	"ket/internal/gitlocal"
	"ket/internal/pathguard"
	"ket/internal/snapshot"
	"ket/schemas/v1"
)

const configFile = "ket.json"

var (
	slugPattern = regexp.MustCompile(`^[a-z0-9]+(?:-[a-z0-9]+)*$`)
	idPattern   = regexp.MustCompile(`^[A-Za-z0-9](?:[A-Za-z0-9_-]*[A-Za-z0-9])?$`)
	reserved    = regexp.MustCompile(`(?i)^(?:con|prn|aux|nul|com[1-9]|lpt[1-9])(?:\.|$)`)
)

type project struct {
	root, prefix string
	repo         *gitlocal.Repository
}

type configuration struct {
	Version int `json:"schema_version"`
	Project struct {
		ID string `json:"id"`
	} `json:"project"`
	Knowledge    layout            `json:"knowledge"`
	Repositories []repository      `json:"repositories"`
	ImpactRules  []impactRule      `json:"impact_rules"`
	Stages       map[string]string `json:"stages,omitempty"`
	Policy       policy            `json:"policy"`
}

type layout struct {
	Tasks        string   `json:"task_directory"`
	References   string   `json:"references_directory"`
	Decisions    string   `json:"decisions_directory"`
	Integrations string   `json:"integrations_directory"`
	Releases     string   `json:"releases_directory"`
	Archive      string   `json:"archive_directory,omitempty"`
	Entrypoints  []string `json:"entrypoints,omitempty"`
}

type repository struct {
	ID       string `json:"id"`
	Role     string `json:"role"`
	Location string `json:"location"`
	Delivery bool   `json:"delivery"`
}

type impactRule struct {
	ID           string   `json:"id"`
	Repository   string   `json:"repository"`
	Glob         string   `json:"glob"`
	Capabilities []string `json:"capabilities"`
	Contracts    []string `json:"contracts"`
	Reason       string   `json:"reason"`
}

type policy struct {
	Isolation bool     `json:"require_git_isolation"`
	PublicRef *string  `json:"public_ref"`
	Legacy    []string `json:"legacy_paths,omitempty"`
	Protected []string `json:"protected_branches,omitempty"`
	Required  []string `json:"required_task_fields,omitempty"`
	CI        *struct {
		Declarations []struct {
			Repository string `json:"repository"`
			Glob       string `json:"glob"`
		} `json:"declaration_required_paths"`
	} `json:"ci,omitempty"`
}

func defaultConfig(id string) configuration {
	cfg := configuration{
		Version: 1,
		Knowledge: layout{
			Tasks: "knowledge/iterations", References: "knowledge/references",
			Decisions: "knowledge/decisions", Integrations: "knowledge/versions/integrations",
			Releases: "knowledge/versions/releases",
		},
		Repositories: []repository{{ID: "main", Role: "unclassified", Location: "self"}},
		ImpactRules:  []impactRule{},
		Policy:       policy{Legacy: []string{"knowledge/archive/**"}},
	}
	cfg.Project.ID = id
	cfg.Knowledge.defaults()
	return cfg
}

func (l *layout) defaults() {
	if l.Archive == "" {
		l.Archive = "knowledge/archive"
	}
	if l.Entrypoints == nil {
		l.Entrypoints = []string{rootSkill, "knowledge/SKILL.md", "development/SKILL.md"}
	}
}

func (l layout) directories() []string {
	return []string{l.Tasks, l.References, l.Decisions, l.Integrations, l.Releases, l.Archive}
}

func (a *invocation) project() (*project, error) {
	git, err := exec.LookPath("git")
	if err != nil || !filepath.IsAbs(git) {
		return nil, errors.New("a trusted Git executable must be on PATH")
	}
	root := a.root
	explicit := root != ""
	if !explicit {
		root, explicit = os.LookupEnv("KET_ROOT")
	}
	if explicit && root == "" {
		return nil, errors.New("KET_ROOT is set to an empty path")
	}
	if !explicit {
		root, err = os.Getwd()
		if err != nil {
			return nil, err
		}
	}
	root, err = filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	root, err = filepath.EvalSymlinks(root)
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(root)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("knowledge root is not a directory: %q", root)
	}
	repo, err := gitlocal.Discover(a, git, root)
	if err != nil {
		return nil, err
	}
	if !explicit {
		for {
			_, err := os.Lstat(filepath.Join(root, configFile))
			if !errors.Is(err, fs.ErrNotExist) || root == repo.Root() {
				break
			}
			root = filepath.Dir(root)
		}
	}
	prefix, err := filepath.Rel(repo.Root(), root)
	if err != nil {
		return nil, err
	}
	prefix = filepath.ToSlash(prefix)
	if !pathguard.Valid(prefix) {
		return nil, fmt.Errorf("unsafe knowledge prefix %q", prefix)
	}
	if repo.IsMetadata(root) {
		return nil, fmt.Errorf("knowledge root is inside Git metadata: %q", root)
	}
	return &project{root: root, prefix: prefix, repo: repo}, nil
}

func (a *invocation) discover() *project {
	p, err := a.project()
	if err != nil {
		a.problem(2, "KET_ROOT_UNAVAILABLE", "", err)
	}
	return p
}

func (a *invocation) worktree(p *project) *snapshot.WorktreeReader {
	reader, err := snapshot.OpenWorktree(a, p.repo, "knowledge", p.prefix)
	if err != nil {
		a.problem(2, "KET_ROOT_UNAVAILABLE", "", err)
	}
	return reader
}

func (a *invocation) gitTree(p *project, rev string) (*snapshot.GitTreeReader, error) {
	return snapshot.OpenGitTree(a, p.repo, "knowledge", rev, p.prefix)
}

func (a *invocation) head(p *project, rev string) (string, error) {
	id, _, err := p.repo.Resolve(a, rev)
	if err != nil && rev == "" {
		if unborn, unbornErr := p.repo.Unborn(a); unbornErr == nil && unborn {
			return "", nil
		}
	}
	return id, err
}

func (a *invocation) decode(schema string, data []byte, target any) error {
	if err := a.contracts.Validate(schema, data); err != nil {
		return err
	}
	return json.Unmarshal(data, target)
}

func (a *invocation) loadConfig(reader snapshot.SnapshotReader) (configuration, error) {
	data, err := reader.ReadFile(a, configFile)
	if err != nil {
		return configuration{}, err
	}
	return a.decodeConfig(data.Bytes)
}

func (a *invocation) decodeConfig(data []byte) (configuration, error) {
	var cfg configuration
	if err := a.decode(v1.Config, data, &cfg); err != nil {
		return cfg, err
	}
	cfg.Knowledge.defaults()
	return cfg, cfg.check()
}

func (cfg configuration) check() error {
	dirs := cfg.Knowledge.directories()
	for i, dir := range dirs {
		if !usablePath(dir) || within(dir, configFile) {
			return fmt.Errorf("unsafe management directory %q", dir)
		}
		for _, other := range dirs[:i] {
			if within(dir, other) || within(other, dir) {
				return fmt.Errorf("management directories overlap: %q and %q", dir, other)
			}
		}
	}
	entries := slices.Clone(cfg.Knowledge.Entrypoints)
	if len(entries) == 0 {
		return errors.New("knowledge.entrypoints must include at least one entry")
	}
	for _, name := range entries {
		if !safeDocument(name) || within(name, configFile) {
			return fmt.Errorf("invalid Markdown entrypoint %q", name)
		}
		for _, dir := range dirs {
			if within(name, dir) || within(dir, name) {
				return fmt.Errorf("entrypoint %q overlaps management directory %q", name, dir)
			}
		}
		for _, other := range entries {
			if name != other && (within(name, other) || within(other, name)) {
				return fmt.Errorf("entrypoints overlap: %q and %q", name, other)
			}
		}
	}

	stages := map[string]bool{}
	for _, id := range sortedKeys(cfg.Stages) {
		name := cfg.Stages[id]
		folded := strings.ToLower(name)
		if !safeDocument(name) || !pathguard.Valid(name) || reserved.MatchString(name) ||
			folded == "00-index.md" || folded == "00-knowledge-changes.md" || stages[folded] {
			return fmt.Errorf("invalid or duplicate filename for stage %q: %q", id, name)
		}
		stages[folded] = true
	}
	repos := map[string]bool{}
	for _, repo := range cfg.Repositories {
		if repos[repo.ID] {
			return fmt.Errorf("duplicate repository ID %q", repo.ID)
		}
		repos[repo.ID] = true
	}
	rules := map[string]bool{}
	for _, rule := range cfg.ImpactRules {
		if rules[rule.ID] || !repos[rule.Repository] {
			return fmt.Errorf("duplicate impact rule or unknown repository for %q", rule.ID)
		}
		if !validImpactGlob(rule.Glob) || strings.TrimSpace(rule.Reason) == "" {
			return fmt.Errorf("invalid impact glob or reason for rule %q", rule.ID)
		}
		rules[rule.ID] = true
	}
	if cfg.Policy.CI != nil {
		for _, rule := range cfg.Policy.CI.Declarations {
			if !repos[rule.Repository] {
				return fmt.Errorf("unknown repository %q in policy.ci", rule.Repository)
			}
			if !validImpactGlob(rule.Glob) {
				return fmt.Errorf("invalid declaration-required glob %q", rule.Glob)
			}
		}
	}
	for _, pattern := range cfg.Policy.Legacy {
		first := strings.Split(pattern, "/")[0]
		if strings.ContainsAny(first, "*?[") || globMatches(pattern, configFile) || !validGlob(pattern) {
			return fmt.Errorf("unsafe legacy path %q; use a specific Markdown path or directory", pattern)
		}
		for _, entry := range entries {
			if globMatches(pattern, entry) {
				return fmt.Errorf("legacy path %q covers required entrypoint %q", pattern, entry)
			}
		}
	}
	return nil
}

func within(name, dir string) bool {
	name, dir = strings.ToLower(name), strings.ToLower(dir)
	return name == dir || strings.HasPrefix(name, dir+"/")
}

func inside(name, dir string) bool {
	return strings.HasPrefix(name, dir+"/")
}

func (cfg configuration) knowledgeCategory(name string) string {
	switch {
	case inside(name, cfg.Knowledge.Tasks):
		return ""
	case cfg.historical(name):
		return "historical_reference"
	case slices.Contains(cfg.Knowledge.Entrypoints, name):
		return "entrypoint"
	case inside(name, cfg.Knowledge.References):
		return "knowledge_reference"
	case inside(name, cfg.Knowledge.Decisions):
		return "decision"
	default:
		return ""
	}
}

func usablePath(name string) bool {
	if name == "." || !pathguard.Valid(name) {
		return false
	}
	for segment := range strings.SplitSeq(name, "/") {
		if strings.HasPrefix(segment, ".") || strings.ContainsFunc(segment, unicode.IsControl) {
			return false
		}
	}
	return true
}

func safeDocument(name string) bool {
	if !usablePath(name) || !strings.EqualFold(path.Ext(name), ".md") {
		return false
	}
	for segment := range strings.SplitSeq(strings.ToLower(name), "/") {
		switch strings.TrimSuffix(segment, ".md") {
		case "secret", "secrets", "credential", "credentials", "passwd", "password", "passwords", "private":
			return false
		}
	}
	return true
}

func validSlug(name string) bool {
	return len(name) <= 64 && slugPattern.MatchString(name) && !reserved.MatchString(name)
}

func validGlob(pattern string) bool {
	_, err := path.Match(pattern, "")
	return pathguard.Valid(pattern) && err == nil
}

func validImpactGlob(pattern string) bool {
	if pattern == "." || !pathguard.Valid(pattern) || strings.ContainsAny(pattern, "?[]!") {
		return false
	}
	for part := range strings.SplitSeq(pattern, "/") {
		if part != "**" && strings.Contains(part, "**") {
			return false
		}
	}
	return true
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

func (a *invocation) schemaError(exit int, code, file string, err error) {
	a.problem(exit, code, file, err)
	var parse *v1.ParseError
	var schema *jsonschema.ValidationError
	var location string
	switch {
	case errors.As(err, &parse):
		location = parse.Location
	case errors.As(err, &schema):
		for len(schema.InstanceLocation) == 0 && len(schema.Causes) != 0 {
			schema = schema.Causes[0]
		}
		escape := strings.NewReplacer("~", "~0", "/", "~1")
		for _, part := range schema.InstanceLocation {
			location += "/" + escape.Replace(part)
		}
	default:
		return
	}
	a.response.Diagnostics[len(a.response.Diagnostics)-1].Location = &location
}

func pathIssue(err error) bool {
	return errors.Is(err, fs.ErrInvalid) || errors.Is(err, snapshot.ErrBoundary) || errors.Is(err, snapshot.ErrNotFile)
}

func (a *invocation) checkDirectories(r snapshot.SnapshotReader, l layout) map[string]bool {
	present := map[string]bool{}
	for _, name := range l.directories() {
		entry, err := r.Stat(a, name)
		switch {
		case errors.Is(err, fs.ErrNotExist):
			// Git does not store empty directories.
		case err != nil:
			a.readProblem(name, err)
		case entry.Kind != snapshot.Directory:
			a.problem(1, "KET_PATH_UNSAFE", name, fmt.Errorf("expected managed directory, found %s", entry.Kind))
		default:
			present[name] = true
		}
	}
	return present
}
