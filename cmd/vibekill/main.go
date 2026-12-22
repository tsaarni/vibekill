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
	"github.com/tsaarni/vibekill/check/deps"
	"github.com/tsaarni/vibekill/check/patterns"
	"github.com/tsaarni/vibekill/check/reuse"
	"github.com/tsaarni/vibekill/check/size"
	"github.com/tsaarni/vibekill/lang/golang"
	"github.com/tsaarni/vibekill/lang/java"
	"github.com/tsaarni/vibekill/lang/typescript"
)

// main reads the flags and configuration, then marks the session start,
// judges a hint, or checks the code.
func main() {
	configPath := flag.String("config", "", "YAML file with checks and settings (default .vibekill.yaml at the repository root, if it exists)")
	defaults := flag.Bool("defaults", false, "print the default configuration and exit")
	list := flag.Bool("checks", false, "list the checks with their settings and descriptions, and exit")
	disable := flag.String("disable", "", "comma-separated checks to skip")
	langFlag := flag.String("lang", "", "comma-separated languages to check (default all registered)")
	verbose := flag.Bool("v", false, "also list hints without -diff")
	var diff diffFlag
	flag.Var(&diff, "diff", "check only lines changed since the mark (see -mark), or since HEAD without one; -diff=REV checks the changes since the merge base of REV and HEAD, such as -diff=main for the branch")
	mark := flag.Bool("mark", false, "record the working tree and its findings as the session start for -diff, and exit")
	judgeAt := flag.String("judge", "", "record the hint at file:line:check as a false positive with -reason in .vibekill-judged at the repository root, one entry per hint without line numbers; delete the entry to show the hint again")
	reason := flag.String("reason", "", "with -judge, why the hint is wrong here")
	prune := flag.Bool("prune", false, "remove judgments whose finding no longer occurs")
	listJudged := flag.Bool("list-judged", false, "list the judged hints at their positions in the whole tree, with the reasons, and exit")
	printDeps := flag.Bool("deps", false, "print the dependencies between directories that the dependency checks see, with the names used and the external imports, and exit")
	flag.Parse()
	if *defaults {
		os.Stdout.Write(defaultConfig)
		return
	}

	root := repoRoot()
	cfg, err := load(*configPath, root)
	if err != nil {
		fail(err)
	}
	if *list {
		for _, c := range allChecks(cfg) {
			fmt.Printf("%-22s %-6s %s\n", c.Name, cfg.Checks[c.Name], c.Doc)
		}
		return
	}
	var off []string
	for _, name := range strings.Split(*disable, ",") {
		if name = strings.TrimSpace(name); name != "" {
			off = append(off, name)
		}
	}
	cfg.disable(off)
	checks, err := cfg.checks()
	if err != nil {
		fail(err)
	}
	langs, err := selectLangs(allLangs(), *langFlag)
	if err != nil {
		fail(err)
	}
	s := scope{dirs: roots(flag.Args()), langs: langs, checks: checks, cfg: cfg, root: root}
	for _, dir := range s.dirs {
		if _, err := os.Stat(dir); err != nil && diff.set && diff.rev == "" {
			fail(fmt.Errorf("%w; to compare with a revision, write -diff=%s", err, dir))
		}
	}
	switch {
	case *mark:
		err = s.mark()
	case (*listJudged || *judgeAt != "" || *printDeps) && diff.set:
		err = errors.New("-judge, -list-judged and -deps check the whole tree: leave out -diff")
	case *printDeps:
		fmt.Print(deps.Intro)
		_, err = vibekill.Run(s.dirs, s.langs, []vibekill.Check{deps.Print(os.Stdout, s.root)}, nil)
	case *listJudged:
		err = s.listJudged()
	case *judgeAt != "":
		err = s.judgeHint(*judgeAt, *reason)
	default:
		var ok bool
		if ok, err = s.check(diff, *verbose, *prune); err == nil && !ok {
			os.Exit(1)
		}
	}
	if err != nil {
		fail(err)
	}
}

// scope is what a run checks: the files of dirs in langs, with the checks
// that are on anywhere in cfg, in the repository at root.
type scope struct {
	dirs   []string
	langs  []vibekill.Language
	checks []vibekill.Check
	cfg    *config
	root   string
}

// levels gives the setting of a check for a file: error, hint or off.
type levels func(check, file string) string

// level returns the setting of check for file, with the overrides that match
// the file's language and directory.
func (s scope) level(check, file string) string {
	dir := relPath(filepath.Dir(file), s.root)
	for _, l := range s.langs {
		if l.MatchFile(file) {
			return s.cfg.at(l, dir).Checks[check]
		}
	}
	return s.cfg.Checks[check]
}

func (s scope) run(changed *vibekill.Changed) (*vibekill.Result, error) {
	dirChecks := func(l vibekill.Language, dir string) []vibekill.Check {
		return s.cfg.dirChecks(l, relPath(dir, s.root))
	}
	r, err := vibekill.RunFor(s.dirs, s.langs, s.checks, dirChecks, changed)
	if err != nil {
		return nil, err
	}
	r.Findings = slices.DeleteFunc(r.Findings, func(f vibekill.Finding) bool {
		return s.level(f.Check, f.Pos.File) == "off"
	})
	for _, err := range r.Skipped {
		fmt.Fprintf(os.Stderr, "warning: skipped %v\n", err)
	}
	return r, nil
}

// mark records the working tree and its findings as the session start.
func (s scope) mark() error {
	commit, err := snapshot()
	if err != nil {
		return err
	}
	r, err := s.run(nil)
	if err != nil {
		return err
	}
	var keys []string
	for _, f := range r.Findings {
		keys = append(keys, key(f, s.root))
	}
	if err := writeMark(commit, keys); err != nil {
		return err
	}
	fmt.Printf("Marked the session start: %d %s now will not count as new with -diff.\n", len(keys), plural(len(keys), "finding"))
	return nil
}

// judgeHint records the hint at where as a false positive.
func (s scope) judgeHint(where, reason string) error {
	r, err := s.run(nil)
	if err != nil {
		return err
	}
	j, err := loadJudgments(s.root)
	if err != nil {
		return err
	}
	if err := judge(r, s.level, where, reason, s.root, j); err != nil {
		return err
	}
	fmt.Printf("Recorded in %s.\n", judgedFile)
	return nil
}

// listJudged prints the judged hints at their positions, with the reasons,
// and how many judgments match no hint.
func (s scope) listJudged() error {
	r, err := s.run(nil)
	if err != nil {
		return err
	}
	j, err := loadJudgments(s.root)
	if err != nil {
		return err
	}
	live := map[string]bool{}
	for _, f := range r.Findings {
		k := key(f, s.root)
		live[k] = true
		if reason, ok := j.keys[k]; ok && s.level(f.Check, f.Pos.File) != "error" {
			fmt.Printf("%s: %s (%s)\n", f.Pos, f.Msg, f.Check)
			printDetail(os.Stdout, f)
			fmt.Printf("\tjudged: %s\n", reason)
		}
	}
	notes, err := s.stale(j, live, false)
	for _, n := range notes {
		fmt.Println(n)
	}
	return err
}

// check reports the findings, and whether none is an error.
func (s scope) check(diff diffFlag, verbose, prune bool) (bool, error) {
	changed, before, since, err := resolveDiff(diff)
	if err != nil {
		return false, err
	}
	r, err := s.run(changed)
	if err != nil {
		return false, err
	}
	j, err := loadJudgments(s.root)
	if err != nil {
		return false, err
	}
	live, notes := sift(r, s.checks, s.level, j, before, changed != nil, s.root)
	if changed == nil {
		note, err := s.stale(j, live, prune)
		if err != nil {
			return false, err
		}
		notes = append(notes, note...)
	}
	return report(os.Stdout, r, s.checks, s.level, verbose || diff.set, since, notes, s.cfg.Prompt), nil
}

// resolveDiff returns the lines that -diff checks, nil without it, the keys
// of the findings at the mark if it compares with the mark, and what it
// compares with.
func resolveDiff(diff diffFlag) (changed *vibekill.Changed, before map[string]bool, since string, err error) {
	switch {
	case diff.set && diff.rev != "":
		changed, err = vibekill.ChangedSince(diff.rev)
		return changed, nil, diff.rev, err
	case diff.set:
		commit, before, err := readMark()
		if errors.Is(err, errNoMark) {
			changed, err = vibekill.ChangedSince("HEAD")
			return changed, nil, "HEAD", err
		}
		if err != nil {
			return nil, nil, "", err
		}
		changed, err = vibekill.ChangedFrom(commit)
		return changed, before, "the mark", err
	}
	return nil, nil, "", nil
}

// stale says how many judgments match no finding of the run, and with prune
// removes them.
func (s scope) stale(j *judgments, live map[string]bool, prune bool) ([]string, error) {
	stale := j.stale(live, inRun(s.dirs, s.langs, s.checks), s.root)
	switch {
	case len(stale) == 0:
		return nil, nil
	case prune:
		return []string{fmt.Sprintf("Removed %d stale %s from %s.", len(stale), plural(len(stale), "judgment"), judgedFile)}, j.remove(stale)
	}
	return []string{fmt.Sprintf("Stale judgments in %s: %d; -prune removes them.", judgedFile, len(stale))}, nil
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

// sift drops judged hints and, with a mark, the findings the mark had, and
// says how many it dropped. It returns the keys of all findings of the run.
// With -diff, ratchet findings report growth, so neither drops them.
func sift(r *vibekill.Result, checks []vibekill.Check, level levels, j *judgments, before map[string]bool, diff bool, root string) (map[string]bool, []string) {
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
		case level(f.Check, f.Pos.File) != "error" && j.has(k):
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
	return slices.Concat(comments.Checks(cfg.Settings.Comments), patterns.Checks(cfg.Settings.Patterns), reuse.Checks(cfg.Settings.Reuse), api.Checks(), deps.Checks(deps.Rules(cfg.Settings.Deps.Imports), cfg.root), size.Checks(cfg.Settings.Size))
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
