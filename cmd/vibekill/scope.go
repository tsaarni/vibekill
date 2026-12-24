// This file defines what a run covers: directories, languages, checks and the
// repository.

package main

import (
	"cmp"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/tsaarni/vibekill"
	"github.com/tsaarni/vibekill/internal/git"
	"github.com/tsaarni/vibekill/lang/golang"
	"github.com/tsaarni/vibekill/lang/java"
	"github.com/tsaarni/vibekill/lang/typescript"
)

// scope is what a run checks: the files of dirs in langs, with the checks
// that are on anywhere in cfg, in the repository at root.
type scope struct {
	dirs   []string
	langs  []vibekill.Language
	checks []vibekill.Check
	cfg    *config
	root   string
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
	warnSkipped(r.Skipped)
	return r, nil
}

func warnSkipped(skipped []error) {
	for _, err := range skipped {
		fmt.Fprintf(os.Stderr, "warning: skipped %v\n", err)
	}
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

// repoRoot returns the top of the git repository that dir is in, or the
// current directory if dir is not in one.
func repoRoot(dir string) string {
	root, err := git.Line("-C", dir, "rev-parse", "--show-toplevel")
	if err != nil {
		root, _ = os.Getwd()
	}
	if real, err := filepath.EvalSymlinks(root); err == nil {
		root = real
	}
	return root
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
