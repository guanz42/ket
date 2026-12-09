package gitlocal

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"unicode/utf8"

	"ket/internal/pathguard"
)

var (
	ErrUnavailable    = errors.New("local Git operation unavailable")
	ErrUnsafe         = errors.New("unsupported Git repository or configuration")
	ErrLimit          = errors.New("Git output exceeds byte limit")
	ErrShallowHistory = errors.New("shallow Git history")
	versionPattern    = regexp.MustCompile(`^git version ([0-9]+\.[0-9]+\.[0-9]+)`)
)

type Repository struct {
	git, root, gitDir, commonDir string
	Format, Version              string
	supportsNoLazyFetch          bool
}

type gitFingerprint struct {
	path    string
	modTime int64
	size    int64
}

type gitCapabilities struct {
	version             string
	supportsNoLazyFetch bool
}

var (
	gitCapabilityCache sync.Map // gitFingerprint -> gitCapabilities
	gitProbeMu         sync.Mutex
)

func Open(ctx context.Context, trustedGit, root string) (*Repository, error) {
	if !filepath.IsAbs(trustedGit) || !filepath.IsAbs(root) {
		return nil, fmt.Errorf("%w: Git executable and repository root must be absolute", ErrUnsafe)
	}
	root, err := filepath.EvalSymlinks(root)
	if err != nil {
		return nil, err
	}
	repo := &Repository{git: trustedGit, root: root, gitDir: filepath.Join(root, ".git")}
	if err := repo.locateMetadata(); err != nil {
		return nil, err
	}
	capabilities, err := repo.probeGit(ctx)
	if err != nil {
		return nil, err
	}
	repo.Version = capabilities.version
	repo.supportsNoLazyFetch = capabilities.supportsNoLazyFetch
	if err := repo.checkLayout(); err != nil {
		return nil, err
	}
	if _, err := repo.checkConfig(ctx, false); err != nil {
		return nil, err
	}
	out, err := repo.inRepo(ctx, 1024, "rev-parse", "--show-object-format")
	if err != nil {
		return nil, err
	}
	repo.Format = strings.TrimSpace(string(out))
	if repo.Format != "sha1" && repo.Format != "sha256" {
		return nil, fmt.Errorf("%w: object format %q", ErrUnsafe, repo.Format)
	}
	return repo, nil
}

func (r *Repository) probeGit(ctx context.Context) (gitCapabilities, error) {
	info, err := os.Stat(r.git)
	if err != nil {
		return gitCapabilities{}, fmt.Errorf("%w: %w", ErrUnavailable, err)
	}
	key := gitFingerprint{path: r.git, modTime: info.ModTime().UnixNano(), size: info.Size()}
	if cached, ok := gitCapabilityCache.Load(key); ok {
		return cached.(gitCapabilities), nil
	}

	// Concurrent first opens of the same binary share the successful probe.
	gitProbeMu.Lock()
	defer gitProbeMu.Unlock()
	if cached, ok := gitCapabilityCache.Load(key); ok {
		return cached.(gitCapabilities), nil
	}

	version, err := r.run(ctx, 1024, "--version")
	if err != nil {
		return gitCapabilities{}, err
	}
	if !versionPattern.MatchString(strings.TrimSpace(string(version))) {
		return gitCapabilities{}, fmt.Errorf("%w: unrecognized Git version %q", ErrUnavailable, version)
	}
	// Probe the option itself rather than trusting a vendor-specific version string.
	_, err = r.run(ctx, 1024, "--no-lazy-fetch", "--version")
	if err != nil && !exitStatus(err, 129) {
		return gitCapabilities{}, err
	}
	capabilities := gitCapabilities{version: strings.TrimSpace(string(version)), supportsNoLazyFetch: err == nil}
	gitCapabilityCache.Store(key, capabilities)
	return capabilities, nil
}

// Discover stops at the nearest worktree, even when its metadata is unusable.
func Discover(ctx context.Context, trustedGit, dir string) (*Repository, error) {
	for part := range strings.SplitSeq(dir, string(filepath.Separator)) {
		if strings.EqualFold(part, ".git") {
			return nil, fmt.Errorf("%w: inside Git metadata", ErrUnsafe)
		}
	}
	for current := dir; ; current = filepath.Dir(current) {
		_, err := os.Lstat(filepath.Join(current, ".git"))
		if !errors.Is(err, fs.ErrNotExist) {
			return Open(ctx, trustedGit, current)
		}
		if _, err := os.Lstat(filepath.Join(current, "HEAD")); err == nil {
			if info, err := os.Lstat(filepath.Join(current, "objects")); err == nil && info.IsDir() {
				break
			}
		}
		if filepath.Dir(current) == current {
			break
		}
	}
	return nil, fmt.Errorf("%w: no enclosing Git worktree", ErrUnavailable)
}

func (r *Repository) locateMetadata() error {
	info, err := os.Lstat(r.gitDir)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		r.gitDir, err = metadataPath(r.gitDir, "gitdir: ")
		if err != nil {
			return err
		}
	}
	r.commonDir = r.gitDir
	common := filepath.Join(r.gitDir, "commondir")
	if _, err := os.Lstat(common); !errors.Is(err, fs.ErrNotExist) {
		r.commonDir, err = metadataPath(common, "")
		if err != nil {
			return err
		}
	}
	if r.gitDir != r.commonDir {
		backlink, err := metadataPath(filepath.Join(r.gitDir, "gitdir"), "")
		if err != nil || backlink != filepath.Join(r.root, ".git") {
			return fmt.Errorf("%w: linked worktree metadata does not point back to the selected root", ErrUnsafe)
		}
	}
	return nil
}

func metadataPath(file, prefix string) (string, error) {
	info, err := os.Lstat(file)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() || info.Size() > 4096 {
		return "", fmt.Errorf("%w: invalid Git pointer %q", ErrUnsafe, file)
	}
	data, err := os.ReadFile(file)
	if err != nil {
		return "", err
	}
	target, ok := strings.CutPrefix(strings.TrimRight(string(data), "\r\n"), prefix)
	if !ok || target == "" || strings.ContainsAny(target, "\r\n\x00") {
		return "", fmt.Errorf("%w: invalid Git pointer %q", ErrUnsafe, file)
	}
	if !filepath.IsAbs(target) {
		target = filepath.Join(filepath.Dir(file), target)
	}
	if resolved, err := filepath.EvalSymlinks(target); err != nil || resolved != target {
		return "", fmt.Errorf("%w: noncanonical Git metadata path %q", ErrUnsafe, target)
	}
	return target, nil
}

func (r *Repository) checkLayout() error {
	for _, group := range []struct {
		base  string
		names []string
		mode  fs.FileMode
	}{
		{base: r.commonDir, names: []string{".", "objects", "objects/info", "objects/pack", "refs"}, mode: fs.ModeDir},
		{base: r.commonDir, names: []string{"config"}, mode: 0},
		{base: r.gitDir, names: []string{"."}, mode: fs.ModeDir},
		{base: r.gitDir, names: []string{"HEAD"}, mode: 0},
	} {
		for _, name := range group.names {
			info, err := os.Lstat(filepath.Join(group.base, name))
			if err != nil {
				return fmt.Errorf("%w: Git metadata %s: %v", ErrUnsafe, name, err)
			}
			if info.Mode().Type() != group.mode {
				return fmt.Errorf("%w: unexpected Git metadata type at %s", ErrUnsafe, name)
			}
		}
	}
	if _, err := os.Lstat(filepath.Join(r.commonDir, "info/grafts")); !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("%w: unexpected Git metadata at info/grafts", ErrUnsafe)
	}
	return nil
}

func (r *Repository) checkConfig(ctx context.Context, worktree bool) ([]string, error) {
	out, err := r.inRepo(ctx, 1<<20, "config", "--includes", "--null", "--list")
	if err != nil {
		return nil, err
	}
	filters := []string{}
	seen := map[string]bool{}
	var bare bool
	for config := range strings.SplitSeq(string(out), "\x00") {
		key, value, hasValue := strings.Cut(config, "\n")
		switch {
		case key == "core.bare":
			switch strings.ToLower(value) {
			case "true", "yes", "on", "1":
				bare = true
			case "", "false", "no", "off", "0":
				bare = !hasValue
			default:
				return nil, fmt.Errorf("%w: invalid core.bare value", ErrUnsafe)
			}
		case key == "core.worktree":
			if !hasValue || !r.matchesWorktree(value) {
				return nil, fmt.Errorf("%w: core.worktree does not match the selected worktree", ErrUnsafe)
			}
		case worktree && strings.HasPrefix(key, "filter.") && !seen[key]:
			// Repository attributes can activate filters even with core.attributesFile disabled.
			setting := key[strings.LastIndexByte(key, '.')+1:]
			switch setting {
			case "clean", "process", "smudge":
				filters = append(filters, "-c", key+"=")
			case "required":
				filters = append(filters, "-c", key+"=false")
			}
			seen[key] = true
		}
	}
	if bare && r.gitDir == r.commonDir {
		return nil, fmt.Errorf("%w: bare repository", ErrUnsafe)
	}
	return filters, nil
}

func (r *Repository) matchesWorktree(value string) bool {
	if value == "" || r.gitDir == filepath.Join(r.root, ".git") {
		return false
	}
	if !filepath.IsAbs(value) {
		value = filepath.Join(r.gitDir, value)
	}
	resolved, err := filepath.EvalSymlinks(value)
	return err == nil && resolved == r.root
}

func (r *Repository) Resolve(ctx context.Context, revision string) (string, string, error) {
	ref := revision
	if ref == "" {
		ref = "HEAD"
	} else if !r.ValidOID(ref) {
		return "", "", fmt.Errorf("%w: expected a full %s commit ID", ErrUnavailable, r.Format)
	}
	return r.resolve(ctx, ref, revision)
}

// LastCommitForPath returns the most recent commit touching relPath at or before rev.
// If the repository is shallow and the resolved commit sits on a shallow graft boundary
// (its raw commit header records parents that are truncated in the shallow graph), it
// returns ErrShallowHistory so callers can degrade deterministically.
func (r *Repository) LastCommitForPath(ctx context.Context, rev, relPath string) (string, error) {
	if !r.ValidOID(rev) {
		return "", fmt.Errorf("%w: expected a full %s commit ID", ErrUnavailable, r.Format)
	}
	if !pathguard.Valid(relPath) || relPath == "." {
		return "", fmt.Errorf("%w: invalid repository path %q", ErrUnsafe, relPath)
	}
	out, err := r.inRepo(ctx, 4096, "log", "-n", "1", "--format=%H", rev, "--", relPath)
	if err != nil {
		return "", err
	}
	oid := strings.TrimSpace(string(out))
	if !r.ValidOID(oid) {
		return "", fmt.Errorf("%w: no commit found for %q at %s", ErrUnavailable, relPath, rev)
	}
	shallowOut, err := r.inRepo(ctx, 1024, "rev-parse", "--is-shallow-repository")
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(string(shallowOut)) == "true" {
		parentsOut, err := r.inRepo(ctx, 4096, "rev-list", "--parents", "-n", "1", oid)
		if err != nil {
			return "", err
		}
		if len(strings.Fields(string(parentsOut))) == 1 {
			rawCommit, err := r.inRepo(ctx, 64<<10, "cat-file", "-p", oid)
			if err != nil {
				return "", err
			}
			header, _, _ := bytes.Cut(rawCommit, []byte("\n\n"))
			if bytes.Contains(header, []byte("\nparent ")) {
				return "", fmt.Errorf("%w: %s is truncated at shallow boundary for %q", ErrShallowHistory, oid, relPath)
			}
		}
	}
	return oid, nil
}

// Branch returns an empty name for detached HEAD.
func (r *Repository) Branch(ctx context.Context) (string, error) {
	out, err := r.inRepo(ctx, 4096, "symbolic-ref", "--quiet", "--no-recurse", "HEAD")
	if exitStatus(err, 1) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	ref, ok := strings.CutPrefix(strings.TrimSpace(string(out)), "refs/heads/")
	if !ok || ref == "" {
		return "", fmt.Errorf("%w: HEAD points outside refs/heads", ErrUnsafe)
	}
	return ref, nil
}

func (r *Repository) Unborn(ctx context.Context) (bool, error) {
	branch, err := r.Branch(ctx)
	if err != nil || branch == "" {
		return false, err
	}
	_, err = r.inRepo(ctx, 1024, "show-ref", "--exists", "refs/heads/"+branch)
	if exitStatus(err, 2) {
		return true, nil
	}
	return false, err
}

func exitStatus(err error, code int) bool {
	var exit *exec.ExitError
	return errors.As(err, &exit) && exit.ExitCode() == code
}

func (r *Repository) resolve(ctx context.Context, ref, revision string) (string, string, error) {
	out, err := r.inRepo(ctx, 256, "rev-parse", "--verify", "--end-of-options", ref+"^{commit}")
	if err != nil {
		return "", "", err
	}
	commit := strings.TrimSpace(string(out))
	if !r.ValidOID(commit) || revision != "" && commit != revision {
		return "", "", fmt.Errorf("%w: revision did not resolve to the requested commit", ErrUnavailable)
	}
	out, err = r.inRepo(ctx, 256, "rev-parse", "--verify", "--end-of-options", commit+"^{tree}")
	if err != nil {
		return "", "", err
	}
	tree := strings.TrimSpace(string(out))
	if !r.ValidOID(tree) {
		return "", "", fmt.Errorf("%w: invalid root tree ID", ErrUnavailable)
	}
	return commit, tree, nil
}

func (r *Repository) ValidOID(id string) bool {
	size := 40
	if r.Format == "sha256" {
		size = 64
	}
	return len(id) == size && strings.Trim(id, "0123456789abcdef") == ""
}

func (r *Repository) Tree(ctx context.Context, oid string, limit int) ([]byte, error) {
	if !r.ValidOID(oid) {
		return nil, fmt.Errorf("%w: invalid tree ID", ErrUnavailable)
	}
	return r.inRepo(ctx, limit, "ls-tree", "-z", oid, "--")
}

func (r *Repository) Blob(ctx context.Context, oid string, limit int) ([]byte, error) {
	if !r.ValidOID(oid) {
		return nil, fmt.Errorf("%w: invalid blob ID", ErrUnavailable)
	}
	return r.inRepo(ctx, limit, "cat-file", "blob", oid)
}

func (r *Repository) Root() string { return r.root }

func (r *Repository) OpenWorktree(ctx context.Context, root string) (*Repository, error) {
	real, err := filepath.EvalSymlinks(root)
	if err != nil {
		return nil, err
	}
	if !utf8.ValidString(real) {
		return nil, fmt.Errorf("%w: resolved worktree path must be UTF-8", ErrUnsafe)
	}
	for part := range strings.SplitSeq(real, string(filepath.Separator)) {
		if strings.EqualFold(part, ".git") {
			return nil, fmt.Errorf("%w: inside Git metadata", ErrUnsafe)
		}
	}
	return Open(ctx, r.git, real)
}

func (r *Repository) IsMetadata(dir string) bool {
	for _, base := range []string{r.gitDir, r.commonDir} {
		rel, err := filepath.Rel(base, dir)
		if err == nil && rel != ".." && !strings.HasPrefix(rel, "../") {
			return true
		}
	}
	return false
}

func (r *Repository) IndexGitlinks(ctx context.Context) (map[string]string, error) {
	data, err := r.inRepo(ctx, 8<<20, "ls-files", "--cached", "--stage", "-z", "--")
	if err != nil {
		return nil, err
	}
	links := map[string]string{}
	for len(data) != 0 {
		record, rest, terminated := bytes.Cut(data, []byte{0})
		meta, rawName, found := bytes.Cut(record, []byte{'\t'})
		if !terminated || !found {
			return nil, fmt.Errorf("%w: invalid Git index record", ErrUnavailable)
		}
		data = rest
		if !bytes.HasPrefix(meta, []byte("160000 ")) {
			continue
		}
		fields := strings.Fields(string(meta))
		name := string(rawName)
		if len(fields) != 3 || !pathguard.Valid(name) || name == "." {
			return nil, fmt.Errorf("%w: invalid Gitlink index record", ErrUnavailable)
		}
		oid := fields[1]
		if !r.ValidOID(oid) {
			return nil, fmt.Errorf("%w: invalid Gitlink object ID", ErrUnavailable)
		}
		if fields[2] != "0" {
			oid = ""
		}
		links[name] = oid
	}
	return links, nil
}

func (r *Repository) WorktreeStatus(ctx context.Context) ([]byte, error) {
	if err := r.checkLayout(); err != nil {
		return nil, err
	}
	filters, err := r.checkConfig(ctx, true)
	if err != nil {
		return nil, err
	}
	args := []string{"status", "--porcelain=v2", "-z", "--untracked-files=all", "--ignore-submodules=all"}
	return r.inRepo(ctx, 1<<20, append(filters, args...)...)
}

func (r *Repository) repoArgs(args ...string) []string {
	prefix := []string{
		"--no-pager", "--git-dir=" + r.gitDir, "--work-tree=" + r.root,
		"-c", "core.fsmonitor=false", "-c", "core.untrackedCache=false",
		"-c", "submodule.recurse=false", "-c", "core.hooksPath=/dev/null",
		"-c", "core.attributesFile=/dev/null",
	}
	if r.supportsNoLazyFetch {
		prefix = append(prefix, "--no-lazy-fetch")
	}
	return append(prefix, args...)
}

func (r *Repository) command(ctx context.Context, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, r.git, args...)
	cmd.Dir = "/"
	cmd.Env = []string{
		"PATH=/usr/bin:/bin", "LC_ALL=C", "GIT_ATTR_NOSYSTEM=1",
		"GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_SYSTEM=/dev/null", "GIT_CONFIG_GLOBAL=/dev/null",
		"GIT_OPTIONAL_LOCKS=0", "GIT_TERMINAL_PROMPT=0", "GIT_NO_REPLACE_OBJECTS=1",
		"GIT_NO_LAZY_FETCH=1", "GIT_ALLOW_PROTOCOL=", "GIT_PROTOCOL_FROM_USER=0",
	}
	return cmd
}

func (r *Repository) inRepo(ctx context.Context, limit int, args ...string) ([]byte, error) {
	return r.run(ctx, limit, r.repoArgs(args...)...)
}

func (r *Repository) run(ctx context.Context, limit int, args ...string) ([]byte, error) {
	child, cancel := context.WithCancel(ctx)
	defer cancel()
	cmd := r.command(child, args...)
	stdout := &limitedBuffer{remaining: limit, cancel: cancel}
	stderr := &limitedBuffer{remaining: 16 << 10, cancel: cancel}
	cmd.Stdout, cmd.Stderr = stdout, stderr
	err := cmd.Run()
	switch {
	case ctx.Err() != nil:
		return nil, ctx.Err()
	case stdout.exceeded || stderr.exceeded:
		return nil, ErrLimit
	case err != nil:
		return nil, fmt.Errorf("%w: %w: %s", ErrUnavailable, err, strings.TrimSpace(stderr.buf.String()))
	default:
		return stdout.buf.Bytes(), nil
	}
}

type limitedBuffer struct {
	buf       bytes.Buffer
	remaining int
	exceeded  bool
	cancel    context.CancelFunc
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	if len(p) > b.remaining {
		b.exceeded = true
		b.cancel()
		return 0, ErrLimit
	}
	b.remaining -= len(p)
	return b.buf.Write(p)
}
