// This file defines the deps and explain commands.

package main

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/tsaarni/vibekill"
	"github.com/tsaarni/vibekill/check/deps"
)

func runDeps(fs *flag.FlagSet, args []string) (bool, error) {
	langs := langFlag(fs)
	dirs, err := parse(fs, args)
	if err != nil {
		return false, err
	}
	if len(dirs) > 1 {
		return false, errors.New("deps takes one directory")
	}
	selected, err := selectLangs(allLangs(), *langs)
	if err != nil {
		return false, err
	}
	root, dir := repoRoot("."), "."
	if len(dirs) == 1 {
		arg := roots(dirs)[0]
		if _, err := os.Stat(arg); err != nil {
			return false, err
		}
		root = repoRoot(arg)
		if dir, err = repoDir(arg, root); err != nil {
			return false, err
		}
	}
	var out bytes.Buffer
	r, err := vibekill.Run([]string{root}, selected, []vibekill.Check{deps.Print(&out, root, dir)}, nil)
	if err != nil {
		return false, err
	}
	warnSkipped(r.Skipped)
	if out.Len() == 0 {
		return false, fmt.Errorf("no supported source files in %s", dir)
	}
	if dir == "." {
		fmt.Print(deps.Intro)
	}
	_, err = out.WriteTo(os.Stdout)
	return true, err
}

func runExplain(fs *flag.FlagSet, args []string) (bool, error) {
	configs := configFlag(fs)
	args, err := parse(fs, args)
	if err != nil {
		return false, err
	}
	if len(args) != 1 && len(args) != 2 {
		return false, errors.New("explain takes one or two directories")
	}
	root := repoRoot(".")
	cfg, err := load(*configs, root)
	if err != nil {
		return false, err
	}
	rules := deps.Rules(cfg.Settings.Deps.Imports)
	if len(rules) == 0 {
		return false, errors.New("the configuration has no import rules, so any directory may import any other")
	}
	var dirs []string
	for _, dir := range roots(args) {
		rel, err := repoDir(dir, root)
		if err != nil {
			return false, err
		}
		if info, err := os.Stat(dir); err != nil || !info.IsDir() {
			fmt.Fprintf(os.Stderr, "note: %s is not a directory now\n", dir)
		}
		dirs = append(dirs, rel)
	}
	if len(dirs) == 2 {
		return rules.ExplainImport(os.Stdout, dirs[0], dirs[1])
	}
	seen := map[string]bool{}
	r, err := vibekill.Run([]string{root}, allLangs(), []vibekill.Check{deps.Dirs(seen, root)}, nil)
	if err != nil {
		return false, err
	}
	warnSkipped(r.Skipped)
	return true, rules.Explain(os.Stdout, seen, dirs[0])
}

// repoDir returns dir relative to the repository at root, or an error if it
// is outside.
func repoDir(dir, root string) (string, error) {
	rel := relPath(dir, root)
	if rel == ".." || strings.HasPrefix(rel, "../") {
		return "", fmt.Errorf("%s is not in the repository %s", dir, root)
	}
	return rel, nil
}
