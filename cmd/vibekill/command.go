// This file defines the commands of vibekill with their flags.

package main

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"slices"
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
	{"decide", "[flags] [dir...]", "ask a decision model about the code",
		"Asks a decision model questions about the code in each dir and its subdirectories, by\ndefault the current one. The questions are about the meaning of the code, such as whether\na comment only repeats it. The code is sent to Google, with the API key in GEMINI_API_KEY.\nThe answers are printed as hints, so the exit code is 0 with or without them.", runDecide},
	{"deps", "[flags] [dir]", "show which directories import which",
		"Shows the dependencies between all directories of the repository. With dir, shows what\nthe files in it and its subdirectories import, and which directories import them.\nThe directory can be in another repository, and the root of a repository shows all of it.\nImports of test files are left out.", runDeps},
	{"explain", "[flags] <dir> [<imported dir>]", "show which imports the rules allow",
		"Shows what the import rules let the files directly in dir import, and which directories may\nimport them, with the line of each rule. With two directories, says whether the first may\nimport the second. The exit code is 1 if it may not.", runExplain},
	{"dismiss", "[flags] [file:line:check] [dir...]", "hide a hint that is wrong, with a reason",
		"Hides the hint at file:line, because the code is fine as it is. The hint and\nthe -reason are stored in " + dismissedFile + " at the repository root. The hint is shown\nagain if its line is deleted there. Each dir is what to check for hints, by default the current one.", runDismiss},
	{"config", "[flags]", "show the default configuration",
		"Prints the default configuration.", runConfig},
}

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

// files is the value of a flag that can be given several times.
type files []string

func (f *files) String() string { return strings.Join(*f, ", ") }

func (f *files) Set(name string) error {
	*f = append(*f, name)
	return nil
}

func configFlag(fs *flag.FlagSet) *files {
	var f files
	fs.Var(&f, "config", "YAML `file` with checks and settings; can be repeated, and later files change the entries of earlier ones (default .vibekill.yaml at the repository root, if it exists)")
	return &f
}

func langFlag(fs *flag.FlagSet) *string {
	return fs.String("lang", "", "comma-separated `languages` to read (default all)")
}

// selection holds the flags -only and -skip, which are lists of names
// separated by commas. The zero value selects everything.
type selection struct{ only, skip string }

func selectionFlags(fs *flag.FlagSet, what string) *selection {
	var s selection
	fs.StringVar(&s.only, "only", "", "comma-separated `"+what+"` to run, without the others")
	fs.StringVar(&s.skip, "skip", "", "comma-separated `"+what+"` to skip")
	return &s
}

// off returns the names in on that do not run: those that -only leaves out and
// those that -skip has. A name in the flags that is not in on is an error.
// The names of questions may leave out decide/.
func (s selection) off(on []string) ([]string, error) {
	parse := func(option, list string) ([]string, error) {
		var out []string
		for _, name := range strings.Split(list, ",") {
			if name = strings.TrimSpace(name); name == "" {
				continue
			}
			i := slices.IndexFunc(on, func(n string) bool { return n == name || n == "decide/"+name })
			if i < 0 {
				return nil, fmt.Errorf("%s: %s is unknown or turned off", option, name)
			}
			out = append(out, on[i])
		}
		return out, nil
	}
	only, err := parse("-only", s.only)
	if err != nil {
		return nil, err
	}
	skip, err := parse("-skip", s.skip)
	if err != nil {
		return nil, err
	}
	var off []string
	for _, n := range on {
		if len(only) > 0 && !slices.Contains(only, n) || slices.Contains(skip, n) {
			off = append(off, n)
		}
	}
	return off, nil
}

// newScope returns the scope of a run over dirs with the checks that sel
// leaves on.
func newScope(configs files, langs string, sel selection, dirs []string) (scope, error) {
	s := scope{dirs: roots(dirs), root: repoRoot(".")}
	var err error
	if s.cfg, err = load(configs, s.root); err != nil {
		return s, err
	}
	if s.checks, err = s.cfg.checks(); err != nil {
		return s, err
	}
	var on []string
	for _, c := range s.checks {
		on = append(on, c.Name)
	}
	off, err := sel.off(on)
	if err != nil {
		return s, fmt.Errorf("%w; vibekill config -checks lists the checks", err)
	}
	s.cfg.disable(off)
	s.checks = slices.DeleteFunc(s.checks, func(c vibekill.Check) bool { return slices.Contains(off, c.Name) })
	s.langs, err = selectLangs(allLangs(), langs)
	return s, err
}

func runCheck(fs *flag.FlagSet, args []string) (bool, error) {
	var diff diffFlag
	fs.Var(&diff, "diff", "check only lines changed since the mark (see -mark), or since HEAD without one; -diff=REV checks the changes since the merge base of REV and HEAD, such as -diff=main for the branch")
	verbose := fs.Bool("v", false, "also list hints without -diff")
	mark := fs.Bool("mark", false, "record the working tree and its findings as the session start for -diff, and exit")
	sel := selectionFlags(fs, "checks")
	langs, configs := langFlag(fs), configFlag(fs)
	dirs, err := parse(fs, args)
	if err != nil {
		return false, err
	}
	s, err := newScope(*configs, *langs, *sel, dirs)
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
	warnSkipped(r.Skipped)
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
	configs := configFlag(fs)
	args, err := parse(fs, args)
	if err != nil {
		return false, err
	}
	if len(args) != 1 && len(args) != 2 {
		return false, errors.New("explain takes one or two directories")
	}
	root := repoRoot(".")
	cfg, err := load(*configs, root)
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
	warnSkipped(r.Skipped)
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

func runDismiss(fs *flag.FlagSet, args []string) (bool, error) {
	reason := fs.String("reason", "", "`why` the code is fine as it is")
	list := fs.Bool("list", false, "list the dismissed hints at their positions, with the reasons, and exit")
	prune := fs.Bool("prune", false, "remove the dismissals whose hint no longer occurs, and exit")
	configs := configFlag(fs)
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
			return false, errors.New("dismiss needs the hint as file:line:check, or -list or -prune")
		}
		where, rest = rest[0], rest[1:]
	}
	s, err := newScope(*configs, "", selection{}, rest)
	if err != nil {
		return false, err
	}
	switch {
	case *list:
		return true, s.listDismissed()
	case *prune:
		return true, s.prune()
	}
	return true, s.dismissHint(where, *reason)
}

func runConfig(fs *flag.FlagSet, args []string) (bool, error) {
	list := fs.Bool("checks", false, "list the checks with their settings in this repository and descriptions instead")
	configs := configFlag(fs)
	rest, err := parse(fs, args)
	if err != nil {
		return false, err
	}
	if len(rest) > 0 {
		return false, errors.New("config takes no arguments")
	}
	if !*list {
		if len(*configs) > 0 {
			return false, errors.New("config prints the defaults: use -config only with -checks")
		}
		_, err := os.Stdout.Write(defaultConfig)
		return true, err
	}
	cfg, err := load(*configs, repoRoot("."))
	if err != nil {
		return false, err
	}
	for _, c := range allChecks(cfg) {
		fmt.Printf("%-28s %-6s %s\n", c.Name, cfg.Checks[c.Name], c.Doc)
	}
	return true, nil
}
