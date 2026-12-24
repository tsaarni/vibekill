// This file defines the commands of vibekill with their flags.

package main

import (
	"flag"
	"fmt"
	"io"
	"slices"
	"strings"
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

// diffFlag is -diff, which takes an optional revision: -diff or -diff=REV.
type diffFlag struct {
	set bool
	rev string
}

func (d *diffFlag) String() string   { return d.rev }
func (d *diffFlag) IsBoolFlag() bool { return true }

func (d *diffFlag) Set(s string) error {
	d.set, d.rev = s != "false", s
	if s == "true" || s == "false" {
		d.rev = ""
	}
	return nil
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
