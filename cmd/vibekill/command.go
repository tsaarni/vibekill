// This file defines the commands of vibekill with their flags.

package main

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/tsaarni/vibekill"
	"github.com/tsaarni/vibekill/check/deps"
)

// command is one command of vibekill, such as check.
type command struct {
	name string
	// args is what follows the name in the usage line.
	args string
	// short is the line about the command in the list of commands.
	short string
	// doc is printed before the flags in the help of the command.
	doc string
	// run adds its flags to fs, parses args and does the work. It returns
	// false for the exit code 1.
	run func(fs *flag.FlagSet, args []string) (bool, error)
}

var commands = []command{
	{"check", "[flags] [dir...]", "find problems",
		"Checks the code in each dir and its subdirectories, by default the current one.\nThe exit code is 1 if a check set to error finds something.", runCheck},
	{"deps", "[flags] [dir]", "show which directories import which",
		"Shows the dependencies between all directories of the repository. With dir, shows what\nthe files in it and its subdirectories import, and which directories import them.\nThe directory can be in another repository, and the root of a repository shows all of it.\nImports of test files are left out.", runDeps},
	{"explain", "[flags] <dir> [<imported dir>]", "show which imports the rules allow",
		"Shows what the import rules let the files directly in dir import, and which directories may\nimport them, with the line of each rule. With two directories, says whether the first may\nimport the second. The exit code is 1 if it may not.", runExplain},
	{"judge", "[flags] [file:line:check] [dir...]", "mark a hint as reviewed, so that it is no longer shown",
		"Marks the hint at file:line as reviewed, so that it is no longer shown. The hint and\nthe -reason are stored in " + judgedFile + " at the repository root. The hint is shown\nagain if its line is deleted there. Each dir is what to check for hints, by default the current one.", runJudge},
	{"config", "[flags]", "show the default configuration",
		"Prints the default configuration.", runConfig},
}

// usage writes the list of commands to w.
func usage(w io.Writer) {
	fmt.Fprint(w, "Usage: vibekill <command> [flags] [arguments]\n\n")
	for _, c := range commands {
		fmt.Fprintf(w, "  %-9s %s\n", c.name, c.short)
	}
	fmt.Fprint(w, "\nvibekill <command> -h shows the flags of a command.\n")
}

// flags returns an empty flag set for c, which exits on errors and on -h.
func (c command) flags() *flag.FlagSet {
	fs := flag.NewFlagSet(c.name, flag.ExitOnError)
	fs.Usage = func() {
		fmt.Fprintf(fs.Output(), "Usage: vibekill %s %s\n\n%s\n\n", c.name, c.args, c.doc)
		fs.PrintDefaults()
	}
	return fs
}

// parse parses args with fs and returns the arguments that are not flags.
// Flags may come after them, but not after "--".
func parse(fs *flag.FlagSet, args []string) ([]string, error) {
	var rest []string
	for {
		if err := fs.Parse(args); err != nil {
			return nil, err
		}
		if n := len(args) - fs.NArg(); fs.NArg() == 0 || n > 0 && args[n-1] == "--" {
			return append(rest, fs.Args()...), nil
		}
		rest = append(rest, fs.Arg(0))
		args = fs.Args()[1:]
	}
}

func configFlag(fs *flag.FlagSet) *string {
	return fs.String("config", "", "YAML `file` with checks and settings (default .vibekill.yaml at the repository root, if it exists)")
}

func langFlag(fs *flag.FlagSet) *string {
	return fs.String("lang", "", "comma-separated `languages` to read (default all)")
}

// newScope returns the scope of a run over dirs, without the checks that
// disable names, separated by commas.
func newScope(configPath, langs, disable string, dirs []string) (scope, error) {
	s := scope{dirs: roots(dirs), root: repoRoot(".")}
	var err error
	if s.cfg, err = load(configPath, s.root); err != nil {
		return s, err
	}
	var off []string
	for _, name := range strings.Split(disable, ",") {
		if name = strings.TrimSpace(name); name != "" {
			off = append(off, name)
		}
	}
	s.cfg.disable(off)
	if s.checks, err = s.cfg.checks(); err != nil {
		return s, err
	}
	s.langs, err = selectLangs(allLangs(), langs)
	return s, err
}

func runCheck(fs *flag.FlagSet, args []string) (bool, error) {
	var diff diffFlag
	fs.Var(&diff, "diff", "check only lines changed since the mark (see -mark), or since HEAD without one; -diff=REV checks the changes since the merge base of REV and HEAD, such as -diff=main for the branch")
	verbose := fs.Bool("v", false, "also list hints without -diff")
	mark := fs.Bool("mark", false, "record the working tree and its findings as the session start for -diff, and exit")
	disable := fs.String("disable", "", "comma-separated `checks` to skip")
	langs, configPath := langFlag(fs), configFlag(fs)
	dirs, err := parse(fs, args)
	if err != nil {
		return false, err
	}
	s, err := newScope(*configPath, *langs, *disable, dirs)
	if err != nil {
		return false, err
	}
	for _, dir := range s.dirs {
		if _, err := os.Stat(dir); err != nil && diff.set && diff.rev == "" {
			return false, fmt.Errorf("%w; to compare with a revision, write -diff=%s", err, dir)
		}
	}
	if *mark {
		return true, s.mark()
	}
	return s.check(diff, *verbose)
}

func runDeps(fs *flag.FlagSet, args []string) (bool, error) {
	langs := langFlag(fs)
	dirs, err := parse(fs, args)
	if err != nil {
		return false, err
	}
	if len(dirs) > 1 {
		return false, errors.New("deps takes one directory")
	}
	selected, err := selectLangs(allLangs(), *langs)
	if err != nil {
		return false, err
	}
	root, dir := repoRoot("."), "."
	if len(dirs) == 1 {
		arg := roots(dirs)[0]
		if _, err := os.Stat(arg); err != nil {
			return false, err
		}
		root = repoRoot(arg)
		if dir, err = repoDir(arg, root); err != nil {
			return false, err
		}
	}
	var out bytes.Buffer
	r, err := vibekill.Run([]string{root}, selected, []vibekill.Check{deps.Print(&out, root, dir)}, nil)
	if err != nil {
		return false, err
	}
	warnSkipped(r)
	if out.Len() == 0 {
		return false, fmt.Errorf("no supported source files in %s", dir)
	}
	if dir == "." {
		fmt.Print(deps.Intro)
	}
	_, err = out.WriteTo(os.Stdout)
	return true, err
}

func runExplain(fs *flag.FlagSet, args []string) (bool, error) {
	configPath := configFlag(fs)
	args, err := parse(fs, args)
	if err != nil {
		return false, err
	}
	if len(args) != 1 && len(args) != 2 {
		return false, errors.New("explain takes one or two directories")
	}
	root := repoRoot(".")
	cfg, err := load(*configPath, root)
	if err != nil {
		return false, err
	}
	rules := deps.Rules(cfg.Settings.Deps.Imports)
	if len(rules) == 0 {
		return false, errors.New("the configuration has no import rules, so any directory may import any other")
	}
	var dirs []string
	for _, dir := range roots(args) {
		rel, err := repoDir(dir, root)
		if err != nil {
			return false, err
		}
		if info, err := os.Stat(dir); err != nil || !info.IsDir() {
			fmt.Fprintf(os.Stderr, "note: %s is not a directory now\n", dir)
		}
		dirs = append(dirs, rel)
	}
	if len(dirs) == 2 {
		return rules.ExplainImport(os.Stdout, dirs[0], dirs[1])
	}
	seen := map[string]bool{}
	r, err := vibekill.Run([]string{root}, allLangs(), []vibekill.Check{deps.Dirs(seen, root)}, nil)
	if err != nil {
		return false, err
	}
	warnSkipped(r)
	return true, rules.Explain(os.Stdout, seen, dirs[0])
}

// repoDir returns dir relative to the repository at root, or an error if it
// is outside.
func repoDir(dir, root string) (string, error) {
	rel := relPath(dir, root)
	if rel == ".." || strings.HasPrefix(rel, "../") {
		return "", fmt.Errorf("%s is not in the repository %s", dir, root)
	}
	return rel, nil
}

func runJudge(fs *flag.FlagSet, args []string) (bool, error) {
	reason := fs.String("reason", "", "`why` the code is fine as it is")
	list := fs.Bool("list", false, "list the judged hints at their positions, with the reasons, and exit")
	prune := fs.Bool("prune", false, "remove the judgments whose hint no longer occurs, and exit")
	configPath := configFlag(fs)
	rest, err := parse(fs, args)
	if err != nil {
		return false, err
	}
	where := ""
	switch {
	case *list && *prune, (*list || *prune) && *reason != "":
		return false, errors.New("use only one of -reason, -list and -prune")
	case !*list && !*prune:
		if len(rest) == 0 {
			return false, errors.New("judge needs the hint as file:line:check, or -list or -prune")
		}
		where, rest = rest[0], rest[1:]
	}
	s, err := newScope(*configPath, "", "", rest)
	if err != nil {
		return false, err
	}
	switch {
	case *list:
		return true, s.listJudged()
	case *prune:
		return true, s.prune()
	}
	return true, s.judgeHint(where, *reason)
}

func runConfig(fs *flag.FlagSet, args []string) (bool, error) {
	list := fs.Bool("checks", false, "list the checks with their settings in this repository and descriptions instead")
	configPath := configFlag(fs)
	rest, err := parse(fs, args)
	if err != nil {
		return false, err
	}
	if len(rest) > 0 {
		return false, errors.New("config takes no arguments")
	}
	if !*list {
		if *configPath != "" {
			return false, errors.New("config prints the defaults: use -config only with -checks")
		}
		_, err := os.Stdout.Write(defaultConfig)
		return true, err
	}
	cfg, err := load(*configPath, repoRoot("."))
	if err != nil {
		return false, err
	}
	for _, c := range allChecks(cfg) {
		fmt.Printf("%-28s %-6s %s\n", c.Name, cfg.Checks[c.Name], c.Doc)
	}
	return true, nil
}
