// Vibekill checks Go, TypeScript and Java code for comments that are missing,
// too long or only repeat the code, and for code patterns that agents overuse.
//
// Usage:
//
//	vibekill <command> [flags] [arguments]
//
// Without a command, it lists the commands. The exit code is 1 if a check set
// to error finds something or explain finds that an import is not allowed, and
// 2 on errors.
package main

import (
	"cmp"
	"errors"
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

func main() {
	args := os.Args[1:]
	if len(args) == 0 {
		usage(os.Stderr)
		os.Exit(2)
	}
	if slices.Contains([]string{"help", "-h", "-help", "--help"}, args[0]) {
		usage(os.Stdout)
		return
	}
	i := slices.IndexFunc(commands, func(c command) bool { return c.name == args[0] })
	if i < 0 {
		fmt.Fprintf(os.Stderr, "unknown command %q\n\n", args[0])
		usage(os.Stderr)
		os.Exit(2)
	}
	ok, err := commands[i].run(commands[i].flags(), args[1:])
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	if !ok {
		os.Exit(1)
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
	warnSkipped(r)
	return r, nil
}

// warnSkipped prints the files that the run could not check.
func warnSkipped(r *vibekill.Result) {
	for _, err := range r.Skipped {
		fmt.Fprintf(os.Stderr, "warning: skipped %v\n", err)
	}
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

// dismissHint records the hint at where as a false positive.
func (s scope) dismissHint(where, reason string) error {
	r, err := s.run(nil)
	if err != nil {
		return err
	}
	d, err := loadDismissals(s.root)
	if err != nil {
		return err
	}
	if err := dismiss(r, s.level, where, reason, s.root, d); err != nil {
		return err
	}
	fmt.Printf("Recorded in %s.\n", dismissedFile)
	return nil
}

// listDismissed prints the dismissed hints at their positions, with the reasons,
// and how many dismissals match no hint.
func (s scope) listDismissed() error {
	r, err := s.run(nil)
	if err != nil {
		return err
	}
	d, err := loadDismissals(s.root)
	if err != nil {
		return err
	}
	live := map[string]bool{}
	for _, f := range r.Findings {
		k := key(f, s.root)
		live[k] = true
		if reason, ok := d.keys[k]; ok && s.level(f.Check, f.Pos.File) != "error" {
			fmt.Printf("%s: %s (%s)\n", f.Pos, f.Msg, f.Check)
			printDetail(os.Stdout, f)
			fmt.Printf("\tdismissed: %s\n", reason)
		}
	}
	if n := len(s.stale(d, live)); n > 0 {
		fmt.Println(staleNote(n))
	}
	return nil
}

// prune removes the dismissals that match no finding of the run.
func (s scope) prune() error {
	r, err := s.run(nil)
	if err != nil {
		return err
	}
	d, err := loadDismissals(s.root)
	if err != nil {
		return err
	}
	live := map[string]bool{}
	for _, f := range r.Findings {
		live[key(f, s.root)] = true
	}
	stale := s.stale(d, live)
	if len(stale) > 0 {
		if err := d.remove(stale); err != nil {
			return err
		}
	}
	fmt.Printf("Removed %d stale %s from %s.\n", len(stale), plural(len(stale), "dismissal"), dismissedFile)
	return nil
}

// check reports the findings, and whether none is an error.
func (s scope) check(diff diffFlag, verbose bool) (bool, error) {
	changed, before, since, err := resolveDiff(diff)
	if err != nil {
		return false, err
	}
	r, err := s.run(changed)
	if err != nil {
		return false, err
	}
	d, err := loadDismissals(s.root)
	if err != nil {
		return false, err
	}
	live, notes := sift(r, s.checks, s.level, d, before, changed != nil, s.root)
	if changed == nil {
		if n := len(s.stale(d, live)); n > 0 {
			notes = append(notes, staleNote(n))
		}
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

// stale returns the dismissal lines of the files and checks of the run that match
// no finding in live.
func (s scope) stale(d *dismissals, live map[string]bool) []string {
	return d.stale(live, inRun(s.dirs, s.langs, s.checks), s.root)
}

func staleNote(n int) string {
	return fmt.Sprintf("Stale dismissals in %s: %d; vibekill dismiss -prune removes them.", dismissedFile, n)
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

// sift drops dismissed hints and, with a mark, the findings the mark had, and
// says how many it dropped. It returns the keys of all findings of the run.
// With -diff, ratchet findings report growth, so neither drops them.
func sift(r *vibekill.Result, checks []vibekill.Check, level levels, d *dismissals, before map[string]bool, diff bool, root string) (map[string]bool, []string) {
	ratchet := map[string]bool{}
	for _, c := range checks {
		ratchet[c.Name] = c.Ratchet && diff
	}
	live := map[string]bool{}
	dismissed, old := 0, 0
	r.Findings = slices.DeleteFunc(r.Findings, func(f vibekill.Finding) bool {
		k := key(f, root)
		live[k] = true
		switch {
		case ratchet[f.Check]:
			return false
		case level(f.Check, f.Pos.File) != "error" && d.has(k):
			dismissed++
			return true
		case before[k]:
			old++
			return true
		}
		return false
	})
	var notes []string
	if dismissed > 0 {
		notes = append(notes, fmt.Sprintf("%d dismissed %s not shown (%s).", dismissed, plural(dismissed, "hint"), dismissedFile))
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
