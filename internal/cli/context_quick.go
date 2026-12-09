package cli

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"ket/internal/pathguard"
)

func (s *contextSelection) seedFromFiles() []taskRecord {
	cfg := s.fixed.cfg
	if s.repoID == "" {
		if len(cfg.Repositories) != 1 {
			s.problem(2, "KET_INPUT_REQUIRED", "", errors.New("select a declared repository with --repo ID"))
			return nil
		}
		s.repoID = cfg.Repositories[0].ID
	}
	entry, ok := cfg.repository(s.repoID)
	if !ok {
		s.problem(1, "KET_REPOSITORY_UNKNOWN", configFile, fmt.Errorf("undeclared repository %q", s.repoID))
		return nil
	}
	s.quickRepoID = entry.ID
	resolver := s.resolver(s.project, cfg)
	if !resolver.checkOverrides() {
		return nil
	}

	mapped := map[string]bool{}
	if s.mode == "worktree" || s.mode == "range" {
		s.collectChangedFiles(resolver, entry, mapped)
	} else {
		for _, input := range s.contextFiles {
			name := strings.ReplaceAll(input, "\\", "/")
			for strings.HasPrefix(name, "./") {
				name = strings.TrimPrefix(name, "./")
			}
			if name == "." || !pathguard.Valid(name) {
				s.problem(2, "KET_INPUT_REQUIRED", "", fmt.Errorf("invalid repository-relative path %q", input))
				return nil
			}
			mapped[name] = false
		}
	}
	if s.code != 0 || len(mapped) == 0 {
		return nil
	}
	s.targetFiles = sortedKeys(mapped)
	candidates, err := matchImpacts(entry.ID, cfg.ImpactRules, s.targetFiles, mapped)
	if err != nil {
		s.problem(2, "KET_IMPACT_INCOMPLETE", "", err)
		return nil
	}
	for _, name := range s.targetFiles {
		if !mapped[name] {
			s.unmappedFiles = append(s.unmappedFiles, name)
		}
	}
	if len(s.unmappedFiles) != 0 {
		s.limited = true
	}
	if len(candidates) == 0 {
		return nil
	}
	association := taskRecord{Capabilities: []string{}, Contracts: []string{}}
	for _, candidate := range candidates {
		switch candidate.Type {
		case "capability":
			association.Capabilities = append(association.Capabilities, candidate.ID)
		case "contract":
			association.Contracts = append(association.Contracts, candidate.ID)
		}
	}
	return []taskRecord{association}
}

func (s *contextSelection) collectChangedFiles(resolver *resolver, entry repository, paths map[string]bool) {
	repo, source, err := resolver.locate(entry)
	if err != nil || repo == nil {
		message := fmt.Sprintf("repository %q needs a valid local worktree. Use ket repo bind or --repo-path", entry.ID)
		if err != nil {
			message += fmt.Sprintf(" (%s: %v)", source, err)
		}
		s.problem(2, "KET_REPOSITORY_MAPPING_REQUIRED", configFile, errors.New(message))
		return
	}
	ctx, cancel := context.WithTimeout(s, 60*time.Second)
	defer cancel()
	var base, head string
	if s.mode == "range" {
		var ok bool
		base, head, ok = s.codeEndpoints(ctx, repo)
		s.quickBaseSHA, s.quickHeadSHA = base, head
		if !ok {
			return
		}
	} else {
		head, err = repo.ResolveCode(ctx, "")
		if err != nil {
			s.problem(2, "KET_GIT_REV_UNAVAILABLE", "", fmt.Errorf("code head for %q: %w", entry.ID, err))
			return
		}
		base = head
	}
	changes, err := repo.Changes(ctx, base, head, s.scanWorktree)
	if err != nil {
		s.problem(2, "KET_IMPACT_INCOMPLETE", "", fmt.Errorf("repository %q: %w", entry.ID, err))
		return
	}
	prefix := s.fixed.reader.Identity().Prefix
	for _, change := range changes {
		for _, name := range changePaths(change) {
			if name == "." || !pathguard.Valid(name) {
				s.problem(2, "KET_IMPACT_INCOMPLETE", "", fmt.Errorf("unsupported changed path %q", name))
				return
			}
			if !isManagedKnowledgePath(prefix, entry, s.fixed.cfg, name) {
				paths[name] = false
			}
		}
	}
}
