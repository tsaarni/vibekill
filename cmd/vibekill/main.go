// Vibekill checks Go, TypeScript and Java code for comments that are missing,
// too long or only repeat the code, and for code patterns that agents overuse.
//
// Usage:
//
//	vibekill [flags] [dir...]
//
// Each dir, by default ".", is walked recursively. Checks are set in a YAML
// file; -defaults prints the defaults and -checks lists the checks. The exit
// code is 1 if a check set to error finds something, 2 on errors.
package main

import (
	"cmp"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/tsaarni/vibekill"
	"github.com/tsaarni/vibekill/check/api"
	"github.com/tsaarni/vibekill/check/comments"
	"github.com/tsaarni/vibekill/check/patterns"
	"github.com/tsaarni/vibekill/check/reuse"
	"github.com/tsaarni/vibekill/check/size"
	"github.com/tsaarni/vibekill/lang/golang"
	"github.com/tsaarni/vibekill/lang/java"
	"github.com/tsaarni/vibekill/lang/typescript"
)

func main() {
	configPath := flag.String("config", "", "YAML file with checks and settings (default .vibekill.yaml if it exists)")
	defaults := flag.Bool("defaults", false, "print the default configuration and exit")
	list := flag.Bool("checks", false, "list the checks with their settings and descriptions, and exit")
	disable := flag.String("disable", "", "comma-separated checks to skip")
	langFlag := flag.String("lang", "", "comma-separated languages to check (default all registered)")
	verbose := flag.Bool("v", false, "also list hints without -diff")
	var diff diffFlag
	flag.Var(&diff, "diff", "check only lines changed since the mark (see -mark), or since HEAD without one; -diff=REV checks the changes since the merge base of REV and HEAD, such as -diff=main for the branch")
	mark := flag.Bool("mark", false, "record the working tree and its findings as the session start for -diff, and exit")
	judgeAt := flag.String("judge", "", "record the hint at file:line, or file:line:check, as a false positive with -reason, and exit")
	reason := flag.String("reason", "", "with -judge, why the hint is wrong here")
	prune := flag.Bool("prune", false, "remove judgments whose finding no longer occurs")
	flag.Parse()
	if *defaults {
		os.Stdout.Write(defaultConfig)
		return
	}

	cfg, err := load(*configPath)
	if err != nil {
		fail(err)
	}
	if *list {
		for _, c := range allChecks(cfg) {
			fmt.Printf("%-22s %-6s %s\n", c.Name, cfg.Checks[c.Name], c.Doc)
		}
		return
	}
	for _, name := range strings.Split(*disable, ",") {
		if name = strings.TrimSpace(name); name != "" {
			cfg.Checks[name] = "off"
		}
	}
	checks, err := enabled(allChecks(cfg), cfg.Checks)
	if err != nil {
		fail(err)
	}
	langs, err := selectLangs(allLangs(), *langFlag)
	if err != nil {
		fail(err)
	}
	dirs := roots(flag.Args())
	for _, dir := range dirs {
		if _, err := os.Stat(dir); err != nil && diff.set && diff.rev == "" {
			fail(fmt.Errorf("%w; to compare with a revision, write -diff=%s", err, dir))
		}
	}
	root := repoRoot()
	var changed *vibekill.Changed
	var before map[string]bool // findings at the mark
	since := ""                // what -diff compares with
	switch {
	case *mark:
		commit, err := snapshot()
		if err != nil {
			fail(err)
		}
		r := run(dirs, langs, checks, nil)
		var keys []string
		for _, f := range r.Findings {
			keys = append(keys, key(f, root))
		}
		if err := writeMark(commit, keys); err != nil {
			fail(err)
		}
		fmt.Printf("Marked the session start: %d %s now will not count as new with -diff.\n", len(keys), plural(len(keys), "finding"))
		return
	case diff.set && diff.rev == "":
		var commit string
		commit, before, err = readMark()
		switch {
		case err == nil:
			since = "the mark"
			changed, err = vibekill.ChangedFrom(commit)
		case errors.Is(err, errNoMark):
			since = "HEAD"
			changed, err = vibekill.ChangedSince("HEAD")
		}
	case diff.set:
		since = diff.rev
		changed, err = vibekill.ChangedSince(diff.rev)
	}
	if err != nil {
		fail(err)
	}
	if *judgeAt != "" && changed != nil {
		fail(errors.New("-judge checks the whole tree: leave out -diff"))
	}
	r := run(dirs, langs, checks, changed)
	j, err := loadJudgments(root)
	if err != nil {
		fail(err)
	}
	if *judgeAt != "" {
		if err := judge(r, cfg.Checks, *judgeAt, *reason, root, j); err != nil {
			fail(err)
		}
		fmt.Printf("Recorded in %s; commit it with the change.\n", judgedFile)
		return
	}
	live, notes := sift(r, checks, cfg.Checks, j, before, changed != nil, root)
	if changed == nil {
		if stale := j.stale(live, inRun(dirs, langs, checks), root); len(stale) > 0 {
			if *prune {
				err = j.remove(stale)
				notes = append(notes, fmt.Sprintf("Removed %d stale %s from %s.", len(stale), plural(len(stale), "judgment"), judgedFile))
			} else {
				notes = append(notes, fmt.Sprintf("Stale judgments in %s: %d; -prune removes them.", judgedFile, len(stale)))
			}
			if err != nil {
				fail(err)
			}
		}
	}
	if !report(r, checks, cfg.Checks, *verbose || diff.set, since, notes) {
		os.Exit(1)
	}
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

func run(dirs []string, langs []vibekill.Language, checks []vibekill.Check, changed *vibekill.Changed) *vibekill.Result {
	r, err := vibekill.Run(dirs, langs, checks, changed)
	if err != nil {
		fail(err)
	}
	for _, err := range r.Skipped {
		fmt.Fprintf(os.Stderr, "warning: skipped %v\n", err)
	}
	return r
}

// sift drops judged hints and, with a mark, the findings the mark had, and
// says how many it dropped. It returns the keys of all findings of the run.
// With -diff, ratchet findings report growth, so neither drops them.
func sift(r *vibekill.Result, checks []vibekill.Check, limits map[string]string, j *judgments, before map[string]bool, diff bool, root string) (map[string]bool, []string) {
	ratchet := map[string]bool{}
	for _, c := range checks {
		ratchet[c.Name] = c.Ratchet && diff
	}
	live := map[string]bool{}
	judged, old := 0, 0
	r.Findings = slices.DeleteFunc(r.Findings, func(f vibekill.Finding) bool {
		k := key(f, root)
		live[k] = true
		switch {
		case ratchet[f.Check]:
			return false
		case limits[f.Check] != "error" && j.keys[k]:
			judged++
			return true
		case before[k]:
			old++
			return true
		}
		return false
	})
	var notes []string
	if judged > 0 {
		notes = append(notes, fmt.Sprintf("%d judged %s not shown (%s).", judged, plural(judged, "hint"), judgedFile))
	}
	if old > 0 {
		notes = append(notes, fmt.Sprintf("%d %s from before the mark not shown.", old, plural(old, "finding")))
	}
	return live, notes
}

func allChecks(cfg *config) []vibekill.Check {
	return slices.Concat(comments.Checks(cfg.Settings.Comments), patterns.Checks(cfg.Settings.Patterns), reuse.Checks(), api.Checks(), size.Checks(cfg.Settings.Size))
}

func allLangs() []vibekill.Language {
	return []vibekill.Language{golang.New(), typescript.New(), java.New()}
}

func selectLangs(available []vibekill.Language, filter string) ([]vibekill.Language, error) {
	if strings.TrimSpace(filter) == "" {
		return available, nil
	}
	byName := map[string]vibekill.Language{}
	for _, l := range available {
		byName[strings.ToLower(l.Name())] = l
		for _, alias := range l.Aliases() {
			byName[strings.ToLower(alias)] = l
		}
	}
	var out []vibekill.Language
	seen := map[string]bool{}
	for _, raw := range strings.Split(filter, ",") {
		key := strings.ToLower(strings.TrimSpace(raw))
		if key == "" {
			continue
		}
		l, ok := byName[key]
		if !ok {
			return nil, fmt.Errorf("unknown language %q", strings.TrimSpace(raw))
		}
		if !seen[l.Name()] {
			seen[l.Name()] = true
			out = append(out, l)
		}
	}
	return out, nil
}

func roots(args []string) []string {
	if len(args) == 0 {
		return []string{"."}
	}
	dirs := make([]string, len(args))
	for i, a := range args {
		dirs[i] = cmp.Or(strings.TrimSuffix(strings.TrimSuffix(a, "..."), "/"), ".")
	}
	return dirs
}

func inRun(dirs []string, langs []vibekill.Language, checks []vibekill.Check) func(check, file string) bool {
	return func(check, file string) bool {
		if !slices.ContainsFunc(checks, func(c vibekill.Check) bool { return c.Name == check }) {
			return false
		}
		if !slices.ContainsFunc(langs, func(l vibekill.Language) bool { return l.MatchFile(file) }) {
			return false
		}
		return slices.ContainsFunc(dirs, func(dir string) bool {
			abs, err := filepath.Abs(dir)
			if real, err := filepath.EvalSymlinks(abs); err == nil {
				abs = real
			}
			rel, err2 := filepath.Rel(abs, file)
			return err == nil && err2 == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
		})
	}
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, err)
	os.Exit(2)
}
