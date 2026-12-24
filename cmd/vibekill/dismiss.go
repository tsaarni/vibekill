// This file defines the dismiss command. The .vibekill-dismissed file records
// hints as false positives, keyed so that they survive line moves and changes
// to the message.

package main

import (
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/tsaarni/vibekill"
)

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

// dismiss records the hints of a check at the line where, given as
// file:line:check, as false positives.
func dismiss(r *vibekill.Result, level levels, where, reason, root string, d *dismissals) error {
	if strings.TrimSpace(reason) == "" {
		return errors.New("dismiss needs -reason: say why the hint is wrong here")
	}
	rest, check, _ := cutLast(where, ":")
	file, line, ok := cutLast(rest, ":")
	if !ok || check == "" {
		return fmt.Errorf("dismiss %s: want file:line:check", where)
	}
	if level(check, file) == "error" {
		return fmt.Errorf("%s is an error here: fix it, or change the check's setting in the config", check)
	}
	want, _ := filepath.Abs(file)
	var keys []string
	for _, f := range r.Findings {
		abs, _ := filepath.Abs(f.Pos.File)
		if abs == want && fmt.Sprint(f.Pos.Line) == line && f.Check == check {
			keys = append(keys, key(f, root))
		}
	}
	if len(keys) == 0 {
		return fmt.Errorf("no %s finding at %s:%s", check, file, line)
	}
	return d.add(keys, reason)
}

// cutLast is strings.Cut at the last sep, so that file names may hold one.
func cutLast(s, sep string) (before, after string, found bool) {
	i := strings.LastIndex(s, sep)
	if i < 0 {
		return s, "", false
	}
	return s[:i], s[i+len(sep):], true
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

// stale returns the dismissal lines of the files and checks of the run that match
// no finding in live.
func (s scope) stale(d *dismissals, live map[string]bool) []string {
	return d.stale(live, inRun(s.dirs, s.langs, s.checks), s.root)
}

func staleNote(n int) string {
	return fmt.Sprintf("Stale dismissals in %s: %d; vibekill dismiss -prune removes them.", dismissedFile, n)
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

// dismissedFile holds the hints dismissed as false positives, one per line: the
// finding key and the reason, separated by tabs. It is committed, so that reviewers see each one.
const dismissedFile = ".vibekill-dismissed"

// key identifies a finding across line moves and message changes: its check,
// file relative to the repository root, declaration, and what it is about.
func key(f vibekill.Finding, root string) string {
	about := f.About.Name
	if f.About.File != "" {
		about = relPath(f.About.File, root) + ":" + about
	}
	return strings.Join([]string{f.Check, relPath(f.Pos.File, root), f.Decl, about}, "\t")
}

// keyFields is the number of tab-separated fields in a key.
const keyFields = 4

type dismissals struct {
	path string
	// lines holds the lines as in the file, so that rewriting it keeps
	// comments and order.
	lines []string
	// keys maps a finding key to its reason.
	keys map[string]string
}

func loadDismissals(root string) (*dismissals, error) {
	d := &dismissals{path: filepath.Join(root, dismissedFile), keys: map[string]string{}}
	data, err := os.ReadFile(d.path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	for _, line := range strings.Split(strings.TrimRight(string(data), "\n"), "\n") {
		if line == "" {
			continue
		}
		d.lines = append(d.lines, line)
		if k, ok := lineKey(line); ok {
			reason := ""
			if fields := strings.SplitN(line, "\t", keyFields+1); len(fields) > keyFields {
				reason = fields[keyFields]
			}
			d.keys[k] = reason
		}
	}
	return d, nil
}

// lineKey returns the key of a dismissal line, or false for a comment.
func lineKey(line string) (string, bool) {
	if strings.HasPrefix(line, "#") {
		return "", false
	}
	fields := strings.SplitN(line, "\t", keyFields+1)
	if len(fields) < keyFields {
		return "", false
	}
	return strings.Join(fields[:keyFields], "\t"), true
}

func (d *dismissals) add(keys []string, reason string) error {
	reason = strings.ReplaceAll(strings.TrimSpace(reason), "\n", " ")
	for _, k := range keys {
		if !d.has(k) {
			d.lines = append(d.lines, k+"\t"+reason)
			d.keys[k] = reason
		}
	}
	return d.write()
}

func (d *dismissals) has(k string) bool {
	_, ok := d.keys[k]
	return ok
}

// stale returns the dismissal lines whose finding no longer occurs. Lines of
// checks or files outside the run are left alone.
func (d *dismissals) stale(live map[string]bool, inRun func(check, file string) bool, root string) []string {
	var out []string
	for _, line := range d.lines {
		k, ok := lineKey(line)
		if !ok || live[k] {
			continue
		}
		fields := strings.Split(k, "\t")
		if inRun(fields[0], filepath.Join(root, filepath.FromSlash(fields[1]))) {
			out = append(out, line)
		}
	}
	return out
}

func (d *dismissals) remove(lines []string) error {
	drop := map[string]bool{}
	for _, l := range lines {
		drop[l] = true
	}
	var kept []string
	for _, l := range d.lines {
		if !drop[l] {
			kept = append(kept, l)
		}
	}
	d.lines = kept
	return d.write()
}

func (d *dismissals) write() error {
	if len(d.lines) == 0 {
		err := os.Remove(d.path)
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		return err
	}
	return os.WriteFile(d.path, []byte(strings.Join(d.lines, "\n")+"\n"), 0o644)
}
