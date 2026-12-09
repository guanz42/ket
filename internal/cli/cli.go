package cli

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"

	"ket/internal/gitlocal"
)

const version = "0.3.0"

const usage = `Usage: ket [--root DIR] [--json] <command> [options]

Commands:
  init       Initialize .ket/ in a Git worktree
  add        Create a rule, ADR, or question
  context    Assemble knowledge matched to target files
  check      Check knowledge structure, staleness, and coverage
  ls         List knowledge documents
  version    Print the KET version
  help       Show usage

Use ket <command> --help for command options.
`

type invocation struct {
	ctx    context.Context
	out    io.Writer
	errOut io.Writer
	root   string
	json   bool
	help   bool
}

func Run(ctx context.Context, args []string, _ io.Reader, stdout, stderr io.Writer) int {
	a := &invocation{ctx: ctx, out: stdout, errOut: stderr}
	flags := a.flags("ket")
	showVersion := flags.Bool("version", false, "print the version")
	if err := flags.Parse(args); err != nil {
		return a.fail(err)
	}
	if *showVersion {
		return a.printVersion()
	}
	args = flags.Args()
	if a.help || len(args) == 0 {
		return a.printHelp(usage)
	}
	command, args := args[0], args[1:]
	switch command {
	case "init":
		return a.init(args)
	case "add":
		return a.add(args)
	case "context":
		return a.context(args)
	case "check":
		return a.check(args)
	case "ls":
		return a.ls(args)
	case "version", "help":
		if _, stop, code := a.parse(a.flags(command), args, usage); stop {
			return code
		}
		if command == "version" {
			return a.printVersion()
		}
		return a.printHelp(usage)
	default:
		return a.fail(fmt.Errorf("unknown command %q; see ket --help", command))
	}
}

func (a *invocation) flags(name string) *flag.FlagSet {
	flags := flag.NewFlagSet(name, flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	flags.StringVar(&a.root, "root", a.root, "override the Git worktree root (or use KET_ROOT)")
	flags.BoolVar(&a.json, "json", a.json, "output JSON")
	flags.BoolVar(&a.help, "help", a.help, "show usage")
	flags.BoolVar(&a.help, "h", a.help, "show usage")
	return flags
}

func (a *invocation) parse(flags *flag.FlagSet, args []string, help string) ([]string, bool, int) {
	if err := flags.Parse(args); err != nil {
		return nil, true, a.fail(err)
	}
	if a.help {
		return nil, true, a.printHelp(help + "\n")
	}
	if flags.NArg() > 0 && flags.Name() != "add" {
		return nil, true, a.fail(fmt.Errorf("unexpected argument %q", flags.Arg(0)))
	}
	return flags.Args(), false, 0
}

func (a *invocation) repo() (*gitlocal.Repository, error) {
	git, err := exec.LookPath("git")
	if err != nil {
		return nil, err
	}
	git, err = filepath.Abs(git)
	if err != nil {
		return nil, err
	}
	root := a.root
	if root == "" {
		root = os.Getenv("KET_ROOT")
	}
	if root != "" {
		dir, err := filepath.Abs(root)
		if err != nil {
			return nil, err
		}
		return gitlocal.Open(a.ctx, git, dir)
	}
	dir, err := os.Getwd()
	if err != nil {
		return nil, err
	}
	return gitlocal.Discover(a.ctx, git, dir)
}

func (a *invocation) printVersion() int {
	return a.output(map[string]string{"version": version}, "ket "+version+"\n", 0)
}

func (a *invocation) printHelp(help string) int {
	return a.output(map[string]string{"help": help}, help, 0)
}

func (a *invocation) output(payload any, message string, code int) int {
	var err error
	if a.json {
		encoder := json.NewEncoder(a.out)
		encoder.SetEscapeHTML(false)
		err = encoder.Encode(payload)
	} else {
		_, err = io.WriteString(a.out, message)
	}
	if err != nil {
		fmt.Fprintln(a.errOut, "ket:", err)
		return 2
	}
	return code
}

func (a *invocation) fail(err error) int {
	if a.json {
		return a.output(map[string]string{"error": err.Error()}, "", 2)
	}
	fmt.Fprintln(a.errOut, "ket:", err)
	return 2
}

func knowledgeErrors(problems []string) error {
	errs := make([]error, 0, len(problems))
	for _, problem := range problems {
		errs = append(errs, errors.New(problem))
	}
	return errors.Join(errs...)
}
