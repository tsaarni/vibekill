package main

import (
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tsaarni/vibekill"
)

func TestLoadDefaultConfig(t *testing.T) {
	cfg, err := load("", ".")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Checks["empty-type-methods"] != "hint" {
		t.Errorf("empty-type-methods = %q, want hint", cfg.Checks["empty-type-methods"])
	}
	if cfg.Checks["empty-catch"] != "hint" {
		t.Errorf("empty-catch = %q, want hint", cfg.Checks["empty-catch"])
	}
	if cfg.Settings.Comments.Doc.Complexity != 20 {
		t.Errorf("doc.complexity = %d, want 20", cfg.Settings.Comments.Doc.Complexity)
	}
	if _, err := enabled(allChecks(cfg), cfg.Checks); err != nil {
		t.Fatalf("default.yaml does not match registered checks: %v", err)
	}
}

func TestMixedGoAndTSRun(t *testing.T) {
	dir := t.TempDir()
	files := map[string]string{
		"go.mod": "module example.com/mixed\n",
		"srv/srv.go": `package srv

// === Section ===
func Run() {
	_ = err
}
var err error
`,
		"web/app.ts": `// === Section ===
export function run(): void {
	try {
		work();
	} catch (e) {}
}
function work(): void {}
`,
		"jvm/App.java": `package com.example.jvm;

// === Section ===
public class App {
	public void run() {
		try {
			work();
		} catch (Exception e) {}
	}
	private void work() {}
}
`,
	}
	for name, src := range files {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	cfg, err := load("", ".")
	if err != nil {
		t.Fatal(err)
	}
	checks, err := enabled(allChecks(cfg), cfg.Checks)
	if err != nil {
		t.Fatal(err)
	}
	r, err := vibekill.Run([]string{dir}, allLangs(), checks, nil)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, f := range r.Findings {
		got = append(got, f.Check+":"+filepath.Base(f.Pos.File))
	}
	joined := strings.Join(got, ",")
	for _, want := range []string{
		"package-doc:srv.go", "separator:srv.go", "blank-err:srv.go",
		"separator:app.ts", "empty-catch:app.ts",
		"separator:App.java", "empty-catch:App.java",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("missing %q in findings: %v", want, got)
		}
	}

	// -lang ts should only report TypeScript files.
	tsOnly, err := selectLangs(allLangs(), "ts")
	if err != nil {
		t.Fatal(err)
	}
	rTS, err := vibekill.Run([]string{dir}, tsOnly, checks, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range rTS.Findings {
		if strings.HasSuffix(f.Pos.File, ".go") || strings.HasSuffix(f.Pos.File, ".java") {
			t.Errorf("unexpected non-TS finding with -lang ts: %v", f)
		}
	}

	// -lang java should only report Java files.
	javaOnly, err := selectLangs(allLangs(), "java")
	if err != nil {
		t.Fatal(err)
	}
	rJava, err := vibekill.Run([]string{dir}, javaOnly, checks, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(rJava.Findings) == 0 {
		t.Fatal("expected Java findings with -lang java")
	}
	for _, f := range rJava.Findings {
		if !strings.HasSuffix(f.Pos.File, ".java") {
			t.Errorf("unexpected non-Java finding with -lang java: %v", f)
		}
	}

	// inRun must respect selected languages so -lang ts keeps judgments of Go hints.
	match := inRun([]string{dir}, tsOnly, checks)
	// Judgments hold resolved paths.
	real, _ := filepath.EvalSymlinks(dir)
	if match("separator", filepath.Join(real, "srv", "srv.go")) {
		t.Error("inRun matched .go file when only ts was selected")
	}
	if !match("separator", filepath.Join(real, "web", "app.ts")) {
		t.Error("inRun did not match .ts file when ts was selected")
	}
}

func TestEnabledRejectsUnknown(t *testing.T) {
	checks := []vibekill.Check{{Name: "doc"}}
	if _, err := enabled(checks, map[string]string{"doc": "error", "typo": "hint"}); err == nil {
		t.Fatal("expected error for unknown check")
	}
	if _, err := enabled(checks, map[string]string{"doc": "warn"}); err == nil {
		t.Fatal("expected error for invalid level")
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
	cfg, err := load("", ".")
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
