// Vibekill checks Go and TypeScript code for comments that are missing, too
// long or only repeat the code, and for code patterns that agents overuse.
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
	"bytes"
	"cmp"
	_ "embed"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/tsaarni/vibekill"
)

//go:embed default.yaml
var defaultConfig []byte

type settingsConfig struct {
	Doc struct {
		Complexity    int `yaml:"complexity"`
		Lines         int `yaml:"lines"`
		ExportedLines int `yaml:"exported-lines"`
	} `yaml:"doc"`
	Length struct {
		Doc        int `yaml:"doc"`
		ComplexDoc int `yaml:"complex-doc"`
		PackageDoc int `yaml:"package-doc"`
		Body       int `yaml:"body"`
	} `yaml:"comment-length"`
	Density struct {
		Func         float64 `yaml:"func"`
		File         float64 `yaml:"file"`
		FreeLines    int     `yaml:"free-lines"`
		FileMinLines int     `yaml:"file-min-lines"`
	} `yaml:"comment-density"`
}

type config struct {
	Checks   map[string]string `yaml:"checks"`
	Settings settingsConfig    `yaml:"settings"`
}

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
	if !report(r, checks, cfg.Checks, *verbose || *diff != "", seen, inRun(dirs, checks), *all) {
		os.Exit(1)
	}
}

func allChecks(cfg *config) []vibekill.Check {
	return nil
}

func allLangs() []vibekill.Language {
	return nil
}

func selectLangs(available []vibekill.Language, filter string) ([]vibekill.Language, error) {
	if strings.TrimSpace(filter) == "" {
		return available, nil
	}
	byName := map[string]vibekill.Language{}
	for _, l := range available {
		byName[l.Name()] = l
	}
	var out []vibekill.Language
	seen := map[string]bool{}
	for _, raw := range strings.Split(filter, ",") {
		name := normalizeLangName(raw)
		if name == "" {
			continue
		}
		l, ok := byName[name]
		if !ok {
			return nil, fmt.Errorf("unknown language %q", strings.TrimSpace(raw))
		}
		if !seen[name] {
			seen[name] = true
			out = append(out, l)
		}
	}
	return out, nil
}

func normalizeLangName(s string) string {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "ts", "tsx", "typescript":
		return "typescript"
	case "go", "golang":
		return "go"
	default:
		return strings.ToLower(strings.TrimSpace(s))
	}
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

func fail(err error) {
	fmt.Fprintln(os.Stderr, err)
	os.Exit(2)
}

func load(path string) (*config, error) {
	cfg := &config{}
	if err := yaml.Unmarshal(defaultConfig, cfg); err != nil {
		return nil, err
	}
	name := path
	if name == "" {
		name = ".vibekill.yaml"
	}
	data, err := os.ReadFile(name)
	if path == "" && errors.Is(err, fs.ErrNotExist) {
		return cfg, nil
	}
	if err != nil {
		return nil, err
	}
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(cfg); err != nil && !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	return cfg, nil
}

func enabled(checks []vibekill.Check, limits map[string]string) ([]vibekill.Check, error) {
	known := map[string]bool{}
	var out []vibekill.Check
	for _, c := range checks {
		known[c.Name] = true
		if limits[c.Name] != "off" {
			out = append(out, c)
		}
	}
	for name, limit := range limits {
		if !known[name] {
			return nil, fmt.Errorf("unknown check %q", name)
		}
		if limit != "error" && limit != "hint" && limit != "off" {
			return nil, fmt.Errorf("check %s: %q is not error, hint or off", name, limit)
		}
	}
	return out, nil
}

func inRun(dirs []string, checks []vibekill.Check) func(check, file string) bool {
	return func(check, file string) bool {
		if !slices.ContainsFunc(checks, func(c vibekill.Check) bool { return c.Name == check }) {
			return false
		}
		return slices.ContainsFunc(dirs, func(dir string) bool {
			abs, err := filepath.Abs(dir)
			rel, err2 := filepath.Rel(abs, file)
			return err == nil && err2 == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
		})
	}
}

func report(r *vibekill.Result, checks []vibekill.Check, limits map[string]string, hints bool, seen *seenHints, inRun func(check, file string) bool, all bool) bool {
	counts := map[string]int{}
	var errs, hinted []vibekill.Finding
	for _, f := range r.Findings {
		counts[f.Check]++
		switch {
		case limits[f.Check] == "error":
			errs = append(errs, f)
		case hints:
			hinted = append(hinted, f)
		}
	}
	repeated := 0
	if seen != nil {
		fresh, err := seen.update(hinted, inRun)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
		}
		if !all {
			repeated = len(hinted) - len(fresh)
			hinted = fresh
		}
	}

	for _, f := range errs {
		fmt.Printf("%s: error: %s (%s)\n", f.Pos, f.Msg, f.Check)
	}
	if len(hinted) > 0 {
		if len(errs) > 0 {
			fmt.Println()
		}
		fmt.Println("Hints may be false positives. Judge each one and change the code only where it makes the code better.")
		for _, f := range hinted {
			fmt.Printf("%s: hint: %s (%s)\n", f.Pos, f.Msg, f.Check)
		}
	}
	if repeated > 0 {
		fmt.Printf("%d %s shown by earlier runs not repeated; -all shows them.\n", repeated, plural(repeated, "hint"))
	}

	checked := fmt.Sprintf("Checked %d %s, not counting tests", r.Funcs, plural(r.Funcs, "function"))
	if seen != nil {
		checked = fmt.Sprintf("Checked %d changed %s, not counting tests", r.Funcs, plural(r.Funcs, "function"))
	}
	if len(counts) == 0 {
		fmt.Println(checked + ": no findings.")
		return true
	}
	fmt.Printf("\n%s.\n", checked)
	fmt.Printf("  %-22s %8s  %s\n", "check", "findings", "setting")
	for _, c := range checks {
		if counts[c.Name] == 0 {
			continue
		}
		result := ""
		if limits[c.Name] == "error" {
			result = "  FAILED"
		}
		line := fmt.Sprintf("  %-22s %8d  %-7s%s", c.Name, counts[c.Name], limits[c.Name], result)
		fmt.Println(strings.TrimRight(line, " "))
	}
	return len(errs) == 0
}

func plural(n int, word string) string {
	if n == 1 {
		return word
	}
	return word + "s"
}
