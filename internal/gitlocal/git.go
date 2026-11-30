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

	"ket/internal/pathguard"
)

var (
	ErrUnavailable = errors.New("local Git operation unavailable")
	ErrUnsafe      = errors.New("unsupported Git repository or configuration")
	ErrLimit       = errors.New("Git output exceeds byte limit")
	versionPattern = regexp.MustCompile(`^git version ([0-9]+\.[0-9]+\.[0-9]+)`)
)

type Repository struct {
	git, root, gitDir string
	Format, Version   string
}

func Open(ctx context.Context, trustedGit, root string) (*Repository, error) {
	if !filepath.IsAbs(trustedGit) || !filepath.IsAbs(root) {
		return nil, fmt.Errorf("%w: Git executable and repository root must be absolute", ErrUnsafe)
	}
	root, err := filepath.EvalSymlinks(root)
	if err != nil {
		return nil, err
	}
	repo := &Repository{git: trustedGit, root: root, gitDir: filepath.Join(root, ".git")}
	version, err := repo.run(ctx, 1024, "--version")
	if err != nil {
		return nil, err
	}
	if !versionPattern.MatchString(strings.TrimSpace(string(version))) {
		return nil, fmt.Errorf("%w: unrecognized Git version %q", ErrUnavailable, version)
	}
	repo.Version = strings.TrimSpace(string(version))
	// Probe the option itself rather than trusting a vendor-specific version string.
	if _, err := repo.run(ctx, 1024, "--no-lazy-fetch", "--version"); err != nil {
		return nil, fmt.Errorf("Git requires --no-lazy-fetch (Git 2.45 or compatible): %w", err)
	}
	if err := repo.checkLayout(); err != nil {
		return nil, err
	}
	if err := repo.checkConfig(ctx, false); err != nil {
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

func (r *Repository) checkLayout() error {
	for _, group := range []struct {
		names []string
		mode  fs.FileMode
	}{
		{names: []string{".", "objects", "objects/info", "objects/pack", "refs"}, mode: fs.ModeDir},
		{names: []string{"config", "HEAD"}, mode: 0},
	} {
		for _, name := range group.names {
			info, err := os.Lstat(filepath.Join(r.gitDir, name))
			if err != nil {
				return fmt.Errorf("%w: Git metadata %s: %v", ErrUnsafe, name, err)
			}
			if info.Mode().Type() != group.mode {
				return fmt.Errorf("%w: unexpected Git metadata type at %s", ErrUnsafe, name)
			}
		}
	}
	for _, name := range []string{"commondir", "objects/info/alternates", "info/grafts"} {
		_, err := os.Lstat(filepath.Join(r.gitDir, name))
		if !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("%w: unexpected Git metadata at %s", ErrUnsafe, name)
		}
	}
	return nil
}

func (r *Repository) checkConfig(ctx context.Context, worktree bool) error {
	args := []string{"config", "--file", filepath.Join(r.gitDir, "config"), "--no-includes", "--null", "--list"}
	out, err := r.run(ctx, 1<<20, args...)
	if err != nil {
		return err
	}
	for config := range strings.SplitSeq(string(out), "\x00") {
		key, _, _ := strings.Cut(config, "\n")
		key = strings.ToLower(key)
		switch {
		case key == "include.path", strings.HasPrefix(key, "includeif."),
			key == "core.worktree", key == "extensions.worktreeconfig":
			return fmt.Errorf("%w: %s", ErrUnsafe, key)
		case worktree && strings.HasPrefix(key, "filter."):
			return fmt.Errorf("%w: external filter configuration (%s)", ErrUnsafe, key)
		}
	}
	return nil
}

func (r *Repository) Resolve(ctx context.Context, revision string) (string, string, error) {
	ref := revision
	if ref == "" {
		ref = "HEAD"
	} else if !r.ValidOID(ref) {
		return "", "", fmt.Errorf("%w: expected a full %s commit ID", ErrUnavailable, r.Format)
	}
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
	if err := r.checkConfig(ctx, true); err != nil {
		return nil, err
	}
	args := []string{"status", "--porcelain=v2", "-z", "--untracked-files=all", "--ignore-submodules=all"}
	return r.inRepo(ctx, 1<<20, args...)
}

func (r *Repository) inRepo(ctx context.Context, limit int, args ...string) ([]byte, error) {
	prefix := []string{
		"--no-lazy-fetch", "--no-pager", "--git-dir=" + r.gitDir, "--work-tree=" + r.root,
		"-c", "core.fsmonitor=false", "-c", "core.untrackedCache=false",
		"-c", "submodule.recurse=false", "-c", "core.hooksPath=/dev/null",
		"-c", "core.attributesFile=/dev/null",
	}
	return r.run(ctx, limit, append(prefix, args...)...)
}

func (r *Repository) run(ctx context.Context, limit int, args ...string) ([]byte, error) {
	child, cancel := context.WithCancel(ctx)
	defer cancel()
	cmd := exec.CommandContext(child, r.git, args...)
	cmd.Dir = "/"
	cmd.Env = []string{
		"PATH=/usr/bin:/bin", "LC_ALL=C", "GIT_ATTR_NOSYSTEM=1",
		"GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_SYSTEM=/dev/null", "GIT_CONFIG_GLOBAL=/dev/null",
		"GIT_OPTIONAL_LOCKS=0", "GIT_TERMINAL_PROMPT=0", "GIT_NO_REPLACE_OBJECTS=1",
		"GIT_NO_LAZY_FETCH=1", "GIT_ALLOW_PROTOCOL=", "GIT_PROTOCOL_FROM_USER=0",
	}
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
		return nil, fmt.Errorf("%w: %v: %s", ErrUnavailable, err, strings.TrimSpace(stderr.buf.String()))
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
