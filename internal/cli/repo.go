package cli

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"ket/internal/atomicfs"
	"ket/internal/gitlocal"
	"ket/schemas/v2"
)

const bindingsFile = "repo-bindings-v2.json"

type resolver struct {
	*invocation
	project *project
	cfg     configuration
	paths   map[string]string
	loadErr error
}

func validRepoID(id string) bool {
	return id != "knowledge" && idPattern.MatchString(id)
}

func (a *invocation) repoPathFlag(flags *flag.FlagSet) {
	a.repoPaths = map[string]string{}
	flags.Func("repo-path", "", func(value string) error {
		id, name, ok := strings.Cut(value, "=")
		if !ok || !validRepoID(id) || !filepath.IsAbs(name) || !utf8.ValidString(name) {
			return errors.New("--repo-path requires ID=ABS_PATH")
		}
		if _, exists := a.repoPaths[id]; exists {
			return fmt.Errorf("duplicate --repo-path for %q", id)
		}
		a.repoPaths[id] = name
		return nil
	})
}

func (cfg configuration) repository(id string) (repository, bool) {
	i := slices.IndexFunc(cfg.Repositories, func(r repository) bool { return r.ID == id })
	if i < 0 {
		return repository{}, false
	}
	return cfg.Repositories[i], true
}

func (a *invocation) resolver(p *project, cfg configuration) *resolver {
	return &resolver{invocation: a, project: p, cfg: cfg}
}

func (r *resolver) checkOverrides() bool {
	for _, id := range sortedKeys(r.repoPaths) {
		if _, ok := r.cfg.repository(id); !ok {
			r.problem(1, "KET_REPOSITORY_UNKNOWN", configFile, fmt.Errorf("undeclared repository %q", id))
			return false
		}
	}
	return true
}

func (r *resolver) locate(repo repository) (*gitlocal.Repository, string, error) {
	if name, exists := r.repoPaths[repo.ID]; exists {
		found, err := r.openRepo(name)
		return found, "override", err
	}
	if r.paths == nil && r.loadErr == nil {
		r.paths, r.loadErr = r.userPaths()
	}
	if r.loadErr != nil {
		return nil, "unavailable", errors.New("user repository bindings are unavailable or invalid")
	}
	if name, exists := r.paths[repo.ID]; exists {
		found, err := r.openRepo(name)
		if err == nil && found.Root() != name {
			return nil, "binding", errors.New("bound worktree path changed. Bind the repository again")
		}
		return found, "binding", err
	}
	if repo.Location == "self" {
		return r.project.repo, "self", nil
	}
	return nil, "unmapped", nil
}

func (r *resolver) openRepo(name string) (*gitlocal.Repository, error) {
	if !filepath.IsAbs(name) || !utf8.ValidString(name) {
		return nil, errors.New("repository path must be absolute UTF-8")
	}
	repo, err := r.project.repo.OpenWorktree(r, name)
	if err != nil {
		return nil, errors.New("path is not an accessible Git worktree root with supported metadata")
	}
	return repo, nil
}

func (r *resolver) userPaths() (map[string]string, error) {
	var data []byte
	dir, err := r.bindingDirectory(false)
	if err == nil {
		defer dir.Close()
		data, err = dir.ReadPrivate(bindingsFile)
	}
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	bindings, err := r.decodeBindings(data)
	return bindings.RepositoryPaths, err
}

func (r *resolver) decodeBindings(data []byte) (v2.LocalBindings, error) {
	bindings := v2.LocalBindings{
		SchemaVersion:   v2.Version,
		ProjectID:       r.cfg.Project.ID,
		KnowledgeRoot:   r.project.root,
		RepositoryPaths: map[string]string{},
	}
	if data == nil {
		return bindings, nil
	}
	if err := r.decode(v2.Bindings, data, &bindings); err != nil {
		return bindings, err
	}
	if bindings.ProjectID != r.cfg.Project.ID || bindings.KnowledgeRoot != r.project.root {
		return bindings, errors.New("repository bindings belong to a different project or knowledge root")
	}
	return bindings, nil
}

func (r *resolver) bindingDirectory(create bool) (*atomicfs.Directory, error) {
	if !utf8.ValidString(r.project.root) {
		return nil, errors.New("resolved knowledge root must be UTF-8")
	}
	base, err := os.UserConfigDir()
	if err != nil {
		return nil, err
	}
	if !filepath.IsAbs(base) {
		return nil, errors.New("user config directory must be absolute")
	}
	base = filepath.Clean(base)
	ancestor := base
	for {
		_, err := os.Lstat(ancestor)
		if err == nil {
			break
		}
		if !create || !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
		ancestor = filepath.Dir(ancestor)
	}
	real, err := filepath.EvalSymlinks(ancestor)
	if err != nil {
		return nil, fmt.Errorf("%w: unable to resolve user config directory", atomicfs.ErrUnsafe)
	}
	rel, err := filepath.Rel(ancestor, base)
	if err != nil {
		return nil, err
	}
	key := fmt.Sprintf("%x", sha256.Sum256([]byte(r.project.root)))
	tree := filepath.Join(rel, "ket", "projects", key)
	target := filepath.Join(real, tree)
	withinRepo, err := filepath.Rel(r.project.repo.Root(), target)
	if err != nil {
		return nil, err
	}
	outside := withinRepo == ".." || strings.HasPrefix(withinRepo, ".."+string(filepath.Separator))
	if !outside || r.project.repo.IsMetadata(target) {
		return nil, errors.New("user bindings directory must be outside the knowledge worktree and its Git metadata")
	}
	for part := range strings.SplitSeq(real, string(filepath.Separator)) {
		if strings.EqualFold(part, ".git") {
			return nil, errors.New("user bindings directory cannot be inside Git metadata")
		}
	}
	// Case-insensitive volumes can resolve different spellings to the worktree root.
	rootInfo, err := os.Stat(r.project.repo.Root())
	if err != nil {
		return nil, err
	}
	for dir := real; ; dir = filepath.Dir(dir) {
		info, err := os.Stat(dir)
		if err != nil {
			return nil, err
		}
		if os.SameFile(info, rootInfo) {
			return nil, errors.New("user bindings directory must be outside the knowledge worktree")
		}
		if filepath.Dir(dir) == dir {
			break
		}
	}
	dir, err := atomicfs.OpenCanonical(real)
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	return dir.PrivateSubdirectory(filepath.ToSlash(tree), create)
}

func (a *invocation) localRepositories(command string) {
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
	r := a.resolver(p, cfg)
	if command == "repo list" {
		if !r.checkOverrides() {
			return
		}
		mappings, _ := r.mappings()
		a.response.Result = map[string]any{"repository_mappings": mappings}
		var body strings.Builder
		for _, item := range mappings {
			fmt.Fprintf(&body, "%s\t%s\t%q\n", item["repository_id"], item["source"], item["path"])
		}
		a.body = body.String()
		return
	}
	outcome, err := r.updateBinding(command, func() (configuration, error) { return a.loadConfig(w) })
	if err != nil {
		a.problem(2, "KET_REPOSITORY_BINDING_INVALID", "", err)
		return
	}
	if outcome == "" {
		return
	}
	a.response.Result = map[string]any{"repository_id": a.repoID, "outcome": outcome}
	a.body = fmt.Sprintf("%s: %s\n", a.repoID, outcome)
}

func (r *resolver) updateBinding(command string, currentConfig func() (configuration, error)) (string, error) {
	bind := command == "repo bind"
	var name string
	if bind {
		if _, ok := r.cfg.repository(r.repoID); !ok {
			r.problem(1, "KET_REPOSITORY_UNKNOWN", configFile, fmt.Errorf("undeclared repository %q", r.repoID))
			return "", nil
		}
		repo, err := r.openRepo(r.repoPath)
		if err != nil {
			return "", err
		}
		name = repo.Root()
	}
	dir, err := r.bindingDirectory(bind)
	if !bind && errors.Is(err, fs.ErrNotExist) {
		return "not_bound", nil
	}
	if err != nil {
		return "", fmt.Errorf("open user bindings directory: %w", err)
	}
	defer dir.Close()
	var outcome string
	err = dir.Update(r, bindingsFile, func(data []byte) ([]byte, error) {
		cfg, err := currentConfig()
		if err != nil || cfg.Project.ID != r.cfg.Project.ID {
			return nil, errors.New("project configuration changed while updating its binding")
		}
		bindings, err := r.decodeBindings(data)
		if err != nil {
			return nil, err
		}
		old, exists := bindings.RepositoryPaths[r.repoID]
		if bind {
			if _, ok := cfg.repository(r.repoID); !ok {
				return nil, fmt.Errorf("repository %q is no longer declared", r.repoID)
			}
			if old == name {
				outcome = "already_bound"
				return nil, nil
			}
			if exists && !r.replace {
				return nil, fmt.Errorf("repository %q already has a different binding. Use --replace", r.repoID)
			}
			bindings.RepositoryPaths[r.repoID] = name
			outcome = "bound"
		} else {
			if !exists {
				outcome = "not_bound"
				return nil, nil
			}
			delete(bindings.RepositoryPaths, r.repoID)
			outcome = "unbound"
		}
		data, err = json.MarshalIndent(bindings, "", "  ")
		return append(data, '\n'), err
	})
	if err != nil {
		return "", fmt.Errorf("update %s: %w", bindingsFile, err)
	}
	return outcome, nil
}

func (r *resolver) mappings() ([]map[string]string, bool) {
	entries := make([]map[string]string, 0, len(r.cfg.Repositories))
	var missing bool
	for _, repo := range r.cfg.Repositories {
		entry := map[string]string{"repository_id": repo.ID, "location": repo.Location}
		resolved, source, err := r.locate(repo)
		entry["source"] = source
		switch {
		case err != nil:
			missing = true
			message := fmt.Sprintf("repository %q (%s): %v", repo.ID, source, err)
			if r.response.Command == "repo list" || source == "override" {
				r.problem(2, "KET_REPOSITORY_MAPPING_INVALID", configFile, errors.New(message))
			} else {
				r.review("KET_REPOSITORY_MAPPING_INVALID", configFile, message)
			}
		case resolved == nil:
			missing = true
			message := fmt.Sprintf("repository %q needs ket repo bind or --repo-path", repo.ID)
			r.review("KET_REPOSITORY_MAPPING_REQUIRED", configFile, message)
		default:
			entry["path"] = resolved.Root()
		}
		entries = append(entries, entry)
	}
	return entries, missing
}
