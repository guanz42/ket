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
	"ket/schemas/v2"
)

const (
	configFile               = "ket.json"
	defaultKnowledgeDir      = ".ket"
	templatesDir             = "templates"
	defaultScanMaxFiles      = 100_000
	defaultScanMaxFileBytes  = 1 << 20
	defaultScanMaxTotalBytes = 256 << 20
)

var (
	taskSlugPattern = regexp.MustCompile(`^[0-9]{3}-[a-z0-9]+(?:-[a-z0-9]+)*$`)
	idPattern       = regexp.MustCompile(`^[A-Za-z0-9](?:[A-Za-z0-9_-]*[A-Za-z0-9])?$`)
	reserved        = regexp.MustCompile(`(?i)^(?:con|prn|aux|nul|com[1-9]|lpt[1-9])(?:\.|$)`)
)

type project struct {
	root, prefix string
	explicit     bool
	repo         *gitlocal.Repository
}

type configuration struct {
	Version int `json:"schema_version"`
	Project struct {
		ID string `json:"id"`
	} `json:"project"`
	Knowledge    layout            `json:"knowledge"`
	Capabilities []capability      `json:"capabilities,omitempty"`
	Repositories []repository      `json:"repositories"`
	ImpactRules  []impactRule      `json:"impact_rules"`
	Scan         *scanConfig       `json:"scan,omitempty"`
	Staleness    *stalenessConfig  `json:"staleness,omitempty"`
	Stages       map[string]string `json:"stages,omitempty"`
	Policy       policy            `json:"policy"`
}

type layout struct {
	Tasks       string   `json:"task_directory"`
	References  string   `json:"references_directory"`
	Decisions   string   `json:"decisions_directory"`
	Questions   string   `json:"questions_directory,omitempty"`
	Contracts   string   `json:"contracts_directory,omitempty"`
	Archive     string   `json:"archive_directory,omitempty"`
	Entrypoints []string `json:"entrypoints,omitempty"`
}

type capability struct {
	ID          string   `json:"id"`
	Owners      []string `json:"owners"`
	Description string   `json:"description,omitempty"`
}

type scanConfig struct {
	TableSources  []tableSource  `json:"table_sources,omitempty"`
	ExtraPatterns []extraPattern `json:"extra_patterns,omitempty"`
	IgnoreGlobs   []string       `json:"ignore_globs,omitempty"`
	Limits        *scanLimits    `json:"limits,omitempty"`
}

type tableSource struct {
	Repository string   `json:"repository"`
	Globs      []string `json:"globs"`
}

type extraPattern struct {
	ID    string       `json:"id"`
	Regex string       `json:"regex"`
	Group captureGroup `json:"group"`
}

type captureGroup struct {
	index int
	name  string
}

func (g *captureGroup) UnmarshalJSON(data []byte) error {
	var idx int
	if err := json.Unmarshal(data, &idx); err == nil {
		g.index, g.name = idx, ""
		return nil
	}
	var name string
	if err := json.Unmarshal(data, &name); err == nil {
		g.index, g.name = 0, name
		return nil
	}
	return errors.New("capture group must be an integer >= 1 or a nonempty group name")
}

func (g captureGroup) MarshalJSON() ([]byte, error) {
	if g.name != "" {
		return json.Marshal(g.name)
	}
	return json.Marshal(g.index)
}

func (g captureGroup) resolve(re *regexp.Regexp) (int, error) {
	if g.name != "" {
		idx := re.SubexpIndex(g.name)
		if idx < 1 {
			return 0, fmt.Errorf("capture group %q does not exist in regex", g.name)
		}
		return idx, nil
	}
	if g.index < 1 || g.index > re.NumSubexp() {
		return 0, fmt.Errorf("capture group %d out of range (regex has %d groups)", g.index, re.NumSubexp())
	}
	return g.index, nil
}

type scanLimits struct {
	MaxFiles      int   `json:"max_files,omitempty"`
	MaxFileBytes  int64 `json:"max_file_bytes,omitempty"`
	MaxTotalBytes int64 `json:"max_total_bytes,omitempty"`
}

type stalenessConfig struct {
	Enabled *bool `json:"enabled,omitempty"`
}

func (cfg configuration) scanLimits() scanLimits {
	limits := scanLimits{
		MaxFiles:      defaultScanMaxFiles,
		MaxFileBytes:  defaultScanMaxFileBytes,
		MaxTotalBytes: defaultScanMaxTotalBytes,
	}
	if cfg.Scan == nil || cfg.Scan.Limits == nil {
		return limits
	}
	if cfg.Scan.Limits.MaxFiles > 0 {
		limits.MaxFiles = cfg.Scan.Limits.MaxFiles
	}
	if cfg.Scan.Limits.MaxFileBytes > 0 {
		limits.MaxFileBytes = cfg.Scan.Limits.MaxFileBytes
	}
	if cfg.Scan.Limits.MaxTotalBytes > 0 {
		limits.MaxTotalBytes = cfg.Scan.Limits.MaxTotalBytes
	}
	return limits
}

func (cfg configuration) stalenessEnabled() bool {
	if cfg.Staleness == nil || cfg.Staleness.Enabled == nil {
		return true
	}
	return *cfg.Staleness.Enabled
}

type repository struct {
	ID       string `json:"id"`
	Role     string `json:"role"`
	Location string `json:"location"`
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
		Version: v2.Version,
		Knowledge: layout{
			Tasks: "iterations", References: "references",
			Decisions: "decisions", Questions: "questions",
			Contracts: "contracts/data", Archive: "archive",
			Entrypoints: []string{
				rootEntrypoint,
				"skills/knowledge/SKILL.md",
				"skills/development/SKILL.md",
				"skills/review/SKILL.md",
			},
		},
		Repositories: []repository{{ID: "main", Role: "unclassified", Location: "self"}},
		ImpactRules:  []impactRule{},
		Policy:       policy{Legacy: []string{"archive/**"}},
	}
	cfg.Project.ID = id
	return cfg
}

func (l *layout) defaults() {
	if l.Questions == "" {
		l.Questions = "questions"
	}
	if l.Contracts == "" {
		l.Contracts = "contracts/data"
	}
	if l.Archive == "" {
		l.Archive = "archive"
	}
	if l.Entrypoints == nil {
		l.Entrypoints = []string{rootEntrypoint, "skills/knowledge/SKILL.md", "skills/development/SKILL.md", "skills/review/SKILL.md"}
	}
}

func (l layout) directories() []string {
	return []string{l.Tasks, l.References, l.Decisions, l.Questions, l.Contracts, l.Archive}
}

func inspectConfigPresence(dir string) (hasDirect, hasNested bool) {
	_, directErr := os.Lstat(filepath.Join(dir, configFile))
	hasDirect = !errors.Is(directErr, fs.ErrNotExist)
	if dotInfo, dotErr := os.Lstat(filepath.Join(dir, defaultKnowledgeDir)); dotErr == nil && dotInfo.Mode().IsDir() {
		_, nestedErr := os.Lstat(filepath.Join(dir, defaultKnowledgeDir, configFile))
		hasNested = !errors.Is(nestedErr, fs.ErrNotExist)
	}
	return hasDirect, hasNested
}

func detectConfigRoot(dir string) (string, bool, error) {
	hasDirect, hasNested := inspectConfigPresence(dir)
	if hasDirect && hasNested {
		return "", false, fmt.Errorf("ambiguous KET configuration in %q: both %s and %s/%s exist; pass --root to select one",
			dir, configFile, defaultKnowledgeDir, configFile)
	}
	if hasNested {
		return filepath.Join(dir, defaultKnowledgeDir), true, nil
	}
	if hasDirect {
		return dir, true, nil
	}
	return "", false, nil
}

func detectExplicitConfigRoot(dir string) (string, bool) {
	hasDirect, hasNested := inspectConfigPresence(dir)
	if hasDirect {
		return dir, true
	}
	if hasNested {
		return filepath.Join(dir, defaultKnowledgeDir), true
	}
	return "", false
}

func knowledgeBasePrefix(prefix string) string {
	if prefix == defaultKnowledgeDir {
		return "."
	}
	if trimmed, ok := strings.CutSuffix(prefix, "/"+defaultKnowledgeDir); ok {
		return trimmed
	}
	return prefix
}

func (a *invocation) resolveGitTree(root *snapshot.GitTreeReader, p *project) (*snapshot.GitTreeReader, error) {
	base := knowledgeBasePrefix(p.prefix)
	directPath := configFile
	nestedDir := defaultKnowledgeDir
	nestedPath := path.Join(defaultKnowledgeDir, configFile)
	if base != "." {
		directPath = path.Join(base, configFile)
		nestedDir = path.Join(base, defaultKnowledgeDir)
		nestedPath = path.Join(nestedDir, configFile)
	}
	hasEntry := func(target string) (bool, error) {
		_, err := root.Stat(a, target)
		if errors.Is(err, fs.ErrNotExist) || errors.Is(err, snapshot.ErrBoundary) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		return true, nil
	}
	hasDirect, err := hasEntry(directPath)
	if err != nil {
		return nil, err
	}
	hasNested := false
	dotEntry, dotErr := root.Stat(a, nestedDir)
	if dotErr == nil && dotEntry.Kind == snapshot.Directory {
		hasNested, err = hasEntry(nestedPath)
		if err != nil {
			return nil, err
		}
	} else if dotErr != nil && !errors.Is(dotErr, fs.ErrNotExist) && !errors.Is(dotErr, snapshot.ErrBoundary) {
		return nil, dotErr
	}
	switch {
	case hasDirect && hasNested:
		if p.explicit {
			return root.Subtree(a, p.prefix)
		}
		return nil, fmt.Errorf("ambiguous KET configuration in commit %s: both %s and %s exist; pass --root to select one",
			root.Identity().Revision, directPath, nestedPath)
	case hasNested:
		return root.Subtree(a, nestedDir)
	case hasDirect:
		return root.Subtree(a, base)
	default:
		return root.Subtree(a, p.prefix)
	}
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
	isSetup := a.response.Command == "setup"
	pendingLeaf := ""
	if explicit && filepath.Base(root) == defaultKnowledgeDir {
		// Inspect the explicit .ket leaf with Lstat before EvalSymlinks so symlinks
		// at .ket cannot bypass OpenWorktree's O_NOFOLLOW boundary check.
		_, lerr := os.Lstat(root)
		if lerr != nil && (!isSetup || !errors.Is(lerr, fs.ErrNotExist)) {
			return nil, lerr
		}
		parent, parentErr := filepath.EvalSymlinks(filepath.Dir(root))
		if parentErr != nil {
			return nil, parentErr
		}
		root = parent
		pendingLeaf = defaultKnowledgeDir
	} else {
		resolved, err := filepath.EvalSymlinks(root)
		if err != nil {
			return nil, err
		}
		root = resolved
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
	if pendingLeaf != "" {
		root = filepath.Join(root, pendingLeaf)
	} else if explicit {
		if detected, found := detectExplicitConfigRoot(root); found {
			root = detected
		} else if isSetup && root == repo.Root() {
			root = filepath.Join(repo.Root(), defaultKnowledgeDir)
		}
	} else {
		found := false
		for {
			detected, ok, err := detectConfigRoot(root)
			if err != nil {
				return nil, err
			}
			if ok {
				root = detected
				found = true
				break
			}
			if root == repo.Root() {
				break
			}
			root = filepath.Dir(root)
		}
		if !found && isSetup {
			root = filepath.Join(repo.Root(), defaultKnowledgeDir)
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
	return &project{root: root, prefix: prefix, explicit: explicit, repo: repo}, nil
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
	root, err := snapshot.OpenGitTree(a, p.repo, "knowledge", rev, ".")
	if err != nil {
		return nil, err
	}
	return a.resolveGitTree(root, p)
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
	if err := a.decode(v2.Config, data, &cfg); err != nil {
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
	capabilities := map[string]bool{}
	for _, cap := range cfg.Capabilities {
		if capabilities[cap.ID] {
			return fmt.Errorf("duplicate capability ID %q", cap.ID)
		}
		if len(cap.Owners) == 0 {
			return fmt.Errorf("capability %q must declare at least one owner", cap.ID)
		}
		for _, owner := range cap.Owners {
			if strings.TrimSpace(owner) == "" {
				return fmt.Errorf("capability %q has empty owner", cap.ID)
			}
		}
		if cap.Description != "" && strings.TrimSpace(cap.Description) == "" {
			return fmt.Errorf("capability %q has blank description", cap.ID)
		}
		capabilities[cap.ID] = true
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
	if cfg.Scan != nil {
		for i, source := range cfg.Scan.TableSources {
			if !repos[source.Repository] {
				return fmt.Errorf("unknown repository %q in scan.table_sources[%d]", source.Repository, i)
			}
			if len(source.Globs) == 0 {
				return fmt.Errorf("scan.table_sources[%d] for %q must declare at least one glob", i, source.Repository)
			}
			for _, pattern := range source.Globs {
				if !validImpactGlob(pattern) {
					return fmt.Errorf("invalid glob %q in scan.table_sources[%d]", pattern, i)
				}
			}
		}
		patterns := map[string]bool{}
		for _, p := range cfg.Scan.ExtraPatterns {
			if patterns[p.ID] {
				return fmt.Errorf("duplicate extra pattern ID %q in scan.extra_patterns", p.ID)
			}
			re, err := regexp.Compile(p.Regex)
			if err != nil {
				return fmt.Errorf("invalid RE2 regex for scan.extra_patterns %q: %w", p.ID, err)
			}
			if _, err := p.Group.resolve(re); err != nil {
				return fmt.Errorf("invalid capture group for scan.extra_patterns %q: %w", p.ID, err)
			}
			patterns[p.ID] = true
		}
		for _, pattern := range cfg.Scan.IgnoreGlobs {
			if !validImpactGlob(pattern) {
				return fmt.Errorf("invalid glob %q in scan.ignore_globs", pattern)
			}
		}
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
	case inside(name, cfg.Knowledge.Questions):
		return "question"
	case inside(name, cfg.Knowledge.Contracts):
		return "contract"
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

func validTaskSlug(name string) bool {
	return len(name) <= 64 && taskSlugPattern.MatchString(name) && !strings.HasPrefix(name, "000-")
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
	var parse *v2.ParseError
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
