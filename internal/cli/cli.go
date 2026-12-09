package cli

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"

	"ket/schemas/v2"
)

const version = "0.1.0"

const usage = `KET — Knowledge Engineering Toolkit

Usage: ket [--root DIR] <command> [options]

  setup [--dry-run | --yes] [--project-id ID]
  doctor [--repo-path ID=ABS_PATH]
  repo bind ID ABS_PATH [--replace]
  repo list [--repo-path ID=ABS_PATH]
  repo unbind ID
  impact [--base REV] [--repo ID] [--head REV | --worktree] [--knowledge-rev SHA]
                    [--search-repo ID] [--rev ID=SHA] [--no-table-impact]
                    [--repo-path ID=ABS_PATH]
  scan [--knowledge-rev SHA] [--contract ID] [--table NAME] [--repo ID] [--discover]
       [--runtime-only] [--rev ID=SHA] [--repo-path ID=ABS_PATH]
  stale [--knowledge-rev SHA] [--capability ID] [--contract ID]
        [--rev ID=SHA] [--repo-path ID=ABS_PATH]
  task init SLUG [--title TEXT] [--source-type TYPE] [--source REF] [--owner ID]
                 [--stages ID,ID] [--knowledge-rev SHA]
                 [--repo ID] [--capability ID] [--contract ID] [--question Q-NNN]
  task status SLUG [--knowledge-rev SHA] [--as-of YYYY-MM-DD]
  question init [--capability ID] [--title TEXT] [--owner ID] [--raised-by ID]
                [--raised-on YYYY-MM-DD] [--asked-to ID] [--due YYYY-MM-DD]
                [--repo ID] [--task SLUG] [--interim-assumption TEXT]
  adr init [--title TEXT] [--kind technical|product]
           [--provenance written|oral_recorded|code_derived|ai_draft]
           [--status proposed|accepted|superseded]
           [--capability ID] [--contract ID] [--question Q-NNN] [--supersedes ADR-NNN]
  validate [--scope worktree|baseline] [--task SLUG] [--knowledge-rev SHA] [--as-of YYYY-MM-DD]
  validate --repo ID --base SHA --head SHA --governance-baseline SHA
           [--change-declaration PATH|-] [--search-repo ID] [--rev ID=SHA]
           [--no-table-impact] [--repo-path ID=ABS_PATH]
  context --task SLUG [--knowledge-rev SHA] [--include-worktree]
                      [--format markdown [--include-candidates] [--max-bytes N]]
  context --worktree [--repo ID] [--repo-path ID=ABS_PATH] [--knowledge-rev SHA]
                     [--format markdown [--include-candidates] [--max-bytes N]]
  context --files PATH[,PATH...] [--repo ID] [--repo-path ID=ABS_PATH] [--knowledge-rev SHA]
                                [--format markdown [--include-candidates] [--max-bytes N]]
  context --base REV [--head REV] [--repo ID] [--repo-path ID=ABS_PATH] [--knowledge-rev SHA]
                     [--format markdown [--include-candidates] [--max-bytes N]]

Task slugs use NNN-name (001-999), for example 001-billing.
All commands support --json. Use --root or KET_ROOT to select the knowledge root.
For context, add --json to --format markdown --max-bytes N to report budget omissions as JSON.
Run ket validate to check the current knowledge worktree.
`

type options struct {
	root, projectID, title, sourceType, source, owner, stages           string
	task, revision, scope, format, asOf                                 string
	json, yes, dryRun, includeWorktree, candidates, help                bool
	repoID, repoPath                                                    string
	base, compareHead, governanceRev                                    string
	declarationPath                                                     string
	repoPaths                                                           map[string]string
	repoRevs                                                            map[string]string
	scanContracts, scanTables, scanRepos                                []string
	staleCapabilities, staleContracts                                   []string
	contextFiles                                                        []string
	maxMarkdownBytes                                                    int
	hasMaxBytes                                                         bool
	searchRepos                                                         []string
	initRepos, initCapabilities, initContracts, initQuestions           []string
	questionCapability, raisedBy, raisedOn, askedTo, due                string
	interimAssumption                                                   string
	adrKind, adrProvenance, adrStatus                                   string
	adrSupersedes                                                       []string
	replace, scanWorktree, scanDiscover, scanRuntimeOnly, noTableImpact bool
}

type invocation struct {
	context.Context
	options
	in        io.Reader
	out       io.Writer
	terminal  bool
	contracts *v2.Contracts
	response  v2.Response
	code      int
	body      string
}

func Run(ctx context.Context, args []string, in io.Reader, out, stderr io.Writer) int {
	a := &invocation{
		Context: ctx, in: in, out: out, terminal: terminal(in) && terminal(out),
		response: v2.Response{SchemaVersion: v2.Version, Diagnostics: []v2.Diagnostic{}},
	}
	a.command(args)
	if a.response.Command == "" {
		return a.code
	}
	slices.SortStableFunc(a.response.Diagnostics, func(x, y v2.Diagnostic) int {
		if n := strings.Compare(x.File, y.File); n != 0 {
			return n
		}
		return strings.Compare(diagnosticLocation(x)+" "+x.Code, diagnosticLocation(y)+" "+y.Code)
	})
	switch {
	case a.code == 2:
		a.response.Status = "incomplete"
	case a.code == 1:
		a.response.Status = "failed"
	case len(a.response.Diagnostics) != 0:
		a.response.Status = "completed_with_issues"
	default:
		a.response.Status = "completed"
	}

	if a.json {
		enc := json.NewEncoder(out)
		enc.SetEscapeHTML(false)
		if err := enc.Encode(a.response); err != nil {
			fmt.Fprintln(stderr, err)
			return 2
		}
		return a.code
	}
	if a.body != "" {
		if _, err := io.WriteString(out, a.body); err != nil {
			return 2
		}
	}
	for _, d := range a.response.Diagnostics {
		fmt.Fprintf(stderr, "%s %s", d.Severity, d.Code)
		if d.File != "" {
			fmt.Fprintf(stderr, " %s%s", d.File, diagnosticLocation(d))
		}
		fmt.Fprintf(stderr, " — %s\n", d.Message)
		if d.Suggestion != "" {
			fmt.Fprintln(stderr, d.Suggestion)
		}
	}
	return a.code
}

func (a *invocation) command(args []string) {
	global := flag.NewFlagSet("ket", flag.ContinueOnError)
	global.SetOutput(io.Discard)
	global.StringVar(&a.root, "root", "", "")
	global.BoolVar(&a.json, "json", false, "")
	global.BoolVar(&a.help, "help", false, "")
	var showVersion bool
	global.BoolVar(&showVersion, "version", false, "")
	if err := global.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			fmt.Fprint(a.out, usage)
			return
		}
		a.json = a.json || slices.Contains(args, "--json")
		a.response.Command = "ket"
		a.problem(2, "KET_INPUT_REQUIRED", "", err)
		return
	}
	global.Visit(func(f *flag.Flag) {
		if f.Name == "root" && a.root == "" {
			a.response.Command = "ket"
			a.problem(2, "KET_INPUT_REQUIRED", "", errors.New("--root requires a nonempty value"))
		}
	})
	if a.code != 0 {
		return
	}
	args = global.Args()
	if showVersion || len(args) == 1 && args[0] == "version" {
		fmt.Fprintf(a.out, "ket %s\n", version)
		return
	}
	if a.help || len(args) == 0 || args[0] == "help" {
		fmt.Fprint(a.out, usage)
		return
	}
	cmd, args := args[0], args[1:]
	if cmd == "task" && len(args) > 0 && slices.Contains([]string{"init", "status"}, args[0]) {
		cmd, args = "task "+args[0], args[1:]
	}
	if cmd == "question" && len(args) > 0 && args[0] == "init" {
		cmd, args = "question init", args[1:]
	}
	if cmd == "adr" && len(args) > 0 && args[0] == "init" {
		cmd, args = "adr init", args[1:]
	}
	if cmd == "repo" && len(args) > 0 && slices.Contains([]string{"bind", "list", "unbind"}, args[0]) {
		cmd, args = "repo "+args[0], args[1:]
	}
	a.response.Command = cmd
	flags := flag.NewFlagSet(cmd, flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	flags.StringVar(&a.root, "root", a.root, "")
	flags.BoolVar(&a.json, "json", a.json, "")
	flags.BoolVar(&a.help, "help", false, "")
	switch cmd {
	case "setup":
		flags.BoolVar(&a.yes, "yes", false, "")
		flags.BoolVar(&a.dryRun, "dry-run", false, "")
		flags.StringVar(&a.projectID, "project-id", "", "")
	case "doctor", "repo list":
		a.repoPathFlag(flags)
	case "repo bind":
		flags.BoolVar(&a.replace, "replace", false, "")
	case "repo unbind":
	case "impact":
		a.diffFlags(flags)
		a.repoRevFlag(flags)
		flags.StringVar(&a.revision, "knowledge-rev", "", "")
		flags.BoolVar(&a.scanWorktree, "worktree", false, "")
		flags.BoolVar(&a.noTableImpact, "no-table-impact", false, "")
		flags.Var(&stringSliceFlag{
			values: &a.searchRepos,
			validate: func(v string) error {
				if !validRepoID(v) {
					return fmt.Errorf("invalid repository ID %q", v)
				}
				return nil
			},
		}, "search-repo", "")
	case "scan":
		a.repoPathFlag(flags)
		a.repoRevFlag(flags)
		flags.StringVar(&a.revision, "knowledge-rev", "", "")
		flags.BoolVar(&a.scanDiscover, "discover", false, "")
		flags.BoolVar(&a.scanRuntimeOnly, "runtime-only", false, "")
		flags.Var(&stringSliceFlag{
			values: &a.scanContracts,
			validate: func(v string) error {
				if !idPattern.MatchString(v) {
					return fmt.Errorf("invalid contract ID %q", v)
				}
				return nil
			},
		}, "contract", "")
		flags.Var(&stringSliceFlag{values: &a.scanTables}, "table", "")
		flags.Var(&stringSliceFlag{
			values: &a.scanRepos,
			validate: func(v string) error {
				if !validRepoID(v) {
					return fmt.Errorf("invalid repository ID %q", v)
				}
				return nil
			},
		}, "repo", "")
	case "stale":
		a.repoPathFlag(flags)
		a.repoRevFlag(flags)
		flags.StringVar(&a.revision, "knowledge-rev", "", "")
		flags.Var(&stringSliceFlag{
			values: &a.staleCapabilities,
			validate: func(v string) error {
				if !idPattern.MatchString(v) {
					return fmt.Errorf("invalid capability ID %q", v)
				}
				return nil
			},
		}, "capability", "")
		flags.Var(&stringSliceFlag{
			values: &a.staleContracts,
			validate: func(v string) error {
				if !idPattern.MatchString(v) {
					return fmt.Errorf("invalid contract ID %q", v)
				}
				return nil
			},
		}, "contract", "")
	case "task init":
		flags.StringVar(&a.title, "title", "", "")
		flags.StringVar(&a.sourceType, "source-type", "unspecified", "")
		flags.StringVar(&a.source, "source", "", "")
		flags.StringVar(&a.owner, "owner", "", "")
		flags.StringVar(&a.stages, "stages", "", "")
		flags.StringVar(&a.revision, "knowledge-rev", "", "")
		flags.Var(&csvSliceFlag{
			values: &a.initRepos,
			validate: func(v string) error {
				if !validRepoID(v) {
					return fmt.Errorf("invalid repository ID %q", v)
				}
				return nil
			},
		}, "repo", "")
		flags.Var(&csvSliceFlag{
			values: &a.initCapabilities,
			validate: func(v string) error {
				if !idPattern.MatchString(v) {
					return fmt.Errorf("invalid capability ID %q", v)
				}
				return nil
			},
		}, "capability", "")
		flags.Var(&csvSliceFlag{
			values: &a.initContracts,
			validate: func(v string) error {
				if !idPattern.MatchString(v) {
					return fmt.Errorf("invalid contract ID %q", v)
				}
				return nil
			},
		}, "contract", "")
		flags.Var(&csvSliceFlag{
			values: &a.initQuestions,
			validate: func(v string) error {
				if !questionIDPattern.MatchString(v) {
					return fmt.Errorf("invalid question ID %q", v)
				}
				return nil
			},
		}, "question", "")
	case "task status":
		flags.StringVar(&a.revision, "knowledge-rev", "", "")
		flags.StringVar(&a.asOf, "as-of", "", "")
	case "question init":
		flags.StringVar(&a.questionCapability, "capability", "", "")
		flags.StringVar(&a.title, "title", "", "")
		flags.StringVar(&a.owner, "owner", "", "")
		flags.StringVar(&a.raisedBy, "raised-by", "", "")
		flags.StringVar(&a.raisedOn, "raised-on", "", "")
		flags.StringVar(&a.askedTo, "asked-to", "", "")
		flags.StringVar(&a.due, "due", "", "")
		flags.StringVar(&a.task, "task", "", "")
		flags.StringVar(&a.interimAssumption, "interim-assumption", "", "")
		flags.Var(&csvSliceFlag{
			values: &a.initRepos,
			validate: func(v string) error {
				if !validRepoID(v) {
					return fmt.Errorf("invalid repository ID %q", v)
				}
				return nil
			},
		}, "repo", "")
	case "adr init":
		flags.StringVar(&a.title, "title", "", "")
		flags.StringVar(&a.adrKind, "kind", "technical", "")
		flags.StringVar(&a.adrProvenance, "provenance", "written", "")
		flags.StringVar(&a.adrStatus, "status", "proposed", "")
		flags.Var(&csvSliceFlag{
			values: &a.initCapabilities,
			validate: func(v string) error {
				if !idPattern.MatchString(v) {
					return fmt.Errorf("invalid capability ID %q", v)
				}
				return nil
			},
		}, "capability", "")
		flags.Var(&csvSliceFlag{
			values: &a.initContracts,
			validate: func(v string) error {
				if !idPattern.MatchString(v) {
					return fmt.Errorf("invalid contract ID %q", v)
				}
				return nil
			},
		}, "contract", "")
		flags.Var(&csvSliceFlag{
			values: &a.initQuestions,
			validate: func(v string) error {
				if !questionIDPattern.MatchString(v) {
					return fmt.Errorf("invalid question ID %q", v)
				}
				return nil
			},
		}, "question", "")
		flags.Var(&csvSliceFlag{
			values: &a.adrSupersedes,
			validate: func(v string) error {
				if !idPattern.MatchString(v) {
					return fmt.Errorf("invalid decision ID %q", v)
				}
				return nil
			},
		}, "supersedes", "")
	case "validate":
		a.diffFlags(flags)
		a.repoRevFlag(flags)
		flags.BoolVar(&a.noTableImpact, "no-table-impact", false, "")
		flags.Var(&stringSliceFlag{
			values: &a.searchRepos,
			validate: func(v string) error {
				if !validRepoID(v) {
					return fmt.Errorf("invalid repository ID %q", v)
				}
				return nil
			},
		}, "search-repo", "")
		flags.StringVar(&a.scope, "scope", "worktree", "")
		flags.StringVar(&a.task, "task", "", "")
		flags.StringVar(&a.revision, "knowledge-rev", "", "")
		flags.StringVar(&a.asOf, "as-of", "", "")
		flags.StringVar(&a.governanceRev, "governance-baseline", "", "")
		flags.StringVar(&a.declarationPath, "change-declaration", "", "")
	case "context":
		a.diffFlags(flags)
		flags.StringVar(&a.task, "task", "", "")
		flags.BoolVar(&a.scanWorktree, "worktree", false, "")
		flags.Var(&csvSliceFlag{values: &a.contextFiles}, "files", "")
		flags.StringVar(&a.revision, "knowledge-rev", "", "")
		flags.StringVar(&a.format, "format", "", "")
		flags.IntVar(&a.maxMarkdownBytes, "max-bytes", 0, "")
		flags.BoolVar(&a.includeWorktree, "include-worktree", false, "")
		flags.BoolVar(&a.candidates, "include-candidates", false, "")
	default:
		if slices.Contains(args, "--help") || slices.Contains(args, "-h") {
			fmt.Fprint(a.out, usage)
			a.response.Command = ""
			return
		}
		a.response.Command = "ket"
		a.json = a.json || slices.Contains(args, "--json")
		a.problem(2, "KET_INPUT_REQUIRED", "", fmt.Errorf("unknown command %q; see ket --help", cmd))
		return
	}

	// FlagSet stops at operands. Parse successive spans so options can follow the task slug.
	operands := []string{}
	for len(args) > 0 {
		if err := flags.Parse(args); err != nil {
			if errors.Is(err, flag.ErrHelp) {
				a.help = true
				break
			}
			a.json = a.json || slices.Contains(args, "--json")
			a.problem(2, "KET_INPUT_REQUIRED", "", err)
			return
		}
		args = flags.Args()
		if len(args) > 0 {
			operands, args = append(operands, args[0]), args[1:]
		}
	}
	if a.help {
		fmt.Fprint(a.out, usage)
		a.response.Command = ""
		return
	}
	flags.Visit(func(f *flag.Flag) {
		if f.Name == "max-bytes" {
			a.hasMaxBytes = true
		}
		empty := f.Value.String() == ""
		if empty && f.Name != "format" && f.Name != "repo-path" {
			a.problem(2, "KET_INPUT_REQUIRED", "", fmt.Errorf("--%s requires a nonempty value", f.Name))
		}
	})
	if a.code != 0 {
		return
	}
	expected := map[string]int{"task init": 1, "task status": 1, "repo bind": 2, "repo unbind": 1}[cmd]
	if len(operands) != expected {
		a.problem(2, "KET_INPUT_REQUIRED", "", fmt.Errorf("invalid operands for %s; see ket --help", cmd))
		return
	}
	switch cmd {
	case "task init", "task status":
		a.task = operands[0]
	case "repo bind":
		a.repoID, a.repoPath = operands[0], operands[1]
	case "repo unbind":
		a.repoID = operands[0]
	}
	if expected != 0 && strings.HasPrefix(cmd, "repo ") && !validRepoID(a.repoID) {
		a.problem(2, "KET_INPUT_REQUIRED", "", fmt.Errorf("invalid repository ID %q", a.repoID))
		return
	}
	hasTask := a.task != "" || cmd == "task init" || cmd == "task status"
	if hasTask && !validTaskSlug(a.task) {
		a.problem(2, "KET_INPUT_REQUIRED", "", fmt.Errorf("invalid task slug %q; expected NNN-name (001-999)", a.task))
		return
	}
	if !a.validOptions(cmd) {
		return
	}
	var err error
	a.contracts, err = v2.Compile()
	if err != nil {
		a.problem(2, "KET_CONFIG_INVALID", "", err)
		return
	}
	switch cmd {
	case "setup":
		a.setup()
	case "doctor":
		a.doctor()
	case "repo bind", "repo unbind", "repo list":
		a.localRepositories(cmd)
	case "impact":
		a.impact()
	case "scan":
		a.scan()
	case "stale":
		a.stale()
	case "task init":
		a.initTask()
	case "task status":
		a.taskStatus()
	case "question init":
		a.initQuestion()
	case "adr init":
		a.initADR()
	case "validate":
		a.validate()
	case "context":
		a.taskContext()
	}
}

func (a *invocation) validOptions(cmd string) bool {
	var why string
	switch cmd {
	case "impact":
		switch {
		case a.base == "" && !a.scanWorktree:
			why = "impact requires --base REV unless --worktree is set"
		case a.compareHead != "" && a.scanWorktree:
			why = "--head and --worktree are mutually exclusive"
		}
	case "validate":
		if a.asOf != "" {
			if _, err := parseStrictDate(a.asOf); err != nil {
				why = "--as-of must be a valid YYYY-MM-DD date"
				break
			}
		}
		switch {
		case a.scope != "baseline" && (a.scope != "worktree" || a.revision != ""):
			why = "use --scope worktree or baseline; --knowledge-rev requires baseline"
		case a.codePR():
			hasRange := a.repoID != "" && a.base != "" && a.compareHead != ""
			if !hasRange {
				why = "code PR validation requires --repo ID, --base SHA and --head SHA"
			} else if a.governanceRev == "" {
				a.problem(2, "KET_GOVERNANCE_BASELINE_REQUIRED", "", errors.New("supply --governance-baseline SHA"))
				return false
			}
		}
	case "task status":
		if a.asOf != "" && !isStrictDate(a.asOf) {
			why = "--as-of must be a valid YYYY-MM-DD date"
		}
	case "question init":
		switch {
		case a.questionCapability != "" && !idPattern.MatchString(a.questionCapability):
			why = fmt.Sprintf("invalid capability ID %q", a.questionCapability)
		case a.raisedOn != "" && !isStrictDate(a.raisedOn):
			why = "--raised-on must be a valid YYYY-MM-DD date"
		case a.due != "" && !isStrictDate(a.due):
			why = "--due must be a valid YYYY-MM-DD date"
		}
	case "adr init":
		switch {
		case a.adrKind != "technical" && a.adrKind != "product":
			why = "--kind must be technical or product"
		case !slices.Contains([]string{"written", "oral_recorded", "code_derived", "ai_draft"}, a.adrProvenance):
			why = "--provenance must be written, oral_recorded, code_derived or ai_draft"
		case !slices.Contains([]string{"proposed", "accepted", "superseded"}, a.adrStatus):
			why = "--status must be proposed, accepted or superseded"
		}
	case "context":
		modes := 0
		for _, provided := range []bool{a.task != "", a.scanWorktree, len(a.contextFiles) > 0, a.base != ""} {
			if provided {
				modes++
			}
		}
		invalidBudget := a.maxMarkdownBytes < 1024 || a.maxMarkdownBytes > contextBodySize
		conflictingFormat := a.json && a.format != "" && !a.hasMaxBytes
		switch {
		case a.compareHead != "" && a.base == "":
			why = "--head requires --base REV"
		case modes != 1:
			why = "context requires exactly one of --task SLUG, --worktree, --files PATH[,PATH...] or --base REV"
		case a.task == "" && a.includeWorktree:
			why = "--include-worktree requires --task SLUG"
		case a.task != "" && (a.repoID != "" || len(a.repoPaths) > 0):
			why = "--repo and --repo-path require --worktree, --files or --base"
		case a.format != "" && a.format != "markdown":
			why = "the supported --format is markdown"
		case conflictingFormat:
			why = "--json and --format are mutually exclusive"
		case a.candidates && a.format != "markdown":
			why = "--include-candidates requires --format markdown"
		case a.hasMaxBytes && a.format != "markdown":
			why = "--max-bytes requires --format markdown"
		case a.hasMaxBytes && invalidBudget:
			why = fmt.Sprintf("--max-bytes must be between 1024 and %d", contextBodySize)
		}
	}
	if why != "" {
		a.problem(2, "KET_INPUT_REQUIRED", "", errors.New(why))
		return false
	}
	return true
}

func diagnosticLocation(d v2.Diagnostic) string {
	if d.Location == nil {
		return ""
	}
	return *d.Location
}

func (a *invocation) diagnose(code, severity, file, message string) {
	a.response.Diagnostics = append(a.response.Diagnostics, v2.Diagnostic{
		Code: code, Severity: severity, File: file, Message: message,
	})
}

func (a *invocation) problem(exit int, code, file string, err error) {
	a.code = max(a.code, exit)
	a.diagnose(code, "ERROR", file, err.Error())
}

func (a *invocation) review(code, file, message string) {
	a.diagnose(code, "REVIEW_REQUIRED", file, message)
}

func optional(value string) *string {
	if value == "" {
		return nil
	}
	return &value
}

func terminal(stream any) bool {
	f, ok := stream.(*os.File)
	return ok && isTerminal(f)
}
