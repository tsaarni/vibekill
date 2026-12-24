// This file defines the check command.

package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"slices"

	"github.com/tsaarni/vibekill"
)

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
