package cli

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"slices"
	"strings"
	"time"

	"ket/internal/gitlocal"
	"ket/internal/pathguard"
	"ket/internal/snapshot"
)

type tableImpactResult struct {
	Extraction       string             `json:"extraction"`
	ImpactAssessment string             `json:"impact_assessment"`
	Coverage         string             `json:"coverage"`
	Repositories     []scanRepository   `json:"repositories"`
	Tables           []tableImpactEntry `json:"tables"`
	UnknownTables    []unknownTableFile `json:"unknown_tables"`
	Limits           scanLimits         `json:"limits"`
	Omitted          []scanOmission     `json:"omitted"`
	Limitations      []string           `json:"limitations"`
}

type tableImpactEntry struct {
	Name             string                  `json:"name"`
	Declared         bool                    `json:"declared"`
	ContractID       *string                 `json:"contract_id"`
	Owners           []string                `json:"owners"`
	Extraction       string                  `json:"extraction"`
	ImpactAssessment string                  `json:"impact_assessment"`
	SourceFiles      []tableImpactSourceFile `json:"source_files"`
	Repositories     []string                `json:"repositories"`
	MatchCount       int                     `json:"match_count"`
	Matches          []scanTableMatch        `json:"matches"`
}

type tableImpactSourceFile struct {
	Path    string   `json:"path"`
	OldPath string   `json:"old_path,omitempty"`
	Change  string   `json:"change"`
	Sides   []string `json:"sides"`
}

type unknownTableFile struct {
	Path    string   `json:"path"`
	OldPath string   `json:"old_path,omitempty"`
	Change  string   `json:"change"`
	Sides   []string `json:"sides"`
	Reason  string   `json:"reason"`
}

func (cfg configuration) hasTableSources() bool {
	return cfg.Scan != nil && len(cfg.Scan.TableSources) > 0
}

func (a *invocation) validateTableImpactFlags(cfg configuration) bool {
	for _, id := range a.searchRepos {
		if _, ok := cfg.repository(id); !ok {
			a.problem(1, "KET_REPOSITORY_UNKNOWN", configFile, fmt.Errorf("undeclared repository %q", id))
			return false
		}
	}
	for _, id := range sortedKeys(a.repoRevs) {
		if _, ok := cfg.repository(id); !ok {
			a.problem(1, "KET_REPOSITORY_UNKNOWN", configFile, fmt.Errorf("undeclared repository %q", id))
			return false
		}
	}
	return true
}

type tableSourceChange struct {
	path         string
	oldPath      string
	change       string
	netChange    string
	kinds        []string
	readOldPaths map[string]bool
	readNewPaths map[string]bool
}

func collectTableSourceChanges(repoID string, cfg configuration, changes []gitlocal.Change) []*tableSourceChange {
	byPath := map[string]*tableSourceChange{}
	for _, ch := range changes {
		if ch.Gitlink {
			continue
		}
		if ch.Path == "." || !pathguard.Valid(ch.Path) {
			continue
		}
		if ch.OldPath != "" && (ch.OldPath == "." || !pathguard.Valid(ch.OldPath)) {
			continue
		}
		matchesNew := cfg.isTableSource(repoID, ch.Path)
		matchesOld := ch.OldPath != "" && cfg.isTableSource(repoID, ch.OldPath)
		if !matchesNew && !matchesOld {
			continue
		}
		entry, exists := byPath[ch.Path]
		if !exists {
			entry = &tableSourceChange{
				path:         ch.Path,
				readOldPaths: map[string]bool{},
				readNewPaths: map[string]bool{},
			}
			byPath[ch.Path] = entry
		}
		if ch.OldPath != "" && entry.oldPath == "" {
			entry.oldPath = ch.OldPath
		}
		if !slices.Contains(entry.kinds, ch.Kind) {
			entry.kinds = append(entry.kinds, ch.Kind)
		}
		if ch.Source == "net" || ch.Source == "untracked" || ch.Source == "commit_range" {
			entry.netChange = ch.Kind
		}
		switch ch.Kind {
		case "A":
			entry.readNewPaths[ch.Path] = true
		case "D":
			entry.readOldPaths[ch.Path] = true
		case "R":
			entry.readOldPaths[ch.OldPath] = true
			entry.readNewPaths[ch.Path] = true
		default: // M, T, U
			entry.readOldPaths[ch.Path] = true
			entry.readNewPaths[ch.Path] = true
		}
	}

	result := make([]*tableSourceChange, 0, len(byPath))
	for _, key := range sortedKeys(byPath) {
		entry := byPath[key]
		slices.Sort(entry.kinds)
		switch {
		case entry.netChange != "":
			entry.change = entry.netChange
		case len(entry.kinds) > 0:
			entry.change = entry.kinds[0]
		}
		result = append(result, entry)
	}
	return result
}

func selectImpactSearchRepositories(cfg configuration, diffRepoID string, filter []string) []repository {
	if len(filter) > 0 {
		return selectTargetRepositories(cfg, filter)
	}
	var selected []repository
	for _, repo := range cfg.Repositories {
		if repo.ID == diffRepoID {
			continue
		}
		selected = append(selected, repo)
	}
	slices.SortFunc(selected, func(x, y repository) int {
		return strings.Compare(x.ID, y.ID)
	})
	return selected
}

// analyzeTableImpact extracts table names from diffed files matching scan.table_sources
// and scans target repositories at fixed commits for cross-repo references.
// Reusable by both `ket impact` and `ket validate` PR mode.
func (a *invocation) analyzeTableImpact(
	p *project,
	cfg configuration,
	tree *snapshot.GitTreeReader,
	analysis impactAnalysis,
) *tableImpactResult {
	if !cfg.hasTableSources() || analysis.repo == nil {
		return nil
	}
	extractor, err := compileTableExtractor(cfg.Scan)
	if err != nil {
		a.problem(2, "KET_CONFIG_INVALID", configFile, err)
		return nil
	}
	contracts, ok := a.loadContracts(tree, cfg)
	if !ok {
		return nil
	}
	contractByTable := indexContractsByTable(contracts)
	capOwners := make(map[string][]string, len(cfg.Capabilities))
	for _, capDef := range cfg.Capabilities {
		capOwners[capDef.ID] = capDef.Owners
	}

	limits := cfg.scanLimits()
	out := &tableImpactResult{
		Extraction:       "heuristic",
		ImpactAssessment: "UNDETERMINED",
		Coverage:         "PARTIAL",
		Repositories:     []scanRepository{},
		Tables:           []tableImpactEntry{},
		UnknownTables:    []unknownTableFile{},
		Limits:           limits,
		Omitted:          []scanOmission{},
		Limitations:      slices.Clone(scanLimitations),
	}

	ctx, cancel := context.WithTimeout(a, 5*time.Minute)
	defer cancel()

	pinnedRepos := map[string]*gitlocal.Repository{analysis.repoID: analysis.repo}
	resolvedRevs := map[string]bool{}
	var res *resolver

	sourceChanges := collectTableSourceChanges(analysis.repoID, cfg, analysis.changes)
	if len(sourceChanges) == 0 {
		a.validateExplicitRevs(ctx, p, cfg, nil, pinnedRepos, resolvedRevs)
		return out
	}

	var baseReader *snapshot.GitTreeReader
	var newReader snapshot.SnapshotReader
	var wtCloser func() error
	defer func() {
		if wtCloser != nil {
			_ = wtCloser()
		}
	}()

	needOld, needNew := false, false
	for _, sc := range sourceChanges {
		if len(sc.readOldPaths) > 0 {
			needOld = true
		}
		if len(sc.readNewPaths) > 0 {
			needNew = true
		}
	}

	if needOld {
		baseReader, err = snapshot.OpenGitTree(ctx, analysis.repo, analysis.repoID, analysis.base, ".")
		if err != nil {
			a.problem(2, "KET_GIT_REV_UNAVAILABLE", "", fmt.Errorf("repository %q base tree: %w", analysis.repoID, err))
			return out
		}
	}
	newSideLabel := "head"
	if needNew {
		if a.scanWorktree {
			newSideLabel = "worktree"
			wt, wtErr := snapshot.OpenWorktree(ctx, analysis.repo, analysis.repoID, ".")
			if wtErr != nil {
				a.problem(2, "KET_IMPACT_INCOMPLETE", "", fmt.Errorf("repository %q worktree: %w", analysis.repoID, wtErr))
				return out
			}
			newReader = wt
			wtCloser = wt.Close
		} else {
			headTree, headErr := snapshot.OpenGitTree(ctx, analysis.repo, analysis.repoID, analysis.head, ".")
			if headErr != nil {
				a.problem(2, "KET_GIT_REV_UNAVAILABLE", "", fmt.Errorf("repository %q head tree: %w", analysis.repoID, headErr))
				return out
			}
			newReader = headTree
		}
	}

	readLimit := int(min(limits.MaxFileBytes, 4<<20))
	if readLimit <= 0 {
		readLimit = defaultScanMaxFileBytes
	}

	readAndExtract := func(r snapshot.SnapshotReader, filePath string) ([]string, string, bool) {
		if r == nil {
			return nil, "unreadable", false
		}
		content, readErr := r.ReadFileLimit(ctx, filePath, readLimit)
		if readErr != nil {
			switch {
			case errors.Is(readErr, fs.ErrNotExist):
				return nil, "", false
			case errors.Is(readErr, snapshot.ErrLimit):
				return nil, "max_file_bytes", false
			case errors.Is(readErr, snapshot.ErrNotFile):
				return nil, "not_regular_file", false
			default:
				return nil, "unreadable", false
			}
		}
		if !isTextContent(content.Bytes) {
			return nil, "binary_file", false
		}
		return extractor.extractTables(content.Bytes), "", true
	}

	canonicalByLower := map[string]string{}
	canonicalTableName := func(raw string) string {
		lower := strings.ToLower(raw)
		if ce, declared := contractByTable[lower]; declared {
			return ce.canonicalName
		}
		if existing, exists := canonicalByLower[lower]; exists {
			return existing
		}
		canonicalByLower[lower] = raw
		return raw
	}

	type sourceRecordKey struct {
		path, oldPath, change string
	}
	tableSourcesMap := map[string]map[sourceRecordKey]map[string]bool{}

	for _, sc := range sourceChanges {
		fileTables := map[string]map[string]bool{}
		inspectedSides := map[string]bool{}
		failedSides := map[string]bool{}
		var failureReason string

		for _, oldPath := range sortedKeys(sc.readOldPaths) {
			tables, reason, ok := readAndExtract(baseReader, oldPath)
			if ok {
				inspectedSides["base"] = true
				for _, rawTbl := range tables {
					tbl := canonicalTableName(rawTbl)
					if fileTables[tbl] == nil {
						fileTables[tbl] = map[string]bool{}
					}
					fileTables[tbl]["base"] = true
				}
			} else if reason != "" {
				inspectedSides["base"] = true
				failedSides["base"] = true
				if failureReason == "" {
					failureReason = reason
				}
			}
		}

		for _, newPath := range sortedKeys(sc.readNewPaths) {
			tables, reason, ok := readAndExtract(newReader, newPath)
			if ok {
				inspectedSides[newSideLabel] = true
				for _, rawTbl := range tables {
					tbl := canonicalTableName(rawTbl)
					if fileTables[tbl] == nil {
						fileTables[tbl] = map[string]bool{}
					}
					fileTables[tbl][newSideLabel] = true
				}
			} else if reason != "" {
				inspectedSides[newSideLabel] = true
				failedSides[newSideLabel] = true
				if failureReason == "" {
					failureReason = reason
				}
			}
		}

		if failureReason != "" {
			sides := sortedKeys(failedSides)
			if sides == nil {
				sides = []string{}
			}
			out.UnknownTables = append(out.UnknownTables, unknownTableFile{
				Path:    sc.path,
				OldPath: sc.oldPath,
				Change:  sc.change,
				Sides:   sides,
				Reason:  failureReason,
			})
			a.review(
				"KET_IMPACT_TABLE_UNKNOWN",
				sc.path,
				fmt.Sprintf("changed table source %q could not be fully inspected (%s)", sc.path, failureReason),
			)
		} else if len(fileTables) == 0 {
			sides := sortedKeys(inspectedSides)
			if sides == nil {
				sides = []string{}
			}
			out.UnknownTables = append(out.UnknownTables, unknownTableFile{
				Path:    sc.path,
				OldPath: sc.oldPath,
				Change:  sc.change,
				Sides:   sides,
				Reason:  "no_table_extracted",
			})
			a.review(
				"KET_IMPACT_TABLE_UNKNOWN",
				sc.path,
				fmt.Sprintf("changed table source %q yielded no extractable table names (no_table_extracted)", sc.path),
			)
		}
		if len(fileTables) == 0 {
			continue
		}

		recKey := sourceRecordKey{path: sc.path, oldPath: sc.oldPath, change: sc.change}
		for tbl, sides := range fileTables {
			if tableSourcesMap[tbl] == nil {
				tableSourcesMap[tbl] = map[sourceRecordKey]map[string]bool{}
			}
			if tableSourcesMap[tbl][recKey] == nil {
				tableSourcesMap[tbl][recKey] = map[string]bool{}
			}
			for s := range sides {
				tableSourcesMap[tbl][recKey][s] = true
			}
		}
	}

	extractedTables := sortedKeys(tableSourcesMap)
	var matchesByTable map[string][]scanTableMatch

	if len(extractedTables) > 0 {
		targetRepos := selectImpactSearchRepositories(cfg, analysis.repoID, a.searchRepos)
		res = a.resolver(p, cfg)
		states, omitted := a.planScanRepositories(ctx, cfg, res, targetRepos, limits)
		for _, st := range states {
			resolvedRevs[st.summary.RepositoryID] = true
		}
		matchesByTable = a.scanPlannedRepositories(ctx, cfg, extractor, states, extractedTables, limits, &omitted)
		sortScanOmissions(omitted)

		repoSummaries := make([]scanRepository, 0, len(states))
		for _, st := range states {
			repoSummaries = append(repoSummaries, st.summary)
		}
		out.Repositories = repoSummaries
		out.Omitted = omitted
	}

	for _, tblName := range extractedTables {
		matches := matchesByTable[tblName]
		if matches == nil {
			matches = []scanTableMatch{}
		}
		sortScanTableMatches(matches)

		repoSet := map[string]bool{}
		totalCount := 0
		for _, m := range matches {
			repoSet[m.RepositoryID] = true
			totalCount += m.Count
		}
		matchedRepos := sortedKeys(repoSet)
		if matchedRepos == nil {
			matchedRepos = []string{}
		}

		srcFiles := make([]tableImpactSourceFile, 0, len(tableSourcesMap[tblName]))
		for rk, sidesMap := range tableSourcesMap[tblName] {
			srcFiles = append(srcFiles, tableImpactSourceFile{
				Path:    rk.path,
				OldPath: rk.oldPath,
				Change:  rk.change,
				Sides:   sortedKeys(sidesMap),
			})
		}
		slices.SortFunc(srcFiles, func(x, y tableImpactSourceFile) int {
			return cmp.Or(
				strings.Compare(x.Path, y.Path),
				strings.Compare(x.OldPath, y.OldPath),
				strings.Compare(x.Change, y.Change),
			)
		})

		entry := tableImpactEntry{
			Name:             tblName,
			Declared:         false,
			ContractID:       nil,
			Owners:           []string{},
			Extraction:       "heuristic",
			ImpactAssessment: "UNDETERMINED",
			SourceFiles:      srcFiles,
			Repositories:     matchedRepos,
			MatchCount:       totalCount,
			Matches:          matches,
		}
		if ce, declared := contractByTable[strings.ToLower(tblName)]; declared {
			cid := ce.contract.ID
			entry.Declared = true
			entry.ContractID = &cid
			entry.Owners = resolveTableOwners(ce.contract, capOwners)
		}
		out.Tables = append(out.Tables, entry)
	}

	slices.SortFunc(out.UnknownTables, func(x, y unknownTableFile) int {
		return cmp.Or(strings.Compare(x.Path, y.Path), strings.Compare(x.OldPath, y.OldPath))
	})
	a.validateExplicitRevs(ctx, p, cfg, res, pinnedRepos, resolvedRevs)
	return out
}

func (a *invocation) validateExplicitRevs(
	ctx context.Context,
	p *project,
	cfg configuration,
	res *resolver,
	pinnedRepos map[string]*gitlocal.Repository,
	alreadyResolved map[string]bool,
) {
	if len(a.repoRevs) == 0 {
		return
	}
	if res == nil {
		res = a.resolver(p, cfg)
	}
	for _, repoID := range sortedKeys(a.repoRevs) {
		if alreadyResolved[repoID] {
			continue
		}
		decl, ok := cfg.repository(repoID)
		if !ok {
			continue
		}
		reqRev := a.repoRevs[repoID]
		var repo *gitlocal.Repository
		var source string
		var locErr error
		if pinned := pinnedRepos[repoID]; pinned != nil {
			repo = pinned
			source = "pinned"
		} else {
			repo, source, locErr = res.locate(decl)
		}
		if locErr != nil {
			a.problem(2, "KET_REPOSITORY_MAPPING_INVALID", configFile,
				fmt.Errorf("repository %q (%s): %v", decl.ID, source, locErr))
			continue
		}
		if repo == nil {
			a.problem(2, "KET_REPOSITORY_MAPPING_REQUIRED", configFile,
				fmt.Errorf("repository %q requires local binding for --rev %s", decl.ID, reqRev))
			continue
		}
		if _, _, revErr := repo.Resolve(ctx, reqRev); revErr != nil {
			a.problem(2, "KET_GIT_REV_UNAVAILABLE", "",
				fmt.Errorf("repository %q revision %q: %w", decl.ID, reqRev, revErr))
		}
	}
}

func resolveTableOwners(contract dataContract, capOwners map[string][]string) []string {
	seen := map[string]bool{}
	for _, owner := range contract.Owners {
		if strings.TrimSpace(owner) != "" {
			seen[owner] = true
		}
	}
	if len(seen) == 0 {
		for _, capID := range contract.Capabilities {
			for _, owner := range capOwners[capID] {
				if strings.TrimSpace(owner) != "" {
					seen[owner] = true
				}
			}
		}
	}
	if len(seen) == 0 {
		return []string{}
	}
	return sortedKeys(seen)
}

func formatTableImpactText(ti *tableImpactResult) string {
	if ti == nil || (len(ti.Tables) == 0 && len(ti.UnknownTables) == 0) {
		return ""
	}
	var b strings.Builder
	fmt.Fprintf(&b, "\nTable impact (extraction=%s, impact_assessment=%s, coverage=%s):\n",
		ti.Extraction, ti.ImpactAssessment, ti.Coverage)
	for _, t := range ti.Tables {
		contractLabel := "none"
		if t.ContractID != nil {
			contractLabel = *t.ContractID
		}
		ownersLabel := "none"
		if len(t.Owners) > 0 {
			ownersLabel = strings.Join(t.Owners, ",")
		}
		fmt.Fprintf(&b, "  - table %s (contract=%s, owners=%s, matches=%d)\n",
			t.Name, contractLabel, ownersLabel, t.MatchCount)
		for _, m := range t.Matches {
			fmt.Fprintf(&b, "      match %s:%s:%d [%s] count=%d\n",
				m.RepositoryID, m.Path, m.Line, m.Classification, m.Count)
		}
	}
	if len(ti.UnknownTables) > 0 {
		fmt.Fprintln(&b, "\nUnknown table sources (REVIEW_REQUIRED):")
		for _, u := range ti.UnknownTables {
			fmt.Fprintf(&b, "  - %s (%s, %s)\n", u.Path, u.Change, u.Reason)
		}
	}
	if len(ti.Repositories) > 0 {
		fmt.Fprintln(&b, "\nSearched repositories:")
		for _, r := range ti.Repositories {
			if r.Scanned && r.Revision != nil {
				status := "complete"
				if !r.Complete {
					status = "incomplete (" + r.Reason + ")"
				}
				fmt.Fprintf(&b, "  - %s\t%s\t%s\tfiles=%d\n", r.RepositoryID, *r.Revision, status, r.FilesScanned)
			} else {
				fmt.Fprintf(&b, "  - %s\tunscanned (%s)\n", r.RepositoryID, r.Reason)
			}
		}
	}
	return b.String()
}
