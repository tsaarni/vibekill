// The .vibekill-judged file: hints recorded as false positives, keyed so that
// they survive line moves.

package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/tsaarni/vibekill"
)

// judgedFile holds the hints judged to be false positives, one per line: the
// finding key and the reason. It is committed, so that reviewers see each one.
const judgedFile = ".vibekill-judged"

var numbers = regexp.MustCompile(`[0-9]+`)

// key identifies a finding across line moves: its check, file relative to the
// repository root, declaration, and message with numbers replaced by #.
func key(f vibekill.Finding, root string) string {
	file, _ := filepath.Abs(f.Pos.File)
	if real, err := filepath.EvalSymlinks(file); err == nil {
		file = real
	}
	if rel, err := filepath.Rel(root, file); err == nil {
		file = filepath.ToSlash(rel)
	}
	return strings.Join([]string{f.Check, file, f.Decl, numbers.ReplaceAllString(f.Msg, "#")}, "\t")
}

// keyFields is the number of tab-separated fields in a key.
const keyFields = 4

type judgments struct {
	path  string
	lines []string // as in the file, so that rewriting it keeps comments and order
	keys  map[string]bool
}

func loadJudgments(root string) (*judgments, error) {
	j := &judgments{path: filepath.Join(root, judgedFile), keys: map[string]bool{}}
	data, err := os.ReadFile(j.path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	for _, line := range strings.Split(strings.TrimRight(string(data), "\n"), "\n") {
		if line == "" {
			continue
		}
		j.lines = append(j.lines, line)
		if k, ok := lineKey(line); ok {
			j.keys[k] = true
		}
	}
	return j, nil
}

// lineKey returns the key of a judgment line, or false for a comment.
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

func (j *judgments) add(k, reason string) error {
	if j.keys[k] {
		return nil
	}
	j.lines = append(j.lines, k+"\t"+strings.ReplaceAll(strings.TrimSpace(reason), "\n", " "))
	j.keys[k] = true
	return j.write()
}

// stale returns the judgment lines whose finding no longer occurs. Lines of
// checks or files outside the run are left alone.
func (j *judgments) stale(live map[string]bool, inRun func(check, file string) bool, root string) []string {
	var out []string
	for _, line := range j.lines {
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

func (j *judgments) remove(lines []string) error {
	drop := map[string]bool{}
	for _, l := range lines {
		drop[l] = true
	}
	var kept []string
	for _, l := range j.lines {
		if !drop[l] {
			kept = append(kept, l)
		}
	}
	j.lines = kept
	return j.write()
}

func (j *judgments) write() error {
	if len(j.lines) == 0 {
		err := os.Remove(j.path)
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		return err
	}
	return os.WriteFile(j.path, []byte(strings.Join(j.lines, "\n")+"\n"), 0o644)
}

// judge records the hint at the position where, given as file:line or
// file:line:check, as a false positive.
func judge(r *vibekill.Result, limits map[string]string, where, reason, root string, j *judgments) error {
	if strings.TrimSpace(reason) == "" {
		return errors.New("-judge needs -reason: say why the hint is wrong here")
	}
	file, rest, _ := strings.Cut(where, ":")
	line, check, _ := strings.Cut(rest, ":")
	want, _ := filepath.Abs(file)
	var found []vibekill.Finding
	for _, f := range r.Findings {
		abs, _ := filepath.Abs(f.Pos.File)
		if abs == want && fmt.Sprint(f.Pos.Line) == line && (check == "" || f.Check == check) {
			found = append(found, f)
		}
	}
	switch {
	case len(found) == 0:
		return fmt.Errorf("no finding at %s", where)
	case len(found) > 1:
		var names []string
		for _, f := range found {
			names = append(names, f.Check)
		}
		return fmt.Errorf("%d findings at %s (%s): add :check to pick one", len(found), where, strings.Join(names, ", "))
	case limits[found[0].Check] == "error":
		return fmt.Errorf("%s is an error: fix it, or change the check's setting in the config", found[0].Check)
	}
	return j.add(key(found[0], root), reason)
}
