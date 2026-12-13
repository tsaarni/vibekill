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
	diff := flag.String("diff", "", "check only lines changed since the merge base of this git revision and HEAD: HEAD for the uncommitted change, main for the branch")
	all := flag.Bool("all", false, "with -diff, also repeat the hints that earlier runs showed")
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
	var changed *vibekill.Changed
	var seen *seenHints
	if *diff != "" {
		if changed, err = vibekill.ChangedSince(*diff); err != nil {
			fail(err)
		}
		if seen, err = loadSeen(); err != nil {
			fail(err)
		}
	}
	dirs := roots(flag.Args())
	r, err := vibekill.Run(dirs, langs, checks, changed)
	if err != nil {
		fail(err)
	}
	for _, err := range r.Skipped {
		fmt.Fprintf(os.Stderr, "warning: skipped %v\n", err)
	}
	if !report(r, checks, cfg.Checks, *verbose || *diff != "", seen, inRun(dirs, langs, checks), *all) {
		os.Exit(1)
	}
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
			rel, err2 := filepath.Rel(abs, file)
			return err == nil && err2 == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
		})
	}
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, err)
	os.Exit(2)
}
