// The .vibekill-dismissed file records hints as false positives, keyed so that
// they survive line moves and changes to the message.

package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/tsaarni/vibekill"
)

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

// relPath returns file relative to root, with symlinks resolved and slashes.
func relPath(file, root string) string {
	file, _ = filepath.Abs(file)
	if real, err := filepath.EvalSymlinks(file); err == nil {
		file = real
	}
	if rel, err := filepath.Rel(root, file); err == nil {
		return filepath.ToSlash(rel)
	}
	return file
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
