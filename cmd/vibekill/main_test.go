package main

import (
	"flag"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tsaarni/vibekill"
)

func TestLoadDefaultConfig(t *testing.T) {
	cfg, err := load(nil, ".")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := enabled(allChecks(cfg), cfg.Checks); err != nil {
		t.Fatalf("default.yaml does not match registered checks: %v", err)
	}
}

// TestInRun checks that only the files of the run count, so that a run of a
// part of the project keeps the dismissals of the rest.
func TestInRun(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ts, err := selectLangs(allLangs(), "ts")
	if err != nil {
		t.Fatal(err)
	}
	in := inRun([]string{filepath.Join(dir, "web")}, ts, []vibekill.Check{{Name: "comment/missing"}})
	for file, want := range map[string]bool{"web/ui/a.ts": true, "web/a.go": false, "website/a.ts": false} {
		if got := in("comment/missing", filepath.Join(dir, file)); got != want {
			t.Errorf("%s in the run = %v, want %v", file, got, want)
		}
	}
	if in("comment/repeats-code", filepath.Join(dir, "web/a.ts")) {
		t.Error("a check that is not in the run counts")
	}
}

func TestSelectLangsAliases(t *testing.T) {
	for in, want := range map[string]string{
		"go":         "go",
		"golang":     "go",
		"ts":         "typescript",
		"tsx":        "typescript",
		"TypeScript": "typescript",
		"java":       "java",
		"Java":       "java",
	} {
		got, err := selectLangs(allLangs(), in)
		if err != nil {
			t.Fatalf("selectLangs(%q): %v", in, err)
		}
		if len(got) != 1 || got[0].Name() != want {
			t.Errorf("selectLangs(%q) = %v, want [%s]", in, got, want)
		}
	}
	if _, err := selectLangs(allLangs(), "rust"); err == nil {
		t.Fatal("expected error for unknown language")
	}
}

func TestSelf(t *testing.T) {
	cfg, err := load(nil, ".")
	if err != nil {
		t.Fatal(err)
	}
	langs, err := selectLangs(allLangs(), "go")
	if err != nil {
		t.Fatal(err)
	}
	var errChecks []vibekill.Check
	for _, c := range allChecks(cfg) {
		if cfg.Checks[c.Name] == "error" {
			errChecks = append(errChecks, c)
		}
	}
	r, err := vibekill.Run([]string{"../.."}, langs, errChecks, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Findings) > 0 {
		var lines []string
		for _, f := range r.Findings {
			lines = append(lines, f.String())
		}
		t.Errorf("vibekill fails its own error checks:\n%s", strings.Join(lines, "\n"))
	}
}

func TestDiffFlag(t *testing.T) {
	for args, want := range map[string]diffFlag{
		"":           {},
		"-diff":      {set: true},
		"-diff=main": {set: true, rev: "main"},
		"-diff=true": {set: true},
	} {
		var d diffFlag
		fs := flag.NewFlagSet("", flag.ContinueOnError)
		fs.Var(&d, "diff", "")
		if err := fs.Parse(strings.Fields(args)); err != nil {
			t.Fatal(err)
		}
		if d != want {
			t.Errorf("%q: got %+v, want %+v", args, d, want)
		}
	}
}
