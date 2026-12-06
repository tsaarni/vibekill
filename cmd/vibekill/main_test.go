package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tsaarni/vibekill"
)

func TestLoadDefaultConfig(t *testing.T) {
	cfg, err := load("")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Checks["empty-type-methods"] != "hint" {
		t.Errorf("empty-type-methods = %q, want hint", cfg.Checks["empty-type-methods"])
	}
	if cfg.Checks["empty-catch"] != "hint" {
		t.Errorf("empty-catch = %q, want hint", cfg.Checks["empty-catch"])
	}
	if cfg.Settings.Doc.Complexity != 20 {
		t.Errorf("doc.complexity = %d, want 20", cfg.Settings.Doc.Complexity)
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

	cfg, err := load("")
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
	for _, want := range []string{"package-doc:srv.go", "separator:srv.go", "blank-err:srv.go", "separator:app.ts", "empty-catch:app.ts"} {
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
		if strings.HasSuffix(f.Pos.File, ".go") {
			t.Errorf("unexpected Go finding with -lang ts: %v", f)
		}
	}

	// inRun must respect selected languages so -lang ts preserves seen Go hints.
	match := inRun([]string{dir}, tsOnly, checks)
	if match("separator", filepath.Join(dir, "srv", "srv.go")) {
		t.Error("inRun matched .go file when only ts was selected")
	}
	if !match("separator", filepath.Join(dir, "web", "app.ts")) {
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

func TestNormalizeLangName(t *testing.T) {
	for in, want := range map[string]string{
		"go":         "go",
		"golang":     "go",
		"ts":         "typescript",
		"tsx":        "typescript",
		"TypeScript": "typescript",
	} {
		if got := normalizeLangName(in); got != want {
			t.Errorf("normalizeLangName(%q) = %q, want %q", in, got, want)
		}
	}
}
