package cli

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"ket/internal/gitlocal"
)

var scanLimitations = []string{
	"Static identifier scan only; coverage is always PARTIAL.",
	"Dynamic SQL constructed at runtime (string concatenation, templates, variables) may not be detected.",
	"Database views, triggers, and stored procedures are not resolved across database catalogs.",
	"External sync pipelines, ETL jobs, and reporting jobs outside declared repositories are not inspected.",
	"ORM mappings, query builders, and generated models may obscure read/write roles or table names.",
}

// Reusable flag.Value types for repeatable CLI options.

type stringSliceFlag struct {
	values   *[]string
	validate func(string) error
}

func (f *stringSliceFlag) String() string {
	if f.values == nil {
		return ""
	}
	return strings.Join(*f.values, ",")
}

func (f *stringSliceFlag) Set(value string) error {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" || !utf8.ValidString(value) {
		return errors.New("value must be nonempty UTF-8")
	}
	if f.validate != nil {
		if err := f.validate(value); err != nil {
			return err
		}
	}
	if !slices.Contains(*f.values, value) {
		*f.values = append(*f.values, value)
	}
	return nil
}

type repoRevFlagValue struct {
	values map[string]string
}

func (f *repoRevFlagValue) String() string {
	if len(f.values) == 0 {
		return ""
	}
	return "set"
}

func (f *repoRevFlagValue) Set(value string) error {
	id, rev, ok := strings.Cut(value, "=")
	if !ok || !validRepoID(id) || strings.TrimSpace(rev) == "" || !utf8.ValidString(rev) {
		return errors.New("--rev requires ID=SHA")
	}
	if _, exists := f.values[id]; exists {
		return fmt.Errorf("duplicate --rev for %q", id)
	}
	f.values[id] = rev
	return nil
}

// repoRevFlag registers the repeatable --rev ID=SHA flag (shared by scan, impact, stale).
func (a *invocation) repoRevFlag(flags *flag.FlagSet) {
	a.repoRevs = map[string]string{}
	flags.Var(&repoRevFlagValue{values: a.repoRevs}, "rev", "")
}

// Output structures for ket scan.

type scanRepository struct {
	RepositoryID      string  `json:"repository_id"`
	Source            string  `json:"source"`
	Revision          *string `json:"revision"`
	RequestedRevision *string `json:"requested_revision,omitempty"`
	Scanned           bool    `json:"scanned"`
	Complete          bool    `json:"complete"`
	FilesScanned      int     `json:"files_scanned"`
	BytesScanned      int64   `json:"bytes_scanned"`
	Reason            string  `json:"reason,omitempty"`
}

type scanTableResult struct {
	Name            string                `json:"name"`
	Declared        bool                  `json:"declared"`
	ContractID      *string               `json:"contract_id"`
	DeclaredWriters []contractTableAccess `json:"declared_writers"`
	DeclaredReaders []contractTableAccess `json:"declared_readers"`
	Matches         []scanTableMatch      `json:"matches"`
	Discrepancies   []scanDiscrepancy     `json:"discrepancies"`
}

type scanTableMatch struct {
	RepositoryID   string `json:"repository_id"`
	Path           string `json:"path"`
	PathKind       string `json:"path_kind,omitempty"`
	Classification string `json:"classification"`
	Line           int    `json:"line"`
	Count          int    `json:"count"`
}

type scanObservedEvidence struct {
	Classification string   `json:"classification"`
	Paths          []string `json:"paths"`
	Count          int      `json:"count"`
}

type scanDiscrepancy struct {
	Kind         string               `json:"kind"`
	RepositoryID string               `json:"repository_id"`
	Role         string               `json:"role"`
	Severity     string               `json:"severity"`
	Observed     scanObservedEvidence `json:"observed"`
	Declared     *contractTableAccess `json:"declared"`
}

type scanOmission struct {
	RepositoryID string `json:"repository_id"`
	Scope        string `json:"scope"`
	Path         string `json:"path,omitempty"`
	Count        int    `json:"count,omitempty"`
	Reason       string `json:"reason"`
	Detail       string `json:"detail,omitempty"`
}

// Config glob helpers for scan & impact.

func (cfg configuration) isTableSource(repoID, filePath string) bool {
	if cfg.Scan == nil {
		return false
	}
	for _, src := range cfg.Scan.TableSources {
		if src.Repository != repoID {
			continue
		}
		for _, pattern := range src.Globs {
			if globMatches(pattern, filePath) {
				return true
			}
		}
	}
	return false
}

func (cfg configuration) isIgnoredScanPath(repoID, filePath string) bool {
	if cfg.Scan == nil || len(cfg.Scan.IgnoreGlobs) == 0 {
		return false
	}
	if cfg.isTableSource(repoID, filePath) {
		return false
	}
	for _, pattern := range cfg.Scan.IgnoreGlobs {
		if globMatches(pattern, filePath) {
			return true
		}
	}
	return false
}

// Table name extractor from DDL/migrations + scan.extra_patterns (reusable by impact v2).

const sqlIdentExpr = `(?:"[^"\r\n]+"|` + "`[^`\r\n]+`" + `|\[[^\]\r\n]+\]|[A-Za-z_][A-Za-z0-9_$]*)`
const sqlQualifiedIdentExpr = `(` + sqlIdentExpr + `(?:\s*\.\s*` + sqlIdentExpr + `)?)`

var (
	ddlExtractPatterns = []*regexp.Regexp{
		regexp.MustCompile(`(?i)\bCREATE\s+(?:(?:GLOBAL|LOCAL)\s+)?(?:(?:TEMP|TEMPORARY|UNLOGGED)\s+)?TABLE\s+(?:IF\s+NOT\s+EXISTS\s+)?` + sqlQualifiedIdentExpr),
		regexp.MustCompile(`(?i)\bALTER\s+TABLE\s+(?:IF\s+EXISTS\s+)?(?:ONLY\s+)?` + sqlQualifiedIdentExpr),
		regexp.MustCompile(`(?i)\bDROP\s+TABLE\s+(?:IF\s+EXISTS\s+)?` + sqlQualifiedIdentExpr),
		regexp.MustCompile(`(?i)\bTRUNCATE\s+(?:TABLE\s+)?(?:ONLY\s+)?` + sqlQualifiedIdentExpr),
		regexp.MustCompile(`(?i)\bCREATE\s+(?:UNIQUE\s+)?INDEX\s+(?:CONCURRENTLY\s+)?(?:IF\s+NOT\s+EXISTS\s+)?` + sqlIdentExpr + `\s+ON\s+(?:ONLY\s+)?` + sqlQualifiedIdentExpr),
	}
	ddlRenameAlterPattern = regexp.MustCompile(`(?i)\bALTER\s+TABLE\s+(?:IF\s+EXISTS\s+)?(?:ONLY\s+)?` + sqlQualifiedIdentExpr + `\s+RENAME\s+TO\s+` + sqlQualifiedIdentExpr)
	ddlRenameTablePattern = regexp.MustCompile(`(?i)\bRENAME\s+TABLE\s+` + sqlQualifiedIdentExpr + `\s+TO\s+` + sqlQualifiedIdentExpr)
	sqlKeywords           = map[string]bool{
		"if": true, "not": true, "exists": true, "only": true, "table": true,
		"select": true, "from": true, "where": true, "as": true, "set": true,
		"values": true, "into": true, "index": true, "on": true, "to": true,
	}
)

type compiledExtraPattern struct {
	id    string
	re    *regexp.Regexp
	group int
}

type tableExtractor struct {
	extra []compiledExtraPattern
}

func compileTableExtractor(scan *scanConfig) (*tableExtractor, error) {
	ext := &tableExtractor{}
	if scan == nil {
		return ext, nil
	}
	for _, p := range scan.ExtraPatterns {
		re, err := regexp.Compile(p.Regex)
		if err != nil {
			return nil, fmt.Errorf("compile extra pattern %q: %w", p.ID, err)
		}
		idx, err := p.Group.resolve(re)
		if err != nil {
			return nil, fmt.Errorf("resolve extra pattern %q capture group: %w", p.ID, err)
		}
		ext.extra = append(ext.extra, compiledExtraPattern{id: p.ID, re: re, group: idx})
	}
	return ext, nil
}

func (e *tableExtractor) extractTables(data []byte) []string {
	if !isTextContent(data) {
		return nil
	}
	seen := map[string]string{}
	add := func(raw string) {
		name := normalizeExtractedTable(raw)
		lower := strings.ToLower(name)
		if name == "" || sqlKeywords[lower] {
			return
		}
		if prev, exists := seen[lower]; !exists || name < prev {
			seen[lower] = name
		}
	}

	stripped := stripSQLComments(string(data))
	for _, re := range ddlExtractPatterns {
		for _, m := range re.FindAllStringSubmatch(stripped, -1) {
			if len(m) >= 2 {
				add(m[1])
			}
		}
	}
	for _, re := range []*regexp.Regexp{ddlRenameAlterPattern, ddlRenameTablePattern} {
		for _, m := range re.FindAllStringSubmatch(stripped, -1) {
			if len(m) >= 3 {
				add(m[1])
				add(m[2])
			}
		}
	}

	rawText := string(data)
	for _, p := range e.extra {
		for _, m := range p.re.FindAllStringSubmatch(rawText, -1) {
			if p.group < len(m) {
				add(m[p.group])
			}
		}
	}
	out := make([]string, 0, len(seen))
	for _, name := range seen {
		out = append(out, name)
	}
	slices.Sort(out)
	return out
}

type contractTableEntry struct {
	contract      dataContract
	canonicalName string
}

func indexContractsByTable(contracts []dataContract) map[string]contractTableEntry {
	index := make(map[string]contractTableEntry, len(contracts))
	for _, c := range contracts {
		for _, tbl := range c.Tables {
			key := strings.ToLower(tbl.Name)
			if _, exists := index[key]; !exists {
				index[key] = contractTableEntry{contract: c, canonicalName: tbl.Name}
			}
		}
	}
	return index
}

func (e *tableExtractor) lineMatchesExtra(line, table string) bool {
	if len(e.extra) == 0 {
		return false
	}
	for _, p := range e.extra {
		for _, m := range p.re.FindAllStringSubmatch(line, -1) {
			if p.group < len(m) && strings.EqualFold(normalizeExtractedTable(m[p.group]), table) {
				return true
			}
		}
	}
	return false
}

func normalizeExtractedTable(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if dot := strings.LastIndexByte(s, '.'); dot >= 0 {
		s = strings.TrimSpace(s[dot+1:])
	}
	s = strings.Trim(s, "`\"'[]")
	s = strings.TrimSpace(s)
	return s
}

func stripSQLComments(src string) string {
	var b strings.Builder
	b.Grow(len(src))
	inSingle, inDouble := false, false
	for i := 0; i < len(src); {
		ch := src[i]
		if !inSingle && !inDouble {
			if ch == '-' && i+1 < len(src) && src[i+1] == '-' {
				i += 2
				for i < len(src) && src[i] != '\n' {
					i++
				}
				continue
			}
			if ch == '/' && i+1 < len(src) && src[i+1] == '*' {
				i += 2
				for i+1 < len(src) && !(src[i] == '*' && src[i+1] == '/') {
					if src[i] == '\n' {
						b.WriteByte('\n')
					}
					i++
				}
				if i+1 < len(src) {
					i += 2
				}
				b.WriteByte(' ')
				continue
			}
		}
		if ch == '\'' && !inDouble {
			inSingle = !inSingle
		} else if ch == '"' && !inSingle {
			inDouble = !inDouble
		}
		b.WriteByte(ch)
		i++
	}
	return b.String()
}

func isTextContent(data []byte) bool {
	return bytes.IndexByte(data, 0) < 0 && utf8.Valid(data)
}

// Fast identifier-boundary matcher and classifier (reusable by impact v2).

var (
	ddlPrefixRe = regexp.MustCompile(
		`(?:^|[\s;(,"'\` + "`" + `])(?:` +
			`create\s+(?:(?:global|local)\s+)?(?:(?:temp|temporary|unlogged)\s+)?table(?:\s+if\s+not\s+exists)?|` +
			`alter\s+table(?:\s+if\s+exists)?(?:\s+only)?|` +
			`drop\s+table(?:\s+if\s+exists)?|` +
			`truncate(?:\s+table)?(?:\s+only)?|` +
			`rename\s+table|` +
			`rename\s+to|` +
			`create\s+(?:unique\s+)?index(?:\s+concurrently)?(?:\s+if\s+not\s+exists)?\s+\S+\s+on(?:\s+only)?|` +
			`comment\s+on\s+table` +
			`)\s+(?:["'\` + "`" + `\[]?[a-z0-9_$]+["'\` + "`" + `\]]?\s*\.\s*)?["'\` + "`" + `\[]?$`,
	)
	writePrefixRe = regexp.MustCompile(
		`(?:^|[\s;(,"'\` + "`" + `])(?:` +
			`insert\s+(?:(?:or\s+\w+\s+)|(?:low_priority\s+|delayed\s+|high_priority\s+))?(?:ignore\s+)?(?:into\s+)?|` +
			`update\s+(?:low_priority\s+)?(?:ignore\s+)?(?:only\s+)?|` +
			`delete\s+(?:low_priority\s+|quick\s+|ignore\s+)?(?:from\s+)?(?:only\s+)?|` +
			`replace\s+(?:low_priority\s+|delayed\s+)?(?:into\s+)?|` +
			`merge\s+(?:into\s+)?|` +
			`upsert\s+(?:into\s+)?|` +
			`copy\s+` +
			`)(?:["'\` + "`" + `\[]?[a-z0-9_$]+["'\` + "`" + `\]]?\s*\.\s*)?["'\` + "`" + `\[]?$`,
	)
	readPrefixRe = regexp.MustCompile(
		`(?:^|[\s;(,"'\` + "`" + `])(?:` +
			`from\s+(?:only\s+)?(?:["'\` + "`" + `\[]?[a-z0-9_$.]+["'\` + "`" + `\]]?(?:\s+(?:as\s+)?[a-z0-9_]+)?\s*,\s*)*|` +
			`(?:(?:inner|left|right|full|cross|natural)\s+)?(?:outer\s+)?join\s+` +
			`)(?:["'\` + "`" + `\[]?[a-z0-9_$]+["'\` + "`" + `\]]?\s*\.\s*)?["'\` + "`" + `\[]?$`,
	)
	ormLineRe = regexp.MustCompile(
		`(?:` +
			`\b__tablename__\s*=|` +
			`\bdb_table\s*=|` +
			`\bself\.table_name\s*=|` +
			`#\[[^\]]*\btable_name\s*=|` +
			`\btablename\s*\(\s*\)|` +
			`\btablename\s*:|` +
			`@table\b|` +
			`@entity\b|` +
			`@@map\b|` +
			`\b(?:pg|mysql|sqlite)table\s*\(|` +
			`\bbun:"table:|` +
			`\bsea_orm\s*\(|` +
			`\bdefinetable\s*\(` +
			`)`,
	)
)

type tableTarget struct {
	name  string
	lower []byte
}

type tableHit struct {
	table          string
	classification string
	line           int
}

type tableMatcher struct {
	targets  []tableTarget
	lowerBuf []byte
}

func newTableMatcher(tables []string) *tableMatcher {
	targets := make([]tableTarget, 0, len(tables))
	for _, name := range tables {
		if name == "" {
			continue
		}
		targets = append(targets, tableTarget{
			name:  name,
			lower: asciiLowerCopy([]byte(name)),
		})
	}
	return &tableMatcher{targets: targets}
}

func asciiLowerCopy(src []byte) []byte {
	dst := make([]byte, len(src))
	asciiLowerInto(dst, src)
	return dst
}

func asciiLowerInto(dst, src []byte) {
	for i, b := range src {
		if b >= 'A' && b <= 'Z' {
			dst[i] = b + ('a' - 'A')
		} else {
			dst[i] = b
		}
	}
}

func (m *tableMatcher) scanBytes(data []byte) []tableHit {
	if len(m.targets) == 0 || len(data) == 0 {
		return nil
	}
	if cap(m.lowerBuf) < len(data) {
		m.lowerBuf = make([]byte, len(data))
	}
	lower := m.lowerBuf[:len(data)]
	asciiLowerInto(lower, data)

	// Fast whole-file prefilter: skip line splitting entirely for non-matching files.
	var active []tableTarget
	for _, t := range m.targets {
		if bytes.Index(lower, t.lower) >= 0 {
			active = append(active, t)
		}
	}
	if len(active) == 0 {
		return nil
	}

	lines := bytes.Split(lower, []byte{'\n'})
	var hits []tableHit
	for lineIdx, line := range lines {
		for _, t := range active {
			pos := findIdentifierMatch(line, t.lower, 0)
			for pos >= 0 {
				cls := classifyMatch(lines, lineIdx, pos)
				hits = append(hits, tableHit{
					table:          t.name,
					classification: cls,
					line:           lineIdx + 1,
				})
				pos = findIdentifierMatch(line, t.lower, pos+len(t.lower))
			}
		}
	}
	return hits
}

func findIdentifierMatch(line, needle []byte, start int) int {
	for start <= len(line)-len(needle) {
		rel := bytes.Index(line[start:], needle)
		if rel < 0 {
			return -1
		}
		idx := start + rel
		end := idx + len(needle)
		if !identBefore(line, idx) && !identAfter(line, end) {
			return idx
		}
		start = idx + 1
	}
	return -1
}

func identBefore(line []byte, idx int) bool {
	if idx <= 0 {
		return false
	}
	b := line[idx-1]
	if b < utf8.RuneSelf {
		return isASCIIIdent(b)
	}
	r, _ := utf8.DecodeLastRune(line[:idx])
	return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_'
}

func identAfter(line []byte, end int) bool {
	if end >= len(line) {
		return false
	}
	b := line[end]
	if b < utf8.RuneSelf {
		return isASCIIIdent(b)
	}
	r, _ := utf8.DecodeRune(line[end:])
	return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_'
}

func isASCIIIdent(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9') || b == '_'
}

func classifyMatch(lines [][]byte, lineIdx, pos int) string {
	line := lines[lineIdx]
	prefix := buildMatchPrefix(lines, lineIdx, pos)
	if ddlPrefixRe.MatchString(prefix) {
		return "ddl"
	}
	if ormLineRe.Match(line) {
		return "orm"
	}
	if writePrefixRe.MatchString(prefix) {
		return "suspected_write"
	}
	if readPrefixRe.MatchString(prefix) {
		return "suspected_read"
	}
	return "unknown"
}

func buildMatchPrefix(lines [][]byte, lineIdx, pos int) string {
	start := max(0, lineIdx-3)
	var b strings.Builder
	for i := start; i < lineIdx; i++ {
		if b.Len() > 0 {
			b.WriteByte('\n')
		}
		b.Write(lines[i])
	}
	if b.Len() > 0 {
		b.WriteByte('\n')
	}
	b.Write(lines[lineIdx][:pos])
	prefix := b.String()
	// Restrict governing-clause matching to the current SQL statement.
	if semi := strings.LastIndexByte(prefix, ';'); semi >= 0 {
		prefix = prefix[semi+1:]
	}
	return prefix
}

// Cross-repo scan execution.

type resolvedScanRepo struct {
	summary      scanRepository
	repo         *gitlocal.Repository
	treeOID      string
	plannedBlobs []gitlocal.TreeBlob
}

func (a *invocation) scan() {
	p := a.discover()
	if p == nil {
		return
	}
	tree, err := a.gitTree(p, a.revision)
	if err != nil {
		if a.revision == "" {
			if unborn, branchErr := p.repo.Unborn(a); branchErr == nil && unborn {
				a.problem(2, "KET_CONFIG_MISSING", configFile, errors.New("commit ket.json before running scan"))
				return
			}
		}
		a.problem(2, "KET_GIT_REV_UNAVAILABLE", "", err)
		return
	}
	cfg, err := a.loadConfig(tree)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		a.problem(2, "KET_CONFIG_MISSING", configFile, errors.New("commit ket.json before running scan"))
		return
	case err != nil:
		a.schemaError(2, "KET_CONFIG_INVALID", configFile, err)
		return
	}

	res := a.resolver(p, cfg)
	if !res.checkOverrides() {
		return
	}
	for _, id := range a.scanRepos {
		if _, ok := cfg.repository(id); !ok {
			a.problem(1, "KET_REPOSITORY_UNKNOWN", configFile, fmt.Errorf("undeclared repository %q", id))
			return
		}
	}
	for _, id := range sortedKeys(a.repoRevs) {
		if _, ok := cfg.repository(id); !ok {
			a.problem(1, "KET_REPOSITORY_UNKNOWN", configFile, fmt.Errorf("undeclared repository %q", id))
			return
		}
	}

	contracts, ok := a.loadContracts(tree, cfg)
	if !ok {
		return
	}
	contractsByID := make(map[string]dataContract, len(contracts))
	for _, c := range contracts {
		contractsByID[c.ID] = c
	}
	contractByTable := indexContractsByTable(contracts)
	for _, cid := range a.scanContracts {
		if _, exists := contractsByID[cid]; !exists {
			a.problem(1, "KET_CONTRACT_UNKNOWN", configFile, fmt.Errorf("unknown contract %q", cid))
			return
		}
	}

	extractor, err := compileTableExtractor(cfg.Scan)
	if err != nil {
		a.problem(2, "KET_CONFIG_INVALID", configFile, err)
		return
	}

	targetRepos := selectTargetRepositories(cfg, a.scanRepos)
	limits := cfg.scanLimits()

	ctx, cancel := context.WithTimeout(a, 5*time.Minute)
	defer cancel()

	// Phase 1: resolve each target repo, list regular blobs, apply ignore_globs & scan.limits.
	states, omitted := a.planScanRepositories(ctx, cfg, res, targetRepos, limits)

	// Phase 2: build target table set (contracts, --contract, --table, --discover).
	targetTablesByLower := map[string]string{}
	addTargetTable := func(name string) {
		lower := strings.ToLower(name)
		if ce, declared := contractByTable[lower]; declared {
			targetTablesByLower[lower] = ce.canonicalName
			return
		}
		if _, exists := targetTablesByLower[lower]; !exists {
			targetTablesByLower[lower] = name
		}
	}
	explicitSelection := len(a.scanContracts) > 0 || len(a.scanTables) > 0
	if !explicitSelection {
		for _, c := range contracts {
			for _, tbl := range c.Tables {
				addTargetTable(tbl.Name)
			}
		}
	}
	for _, cid := range a.scanContracts {
		for _, tbl := range contractsByID[cid].Tables {
			addTargetTable(tbl.Name)
		}
	}
	for _, name := range a.scanTables {
		addTargetTable(name)
	}

	if a.scanDiscover {
		if cfg.Scan == nil || len(cfg.Scan.TableSources) == 0 {
			a.diagnose("KET_SCAN_NO_TABLE_SOURCES", "WARNING", configFile, "scan.table_sources is empty; --discover found no configured migration/DDL sources")
		} else {
			for i := range states {
				st := &states[i]
				if !st.summary.Scanned || len(st.plannedBlobs) == 0 {
					continue
				}
				var sourceBlobs []gitlocal.TreeBlob
				for _, b := range st.plannedBlobs {
					if cfg.isTableSource(st.summary.RepositoryID, b.Path) {
						sourceBlobs = append(sourceBlobs, b)
					}
				}
				if len(sourceBlobs) == 0 {
					continue
				}
				err := st.repo.ReadBlobs(ctx, sourceBlobs, limits.MaxFileBytes, func(_ gitlocal.TreeBlob, data []byte) error {
					for _, tbl := range extractor.extractTables(data) {
						addTargetTable(tbl)
					}
					return nil
				})
				if err != nil {
					st.summary.Complete = false
					st.summary.Reason = "blob_read_error"
					omitted = append(omitted, scanOmission{
						RepositoryID: st.summary.RepositoryID, Scope: "files", Reason: "blob_read_error",
						Detail: err.Error(),
					})
					a.problem(2, "KET_GIT_REV_UNAVAILABLE", "", fmt.Errorf("repository %q table discovery read: %w", st.summary.RepositoryID, err))
				}
			}
		}
	}

	targetTables := make([]string, 0, len(targetTablesByLower))
	for _, name := range targetTablesByLower {
		targetTables = append(targetTables, name)
	}
	slices.Sort(targetTables)

	// Phase 3: scan planned blobs across all readable target repos for all target tables.
	matchesByTable := a.scanPlannedRepositories(ctx, cfg, extractor, states, targetTables, limits, &omitted)

	// Index repo completion state for discrepancy analysis.
	repoComplete := make(map[string]bool, len(states))
	repoSummaries := make([]scanRepository, 0, len(states))
	for _, st := range states {
		repoComplete[st.summary.RepositoryID] = st.summary.Scanned && st.summary.Complete
		repoSummaries = append(repoSummaries, st.summary)
	}

	// Phase 4: assemble per-table results & compare observed roles vs contract declarations.
	tableResults := make([]scanTableResult, 0, len(targetTables))
	for _, name := range targetTables {
		matches := matchesByTable[name]
		if matches == nil {
			matches = []scanTableMatch{}
		}
		sortScanTableMatches(matches)

		ce, declared := contractByTable[strings.ToLower(name)]
		tblRes := scanTableResult{
			Name:            name,
			Declared:        declared,
			DeclaredWriters: []contractTableAccess{},
			DeclaredReaders: []contractTableAccess{},
			Matches:         matches,
			Discrepancies:   []scanDiscrepancy{},
		}
		if declared {
			contract := ce.contract
			cid := contract.ID
			tblRes.ContractID = &cid
			tblRes.DeclaredWriters = normalizeDeclaredAccess(contract.DeclaredWriters)
			tblRes.DeclaredReaders = normalizeDeclaredAccess(contract.DeclaredReaders)
			tblRes.Discrepancies = a.compareTableRoles(name, contract, matches, repoComplete)
		} else {
			a.review("KET_SCAN_UNDECLARED_TABLE", "", fmt.Sprintf("table %q has no documented data contract", name))
		}
		tableResults = append(tableResults, tblRes)
	}

	sortScanOmissions(omitted)

	knowledgeRev := tree.Identity().Revision
	a.response.Result = map[string]any{
		"knowledge_revision": knowledgeRev,
		"coverage":           "PARTIAL",
		"repositories":       repoSummaries,
		"tables":             tableResults,
		"limits":             limits,
		"omitted":            omitted,
		"limitations":        slices.Clone(scanLimitations),
	}
	a.body = formatScanText(knowledgeRev, repoSummaries, tableResults, limits, omitted)
}

func (a *invocation) planScanRepositories(
	ctx context.Context,
	cfg configuration,
	res *resolver,
	targetRepos []repository,
	limits scanLimits,
) ([]resolvedScanRepo, []scanOmission) {
	states := make([]resolvedScanRepo, 0, len(targetRepos))
	omitted := []scanOmission{}
	remainingFiles := limits.MaxFiles
	remainingBytes := limits.MaxTotalBytes
	budgetHit := false

	for _, decl := range targetRepos {
		reqRev := a.repoRevs[decl.ID]
		state := resolvedScanRepo{
			summary: scanRepository{
				RepositoryID:      decl.ID,
				RequestedRevision: optional(reqRev),
			},
		}
		repo, source, locErr := res.locate(decl)
		state.summary.Source = source
		if locErr != nil {
			state.summary.Reason = "mapping_invalid"
			omitted = append(omitted, scanOmission{
				RepositoryID: decl.ID, Scope: "repository", Reason: "mapping_invalid",
				Detail: locErr.Error(),
			})
			if source == "override" || reqRev != "" {
				a.problem(2, "KET_REPOSITORY_MAPPING_INVALID", configFile, fmt.Errorf("repository %q (%s): %v", decl.ID, source, locErr))
			} else {
				a.review("KET_REPOSITORY_MAPPING_INVALID", configFile, fmt.Sprintf("repository %q (%s): %v", decl.ID, source, locErr))
			}
			states = append(states, state)
			continue
		}
		if repo == nil {
			state.summary.Reason = "unbound"
			omitted = append(omitted, scanOmission{
				RepositoryID: decl.ID, Scope: "repository", Reason: "unbound",
				Detail: "repository is not bound locally",
			})
			if reqRev != "" {
				a.problem(2, "KET_REPOSITORY_MAPPING_REQUIRED", configFile, fmt.Errorf("repository %q requires local binding for --rev %s", decl.ID, reqRev))
			} else {
				a.review("KET_REPOSITORY_MAPPING_REQUIRED", configFile, fmt.Sprintf("repository %q needs ket repo bind or --repo-path", decl.ID))
			}
			states = append(states, state)
			continue
		}

		commitOID, treeOID, revErr := repo.Resolve(ctx, reqRev)
		if revErr != nil {
			state.summary.Reason = "revision_unavailable"
			omitted = append(omitted, scanOmission{
				RepositoryID: decl.ID, Scope: "repository", Reason: "revision_unavailable",
				Detail: revErr.Error(),
			})
			a.problem(2, "KET_GIT_REV_UNAVAILABLE", "", fmt.Errorf("repository %q revision %q: %w", decl.ID, reqRev, revErr))
			states = append(states, state)
			continue
		}

		state.repo = repo
		state.treeOID = treeOID
		state.summary.Revision = &commitOID

		var candidates []gitlocal.TreeBlob
		unsafeCount := 0
		nonRuntimeSkipped := 0
		listErr := repo.ListTreeFiles(ctx, treeOID, func(b gitlocal.TreeBlob) error {
			if b.UnsafePath {
				unsafeCount++
				return nil
			}
			if cfg.isIgnoredScanPath(decl.ID, b.Path) {
				return nil
			}
			if a.scanRuntimeOnly && !cfg.isTableSource(decl.ID, b.Path) && classifyScanPathKind(b.Path) != "runtime" {
				nonRuntimeSkipped++
				return nil
			}
			candidates = append(candidates, b)
			return nil
		})
		if listErr != nil {
			state.summary.Reason = "tree_unavailable"
			omitted = append(omitted, scanOmission{
				RepositoryID: decl.ID, Scope: "repository", Reason: "tree_unavailable",
				Detail: listErr.Error(),
			})
			a.problem(2, "KET_GIT_REV_UNAVAILABLE", "", fmt.Errorf("repository %q tree: %w", decl.ID, listErr))
			states = append(states, state)
			continue
		}

		slices.SortFunc(candidates, func(x, y gitlocal.TreeBlob) int {
			return strings.Compare(x.Path, y.Path)
		})

		state.summary.Scanned = true
		complete := true
		repoBudgetHit := false
		if unsafeCount > 0 {
			complete = false
			omitted = append(omitted, scanOmission{
				RepositoryID: decl.ID, Scope: "files", Count: unsafeCount, Reason: "unsafe_path",
				Detail: "skipped files with unsupported paths",
			})
		}
		if nonRuntimeSkipped > 0 {
			omitted = append(omitted, scanOmission{
				RepositoryID: decl.ID, Scope: "files", Count: nonRuntimeSkipped, Reason: "runtime_only_filter",
				Detail: "excluded documentation and test files (--runtime-only)",
			})
		}

		var planned []gitlocal.TreeBlob
		var repoBytes int64
		for i, b := range candidates {
			if b.Size > limits.MaxFileBytes {
				complete = false
				budgetHit = true
				repoBudgetHit = true
				omitted = append(omitted, scanOmission{
					RepositoryID: decl.ID, Scope: "file", Path: b.Path, Reason: "max_file_bytes",
					Detail: fmt.Sprintf("file size %d exceeds max_file_bytes %d", b.Size, limits.MaxFileBytes),
				})
				continue
			}
			if remainingFiles <= 0 {
				complete = false
				budgetHit = true
				repoBudgetHit = true
				omitted = append(omitted, scanOmission{
					RepositoryID: decl.ID, Scope: "files", Count: len(candidates) - i, Reason: "max_files",
					Detail: fmt.Sprintf("reached max_files limit %d", limits.MaxFiles),
				})
				break
			}
			if b.Size > remainingBytes {
				complete = false
				budgetHit = true
				repoBudgetHit = true
				omitted = append(omitted, scanOmission{
					RepositoryID: decl.ID, Scope: "files", Count: len(candidates) - i, Reason: "max_total_bytes",
					Detail: fmt.Sprintf("reached max_total_bytes limit %d", limits.MaxTotalBytes),
				})
				break
			}
			planned = append(planned, b)
			remainingFiles--
			remainingBytes -= b.Size
			repoBytes += b.Size
		}

		state.plannedBlobs = planned
		state.summary.Complete = complete
		state.summary.FilesScanned = len(planned)
		state.summary.BytesScanned = repoBytes
		if !complete && state.summary.Reason == "" {
			if repoBudgetHit {
				state.summary.Reason = "budget_exceeded"
			} else if unsafeCount > 0 {
				state.summary.Reason = "unsafe_path"
			}
		}
		states = append(states, state)
	}

	if budgetHit {
		a.diagnose("KET_SCAN_BUDGET_EXCEEDED", "WARNING", configFile, "scan reached configured scan.limits; see omitted scope")
	}
	return states, omitted
}

func (a *invocation) scanPlannedRepositories(
	ctx context.Context,
	cfg configuration,
	extractor *tableExtractor,
	states []resolvedScanRepo,
	targetTables []string,
	limits scanLimits,
	omitted *[]scanOmission,
) map[string][]scanTableMatch {
	type matchKey struct {
		table, repoID, path, cls string
	}
	type matchAgg struct {
		firstLine int
		count     int
	}
	aggMatches := map[matchKey]*matchAgg{}

	if len(targetTables) > 0 {
		matcher := newTableMatcher(targetTables)
		for i := range states {
			st := &states[i]
			if !st.summary.Scanned || len(st.plannedBlobs) == 0 {
				continue
			}
			repoID := st.summary.RepositoryID
			err := st.repo.ReadBlobs(ctx, st.plannedBlobs, limits.MaxFileBytes, func(b gitlocal.TreeBlob, data []byte) error {
				if !isTextContent(data) {
					return nil
				}
				hits := matcher.scanBytes(data)
				if len(hits) == 0 {
					return nil
				}
				isSrc := cfg.isTableSource(repoID, b.Path)
				var rawLines []string
				for _, hit := range hits {
					cls := hit.classification
					if cls == "unknown" && isSrc && len(extractor.extra) > 0 {
						if rawLines == nil {
							rawLines = strings.Split(string(data), "\n")
						}
						if hit.line-1 < len(rawLines) && extractor.lineMatchesExtra(rawLines[hit.line-1], hit.table) {
							cls = "ddl"
						}
					}
					k := matchKey{table: hit.table, repoID: repoID, path: b.Path, cls: cls}
					if cur, exists := aggMatches[k]; exists {
						cur.count++
					} else {
						aggMatches[k] = &matchAgg{firstLine: hit.line, count: 1}
					}
				}
				return nil
			})
			if err != nil {
				st.summary.Complete = false
				st.summary.Reason = "blob_read_error"
				*omitted = append(*omitted, scanOmission{
					RepositoryID: repoID, Scope: "files", Reason: "blob_read_error",
					Detail: err.Error(),
				})
				a.problem(2, "KET_GIT_REV_UNAVAILABLE", "", fmt.Errorf("repository %q blob read: %w", repoID, err))
			}
		}
	}

	matchesByTable := make(map[string][]scanTableMatch, len(targetTables))
	for k, agg := range aggMatches {
		matchesByTable[k.table] = append(matchesByTable[k.table], scanTableMatch{
			RepositoryID:   k.repoID,
			Path:           k.path,
			PathKind:       classifyScanPathKind(k.path),
			Classification: k.cls,
			Line:           agg.firstLine,
			Count:          agg.count,
		})
	}
	return matchesByTable
}

func classifyScanPathKind(filePath string) string {
	lower := strings.ToLower(filePath)
	base := lower
	if idx := strings.LastIndexByte(lower, '/'); idx >= 0 {
		base = lower[idx+1:]
	}
	for _, ext := range []string{".md", ".markdown", ".rst", ".adoc", ".txt"} {
		if strings.HasSuffix(base, ext) {
			return "doc"
		}
	}
	for _, suffix := range []string{
		"_test.go", "_test.py", "_test.ts", "_test.tsx", "_test.js", "_test.jsx",
		".test.ts", ".test.tsx", ".test.js", ".test.jsx",
		".spec.ts", ".spec.tsx", ".spec.js", ".spec.jsx",
		"test.java", "tests.java", "it.java", "test.kt",
	} {
		if strings.HasSuffix(base, suffix) {
			return "test"
		}
	}
	if strings.HasPrefix(base, "test_") && strings.HasSuffix(base, ".py") {
		return "test"
	}
	for _, seg := range strings.Split(lower, "/") {
		switch seg {
		case "test", "tests", "__tests__", "testdata", "fixtures", "mock", "mocks":
			return "test"
		}
	}
	return "runtime"
}

func sortScanTableMatches(matches []scanTableMatch) {
	slices.SortFunc(matches, func(x, y scanTableMatch) int {
		return cmp.Or(
			strings.Compare(x.RepositoryID, y.RepositoryID),
			strings.Compare(x.Path, y.Path),
			strings.Compare(x.Classification, y.Classification),
			cmp.Compare(x.Line, y.Line),
		)
	})
}

func sortScanOmissions(omitted []scanOmission) {
	slices.SortFunc(omitted, func(x, y scanOmission) int {
		return cmp.Or(
			strings.Compare(x.RepositoryID, y.RepositoryID),
			strings.Compare(x.Scope, y.Scope),
			strings.Compare(x.Reason, y.Reason),
			strings.Compare(x.Path, y.Path),
		)
	})
}

func selectTargetRepositories(cfg configuration, filter []string) []repository {
	var selected []repository
	if len(filter) == 0 {
		selected = slices.Clone(cfg.Repositories)
	} else {
		want := make(map[string]bool, len(filter))
		for _, id := range filter {
			want[id] = true
		}
		for _, repo := range cfg.Repositories {
			if want[repo.ID] {
				selected = append(selected, repo)
			}
		}
	}
	slices.SortFunc(selected, func(x, y repository) int {
		return strings.Compare(x.ID, y.ID)
	})
	return selected
}

func normalizeDeclaredAccess(entries []contractTableAccess) []contractTableAccess {
	out := make([]contractTableAccess, 0, len(entries))
	for _, e := range entries {
		copyEntry := contractTableAccess{RepositoryID: e.RepositoryID}
		if len(e.Paths) > 0 {
			copyEntry.Paths = slices.Clone(e.Paths)
			slices.Sort(copyEntry.Paths)
		}
		out = append(out, copyEntry)
	}
	slices.SortFunc(out, func(x, y contractTableAccess) int {
		return cmp.Or(strings.Compare(x.RepositoryID, y.RepositoryID), strings.Compare(strings.Join(x.Paths, ","), strings.Join(y.Paths, ",")))
	})
	return out
}

func accessCoversPath(entries []contractTableAccess, repoID, filePath string) bool {
	for _, acc := range entries {
		if acc.RepositoryID != repoID {
			continue
		}
		if len(acc.Paths) == 0 {
			return true
		}
		for _, pattern := range acc.Paths {
			if globMatches(pattern, filePath) || within(filePath, pattern) {
				return true
			}
		}
	}
	return false
}

func declaredForRepo(entries []contractTableAccess, repoID string) *contractTableAccess {
	var combined []string
	found := false
	repoWide := false
	for _, acc := range entries {
		if acc.RepositoryID != repoID {
			continue
		}
		found = true
		if len(acc.Paths) == 0 {
			repoWide = true
		} else {
			combined = append(combined, acc.Paths...)
		}
	}
	if !found {
		return nil
	}
	res := &contractTableAccess{RepositoryID: repoID}
	if !repoWide && len(combined) > 0 {
		slices.Sort(combined)
		res.Paths = slices.Compact(combined)
	}
	return res
}

func (a *invocation) compareTableRoles(
	tableName string,
	contract dataContract,
	matches []scanTableMatch,
	repoComplete map[string]bool,
) []scanDiscrepancy {
	discrepancies := []scanDiscrepancy{}

	roleSpecs := []struct {
		role           string
		classification string
		declared       []contractTableAccess
	}{
		{role: "writer", classification: "suspected_write", declared: contract.DeclaredWriters},
		{role: "reader", classification: "suspected_read", declared: contract.DeclaredReaders},
	}

	for _, spec := range roleSpecs {
		// Group observed matches for this role by repository.
		type repoObs struct {
			undeclaredPaths []string
			undeclaredCount int
			declaredHits    int
		}
		byRepo := map[string]*repoObs{}
		for _, m := range matches {
			if m.Classification != spec.classification {
				continue
			}
			obs := byRepo[m.RepositoryID]
			if obs == nil {
				obs = &repoObs{}
				byRepo[m.RepositoryID] = obs
			}
			if accessCoversPath(spec.declared, m.RepositoryID, m.Path) {
				obs.declaredHits += m.Count
			} else {
				obs.undeclaredPaths = append(obs.undeclaredPaths, m.Path)
				obs.undeclaredCount += m.Count
			}
		}

		// 1. Undeclared consumers -> REVIEW_REQUIRED.
		for _, repoID := range sortedKeys(byRepo) {
			obs := byRepo[repoID]
			if obs.undeclaredCount == 0 {
				continue
			}
			slices.Sort(obs.undeclaredPaths)
			obs.undeclaredPaths = slices.Compact(obs.undeclaredPaths)
			decl := declaredForRepo(spec.declared, repoID)
			discrepancies = append(discrepancies, scanDiscrepancy{
				Kind:         "undeclared_consumer",
				RepositoryID: repoID,
				Role:         spec.role,
				Severity:     "REVIEW_REQUIRED",
				Observed: scanObservedEvidence{
					Classification: spec.classification,
					Paths:          obs.undeclaredPaths,
					Count:          obs.undeclaredCount,
				},
				Declared: decl,
			})
			a.review(
				"KET_SCAN_UNDECLARED_CONSUMER",
				contract.Metadata,
				fmt.Sprintf("table %q has undeclared %s in repository %q (%s)", tableName, spec.role, repoID, strings.Join(obs.undeclaredPaths, ", ")),
			)
		}

		// 2. Declared roles not observed -> WARNING only when that repository's scan scope was complete.
		declaredRepos := map[string]bool{}
		for _, acc := range spec.declared {
			declaredRepos[acc.RepositoryID] = true
		}
		for _, repoID := range sortedKeys(declaredRepos) {
			if !repoComplete[repoID] {
				continue
			}
			obs := byRepo[repoID]
			if obs != nil && obs.declaredHits > 0 {
				continue
			}
			decl := declaredForRepo(spec.declared, repoID)
			discrepancies = append(discrepancies, scanDiscrepancy{
				Kind:         "declared_role_not_observed",
				RepositoryID: repoID,
				Role:         spec.role,
				Severity:     "WARNING",
				Observed: scanObservedEvidence{
					Classification: spec.classification,
					Paths:          []string{},
					Count:          0,
				},
				Declared: decl,
			})
			a.diagnose(
				"KET_SCAN_DECLARED_ROLE_UNOBSERVED",
				"WARNING",
				contract.Metadata,
				fmt.Sprintf("table %q declared %s in repository %q was not observed during complete static scan", tableName, spec.role, repoID),
			)
		}
	}

	slices.SortFunc(discrepancies, func(x, y scanDiscrepancy) int {
		return cmp.Or(
			strings.Compare(x.RepositoryID, y.RepositoryID),
			strings.Compare(x.Role, y.Role),
			strings.Compare(x.Kind, y.Kind),
		)
	})
	return discrepancies
}

func formatScanText(
	knowledgeRev string,
	repos []scanRepository,
	tables []scanTableResult,
	limits scanLimits,
	omitted []scanOmission,
) string {
	var b strings.Builder
	fmt.Fprintf(&b, "ket scan | knowledge_revision %s | coverage PARTIAL\n", knowledgeRev)
	fmt.Fprintf(&b, "Limits: max_files=%d max_file_bytes=%d max_total_bytes=%d\n",
		limits.MaxFiles, limits.MaxFileBytes, limits.MaxTotalBytes)

	fmt.Fprintln(&b, "\nRepositories:")
	for _, r := range repos {
		if r.Scanned && r.Revision != nil {
			status := "complete"
			if !r.Complete {
				status = "incomplete (" + r.Reason + ")"
			}
			fmt.Fprintf(&b, "  - %s\t%s\t%s\tfiles=%d bytes=%d\n", r.RepositoryID, *r.Revision, status, r.FilesScanned, r.BytesScanned)
		} else {
			fmt.Fprintf(&b, "  - %s\tunscanned (%s)\n", r.RepositoryID, r.Reason)
		}
	}

	fmt.Fprintln(&b, "\nTables:")
	if len(tables) == 0 {
		fmt.Fprintln(&b, "  (none)")
	}
	for _, t := range tables {
		contractLabel := "undeclared"
		if t.Declared && t.ContractID != nil {
			contractLabel = "contract=" + *t.ContractID
		}
		fmt.Fprintf(&b, "  - %s (%s) | matches=%d discrepancies=%d\n",
			t.Name, contractLabel, len(t.Matches), len(t.Discrepancies))
		for _, m := range t.Matches {
			fmt.Fprintf(&b, "      match %s:%s:%d [%s] count=%d\n",
				m.RepositoryID, m.Path, m.Line, m.Classification, m.Count)
		}
		for _, d := range t.Discrepancies {
			fmt.Fprintf(&b, "      discrepancy %s %s repo=%s role=%s observed=%d\n",
				d.Severity, d.Kind, d.RepositoryID, d.Role, d.Observed.Count)
		}
	}

	fmt.Fprintln(&b, "\nOmitted:")
	if len(omitted) == 0 {
		fmt.Fprintln(&b, "  (none)")
	}
	for _, o := range omitted {
		if o.Path != "" {
			fmt.Fprintf(&b, "  - %s [%s] %s (%s)\n", o.RepositoryID, o.Scope, o.Path, o.Reason)
		} else if o.Count > 0 {
			fmt.Fprintf(&b, "  - %s [%s] count=%d (%s)\n", o.RepositoryID, o.Scope, o.Count, o.Reason)
		} else {
			fmt.Fprintf(&b, "  - %s [%s] (%s)\n", o.RepositoryID, o.Scope, o.Reason)
		}
	}

	fmt.Fprintln(&b, "\nLimitations:")
	for _, l := range scanLimitations {
		fmt.Fprintf(&b, "  - %s\n", l)
	}
	return b.String()
}
