// This file defines what a run covers: directories, languages, checks and the
// repository.

package main

import (
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/tsaarni/vibekill"
	"github.com/tsaarni/vibekill/internal/git"
	"github.com/tsaarni/vibekill/lang/golang"
	"github.com/tsaarni/vibekill/lang/java"
	"github.com/tsaarni/vibekill/lang/markdown"
	"github.com/tsaarni/vibekill/lang/python"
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

func newScope(configs files, langs string, sel selection, dirs []string) (scope, error) {
	s := scope{root: repoRoot(".")}
	var err error
	if s.dirs, err = existing(dirs); err != nil {
		return s, err
	}
	if s.cfg, err = load(configs, s.root); err != nil {
		return s, err
	}
	s.checks = s.cfg.checks()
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

func (s scope) level(check, file string) string {
	for _, l := range s.langs {
		if l.MatchFile(file) {
			return s.cfg.at(l, inRepo(file, s.root)).Checks.levels[check]
		}
	}
	return s.cfg.Checks.levels[check]
}

func (s scope) run(changed *vibekill.Changed) (*vibekill.Result, error) {
	dirChecks := func(l vibekill.Language, files []*vibekill.File) ([]vibekill.Check, error) {
		names := make([]string, len(files))
		for i, f := range files {
			names[i] = inRepo(f.Path, s.root)
		}
		return s.cfg.dirChecks(l, names)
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
	return []vibekill.Language{golang.New(), typescript.New(), java.New(), python.New(), markdown.New()}
}

func reads(c vibekill.Check) string {
	var names []string
	all := true
	for _, l := range allLangs() {
		if vibekill.Provides(l, c.Needs) {
			names = append(names, l.Name())
		} else if vibekill.Provides(l, vibekill.Code) {
			all = false
		}
	}
	if all {
		return "all code"
	}
	return list(names, "and")
}

func list(words []string, conjunction string) string {
	last := len(words) - 1
	if last < 1 {
		return strings.Join(words, "")
	}
	return strings.Join(words[:last], ", ") + " " + conjunction + " " + words[last]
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
		dirs[i] = onDisk(cmp.Or(strings.TrimSuffix(strings.TrimSuffix(a, "..."), "/"), "."))
	}
	return dirs
}

func onDisk(name string) string {
	// macOS and Windows also find a file if its name is typed in other letter case.
	// Git and the paths in the config need the name as it is on disk.
	dir, base := filepath.Dir(name), filepath.Base(name)
	if dir == name || base == "." || base == ".." {
		return name
	}
	entries, _ := os.ReadDir(dir)
	exact := func(e os.DirEntry) bool { return e.Name() == base }
	if !slices.ContainsFunc(entries, exact) {
		if i := slices.IndexFunc(entries, func(e os.DirEntry) bool { return strings.EqualFold(e.Name(), base) }); i >= 0 {
			// On Linux, the other name is another file, and the typed one is missing.
			if _, err := os.Lstat(name); err == nil {
				base = entries[i].Name()
			}
		}
	}
	if real := filepath.Join(onDisk(dir), base); real != filepath.Clean(name) {
		return real
	}
	return name
}

func useWorkDirOnDisk() {
	typed, err := os.Getwd()
	if err != nil {
		return
	}
	if dir := onDisk(typed); dir != typed && os.Chdir(dir) == nil {
		// Getwd and git take the name of the directory from here.
		_ = os.Setenv("PWD", dir)
	}
}

func existing(args []string) ([]string, error) {
	names := roots(args)
	for _, name := range names {
		if _, err := os.Stat(name); errors.Is(err, fs.ErrNotExist) {
			return nil, fmt.Errorf("path %q matches no file or directory", name)
		} else if err != nil {
			return nil, err
		}
	}
	return names, nil
}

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

func inRepo(file, root string) string {
	// A symbolic link is a file where it is, not where it points to.
	return path.Join(relPath(filepath.Dir(file), root), filepath.Base(file))
}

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
