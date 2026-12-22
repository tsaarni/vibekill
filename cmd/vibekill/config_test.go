package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/tsaarni/vibekill"
	"github.com/tsaarni/vibekill/lang/golang"
)

// loadYAML loads the config in text over the defaults.
func loadYAML(t *testing.T, text string) (*config, error) {
	t.Helper()
	name := filepath.Join(t.TempDir(), "vibekill.yaml")
	if err := os.WriteFile(name, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	return load(name, ".")
}

// TestOverrides checks the findings of testdata/example, with net/flow.go
// holding long comments and web/app.ts an empty catch block.
func TestOverrides(t *testing.T) {
	tests := []struct {
		name string
		yaml string
		// want holds check:setting of each finding.
		want []string
	}{
		{"none", "", []string{"comment-length:error", "empty-catch:hint"}},
		{"off by path", `
overrides:
  - paths: [net]
    checks: {comment-length: off}`, []string{"empty-catch:hint"}},
		{"doublestar", `
overrides:
  - paths: ["**/web"]
    checks: {empty-catch: off}`, []string{"comment-length:error"}},
		{"by lang alias", `
overrides:
  - langs: [ts]
    checks: {empty-catch: error}`, []string{"comment-length:error", "empty-catch:error"}},
		{"lang and path both match", `
overrides:
  - langs: [go]
    paths: [web]
    checks: {empty-catch: off}`, []string{"comment-length:error", "empty-catch:hint"}},
		{"later wins", `
overrides:
  - paths: [net]
    checks: {comment-length: off}
  - langs: [go]
    checks: {comment-length: hint}`, []string{"comment-length:hint", "empty-catch:hint"}},
		{"on only in an override", `
checks: {empty-catch: off}
overrides:
  - paths: [web]
    checks: {empty-catch: error}`, []string{"comment-length:error", "empty-catch:error"}},
		{"settings", `
overrides:
  - paths: [net]
    settings: {comment-length: {words: 40}}`, []string{"empty-catch:hint"}},
	}
	dir, err := filepath.Abs("testdata/example")
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg, err := loadYAML(t, tt.yaml)
			if err != nil {
				t.Fatal(err)
			}
			checks, err := cfg.checks()
			if err != nil {
				t.Fatal(err)
			}
			s := scope{dirs: []string{dir}, langs: allLangs(), checks: checks, cfg: cfg, root: dir}
			r, err := s.run(nil)
			if err != nil {
				t.Fatal(err)
			}
			var got []string
			for _, f := range r.Findings {
				if f.Check == "comment-length" || f.Check == "empty-catch" {
					got = append(got, f.Check+":"+s.level(f.Check, f.Pos.File))
				}
			}
			got = slices.Compact(slices.Sorted(slices.Values(got)))
			if !slices.Equal(got, tt.want) {
				t.Errorf("got %v, want %v", got, tt.want)
			}
		})
	}
}

func TestOverrideErrors(t *testing.T) {
	tests := []struct {
		name, yaml, want string
	}{
		{"no paths or langs", "overrides:\n  - checks: {doc: off}", "line 2: an override needs paths or langs"},
		{"unknown lang", "overrides:\n  - langs: [cobol]", "line 2: unknown language"},
		{"bad pattern", "overrides:\n  - paths: [\"a/[b\"]", "not a slash-separated pattern"},
		{"absolute path", "overrides:\n  - paths: [/src]", "not a slash-separated pattern"},
		{"unknown field", "overrides:\n  - paths: [a]\n    chekcs: {doc: off}", "line 3: field chekcs not found"},
		{"prompt", "overrides:\n  - paths: [a]\n    prompt: hi", "line 3: field prompt not found"},
		{"unknown setting", "overrides:\n  - paths: [a]\n    settings: {big-file: {line: 1}}", "line 3: field line not found"},
		{"unknown check", "overrides:\n  - paths: [a]\n    checks: {dock: off}", `line 3: unknown check "dock"`},
		{"bad level", "overrides:\n  - paths: [a]\n    checks: {doc: warn}", "line 3: check doc: \"warn\" is not error, hint or off"},
		{"repo setting", "overrides:\n  - paths: [a]\n    settings: {copied-block: {lines: 9}}", "line 3: copied-block compares files across directories"},
		{"dependency-rule in override", "overrides:\n  - paths: [a]\n    settings:\n      dependency-rule: {layers: [{name: a, paths: [a]}]}", "line 4: dependency-rule compares files across directories"},
		{"rule without verb", "settings:\n  dependency-rule:\n    rules:\n      - from: [a]", "line 4: a rule with from needs either"},
		{"unknown rule field", "settings:\n  dependency-rule:\n    rules:\n      - form: [a]", "line 4: field form not found"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg, err := loadYAML(t, tt.yaml)
			if err == nil {
				_, err = cfg.checks()
			}
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("got error %v, want %q", err, tt.want)
			}
		})
	}
}

// TestDisableOverrides checks that -disable also turns a check off in the
// overrides that turn it on.
func TestDisableOverrides(t *testing.T) {
	cfg, err := loadYAML(t, "overrides:\n  - paths: [web]\n    checks: {empty-catch: error}")
	if err != nil {
		t.Fatal(err)
	}
	cfg.disable([]string{"empty-catch"})
	checks, err := cfg.checks()
	if err != nil {
		t.Fatal(err)
	}
	if slices.ContainsFunc(checks, func(c vibekill.Check) bool { return c.Name == "empty-catch" }) {
		t.Error("empty-catch runs after -disable")
	}
}

// TestLoadFromRoot checks that .vibekill.yaml is read at the root, and that
// its paths are relative to the root.
func TestLoadFromRoot(t *testing.T) {
	root := t.TempDir()
	text := "overrides:\n  - paths: [svc/api]\n    checks: {doc: off}\n"
	if err := os.WriteFile(filepath.Join(root, ".vibekill.yaml"), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := load("", root)
	if err != nil {
		t.Fatal(err)
	}
	if got := cfg.at(golang.New(), "svc/api").Checks["doc"]; got != "off" {
		t.Errorf("doc in svc/api = %q, want off from the override", got)
	}
}

// TestDependencyRulePositions checks that each layer and rule of
// dependency-rule gets its first and last line in the config file.
func TestDependencyRulePositions(t *testing.T) {
	cfg, err := loadYAML(t, `settings:
  dependency-rule:
    layers:
      - name: cli
        paths: [cmd/*]
      - name: model
        paths: ["."]
    rules:
      - to: [github.com/a/b/**]
        used-only-by: [lang/**]
`)
	if err != nil {
		t.Fatal(err)
	}
	rules := cfg.Settings.Deps.Rule
	var got []int
	for _, l := range rules.Layers {
		got = append(got, l.At.Start.Line, l.At.End.Line)
	}
	for _, r := range rules.Rules {
		got = append(got, r.At.Start.Line, r.At.End.Line)
	}
	if want := []int{4, 5, 6, 7, 9, 10}; !slices.Equal(got, want) {
		t.Errorf("got lines %v, want %v", got, want)
	}
	if name := rules.Layers[0].At.Start.File; !strings.HasSuffix(name, "vibekill.yaml") {
		t.Errorf("got file %q, want the config file", name)
	}
}
