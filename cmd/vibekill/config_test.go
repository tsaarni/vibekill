package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/tsaarni/vibekill"
	"github.com/tsaarni/vibekill/lang/golang"
)

// realDir returns dir in the form of repoRoot, which is absolute and has no
// symbolic links.
func realDir(t *testing.T, dir string) string {
	t.Helper()
	abs, err := filepath.Abs(dir)
	if err == nil {
		abs, err = filepath.EvalSymlinks(abs)
	}
	if err != nil {
		t.Fatal(err)
	}
	return abs
}

// loadYAML loads the config in text over the defaults.
func loadYAML(t *testing.T, text string) (*config, error) {
	t.Helper()
	name := filepath.Join(t.TempDir(), "vibekill.yaml")
	if err := os.WriteFile(name, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	return load([]string{name}, "testdata/example")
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
		{"none", "", []string{"comment/too-long:error", "error/ignored:hint"}},
		{"off by path", `
overrides:
  - paths: [net]
    checks: {comment/too-long: off}`, []string{"error/ignored:hint"}},
		{"off outside a path", `
overrides:
  - skip-paths: [web]
    checks: {comment/too-long: off, error/ignored: off}`, []string{"error/ignored:hint"}},
		{"off by file", `
overrides:
  - paths: ["**/flow.go"]
    checks: {comment/too-long: off}`, []string{"error/ignored:hint"}},
		{"on only for a file", `
checks: {comment/too-long: off}
overrides:
  - paths: [net]
    skip-paths: [net/addr.go]
    checks: {comment/too-long: error}`, []string{"comment/too-long:error", "error/ignored:hint"}},
		{"doublestar", `
overrides:
  - paths: ["**/web"]
    checks: {error/ignored: off}`, []string{"comment/too-long:error"}},
		{"by lang alias", `
overrides:
  - langs: [ts]
    checks: {error/ignored: error}`, []string{"comment/too-long:error", "error/ignored:error"}},
		{"lang and path both match", `
overrides:
  - langs: [go]
    paths: [web]
    checks: {error/ignored: off}`, []string{"comment/too-long:error", "error/ignored:hint"}},
		{"later wins", `
overrides:
  - paths: [net]
    checks: {comment/too-long: off}
  - langs: [go]
    checks: {comment/too-long: hint}`, []string{"comment/too-long:hint", "error/ignored:hint"}},
		{"on only in an override", `
checks: {error/ignored: off}
overrides:
  - paths: [web]
    checks: {error/ignored: error}`, []string{"comment/too-long:error", "error/ignored:error"}},
		{"settings", `
overrides:
  - paths: [net]
    checks: {comment/too-long: {words: 40}}`, []string{"error/ignored:hint"}},
		{"setting keeps the level", `
checks: {comment/too-long: hint}
overrides:
  - paths: [net]
    checks: {comment/too-long: {words: 24}}`, []string{"comment/too-long:hint", "error/ignored:hint"}},
		{"level keeps the setting", `
checks: {comment/too-long: {words: 40}}
overrides:
  - paths: [net]
    checks: {comment/too-long: error}`, []string{"error/ignored:hint"}},
		{"level and setting", `
checks: {comment/too-long: {level: off, words: 40}}
overrides:
  - paths: [net]
    checks: {comment/too-long: {level: hint, words: 20}}`, []string{"comment/too-long:hint", "error/ignored:hint"}},
	}
	dir := realDir(t, "testdata/example")
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg, err := loadYAML(t, tt.yaml)
			if err != nil {
				t.Fatal(err)
			}
			s := scope{dirs: []string{dir}, langs: allLangs(), checks: cfg.checks(), cfg: cfg, root: dir}
			r, err := s.run(nil)
			if err != nil {
				t.Fatal(err)
			}
			var got []string
			for _, f := range r.Findings {
				if f.Check == "comment/too-long" || f.Check == "error/ignored" {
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

// TestSettingsForSomeFiles checks that settings for only some files of a
// directory are an error, while whole directories can be left out.
func TestSettingsForSomeFiles(t *testing.T) {
	dir := realDir(t, "testdata/example")
	for _, tt := range []struct{ filter, want string }{
		{"skip-paths: [web]", ""},
		{"skip-paths: [net/addr.go]", "vibekill.yaml: line 3: the settings of a check cannot differ between the files of one directory, and this override selects only some files of net: "},
	} {
		cfg, err := loadYAML(t, "overrides:\n  - "+tt.filter+"\n    checks: {size/too-big: {file-lines: 9}}")
		if err != nil {
			t.Fatal(err)
		}
		s := scope{dirs: []string{dir}, langs: allLangs(), checks: cfg.checks(), cfg: cfg, root: dir}
		_, err = s.run(nil)
		if tt.want == "" && err != nil || tt.want != "" && (err == nil || !strings.Contains(err.Error(), tt.want)) {
			t.Errorf("%s: got error %v, want %q", tt.filter, err, tt.want)
		}
	}
}

func TestOverrideErrors(t *testing.T) {
	tests := []struct {
		name, yaml, want string
	}{
		{"no paths or langs", "overrides:\n  - checks: {comment/missing: off}", "line 2: an override needs paths, skip-paths or langs"},
		{"unknown lang", "overrides:\n  - langs: [cobol]", "line 2: unknown language"},
		{"absolute path", "overrides:\n  - paths: [/src]", "not a slash-separated pattern"},
		{"parent directory", "overrides:\n  - paths:\n      - web\n      - ../lib", `line 4: path "../lib" is not a slash-separated pattern`},
		{"root", "overrides:\n  - paths: [./]", `line 2: path "./" is not clear: leave out paths to select everything`},
		{"misspelled path", "overrides:\n  - paths: [net]\n    skip-paths: [net/adr.go]", `line 3: path "net/adr.go" matches no file or directory`},
		{"no quotes", "overrides:\n  - paths: [**/web]", "line 2: did not find expected alphabetic or numeric character: put a path that starts with * in quotes"},
		{"unknown field", "overrides:\n  - paths: [a]\n    chekcs: {comment/missing: off}", "line 3: field chekcs not found"},
		{"unknown check", "overrides:\n  - paths: [a]\n    checks: {dock: off}", `line 3: unknown check "dock"`},
		{"bad level", "overrides:\n  - paths: [a]\n    checks: {comment/missing: warn}", "line 3: check comment/missing: \"warn\" is not error, hint or off"},
		{"bad level with settings", "checks:\n  size/too-big:\n    level: warn", "line 2: check size/too-big: \"warn\" is not error, hint or off"},
		{"unknown setting", "checks:\n  size/too-big:\n    level: hint\n    lines: 9", "line 4: size/too-big has no setting \"lines\", only level, file-lines, func-complexity, type-methods"},
		{"setting of a check without any", "checks: {pattern/getter: {lines: 9}}", "line 1: pattern/getter has no setting \"lines\", only level"},
		{"setting with a bad value", "checks:\n  size/too-big: {func-complexity: many}", "line 2: cannot unmarshal !!str `many` into int"},
		{"same check twice", "checks:\n  size/too-big: off\n  size/too-big: hint", "line 3: mapping key \"size/too-big\" already defined at line 2"},
		{"old settings", "settings:\n  size/too-big: {func-complexity: 9}", "line 2: settings is no longer used: write the settings of a check under checks"},
		{"old settings in an override", "overrides:\n  - langs: [go]\n    settings: {size/too-big: {func-complexity: 9}}", "line 3: settings is no longer used"},
		{"repo setting", "overrides:\n  - paths: [a]\n    checks: {reuse/copied: {lines: 9}}", "line 3: reuse/copied compares files across directories"},
		{"check of another language", "overrides:\n  - langs: [ts, python]\n    checks:\n      error/failed-to: error\n      error/recover: error", "line 5: error/recover does not check TypeScript or Python, only Go"},
		{"bad value", "checks:\n  comment/not-allowed:\n    unexported: [fnc]", "line 3: \"fnc\" is not one of [func field]"},
		{"import rule without list", "checks:\n  dependency/rule:\n    imports:\n      src:\n        web:", "line 5: web needs a list of directories, such as [ui], or []"},
		{"imports without section", "checks:\n  dependency/rule:\n    imports:\n      src/web: [ui]", "line 4: section src/web needs a line for each directory in it, such as web: [ui]"},
		{"import rule with a bad path", "checks:\n  dependency/rule:\n    imports:\n      src:\n        web: [../ui]", "line 5: \"../ui\" is not a path"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := loadYAML(t, tt.yaml)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("got error %v, want %q", err, tt.want)
			}
		})
	}
}

// TestSkipOverrides checks that -skip also turns a check off in the
// overrides that turn it on.
func TestSkipOverrides(t *testing.T) {
	cfg, err := loadYAML(t, "overrides:\n  - paths: [web]\n    checks: {error/ignored: error}")
	if err != nil {
		t.Fatal(err)
	}
	cfg.disable([]string{"error/ignored"})
	if slices.ContainsFunc(cfg.checks(), func(c vibekill.Check) bool { return c.Name == "error/ignored" }) {
		t.Error("error/ignored runs after -skip")
	}
}

// TestLoadFromRoot checks that .vibekill.yaml is read at the root, and that
// its paths are relative to the root.
func TestLoadFromRoot(t *testing.T) {
	root := t.TempDir()
	text := "overrides:\n  - paths: [svc/api]\n    checks: {comment/missing: off}\n"
	if err := os.MkdirAll(filepath.Join(root, "svc/api"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".vibekill.yaml"), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := load(nil, root)
	if err != nil {
		t.Fatal(err)
	}
	if got := cfg.at(golang.New(), "svc/api/a.go").Checks.levels["comment/missing"]; got != "off" {
		t.Errorf("comment/missing in svc/api = %q, want off from the override", got)
	}
}

// TestImportRules checks that the import rules keep their order, and get their
// first and last line in the config file.
func TestImportRules(t *testing.T) {
	cfg, err := loadYAML(t, `checks:
  dependency/rule:
    imports:
      src:
        web/: [./cart, /tools/]
        cart: []
      ./src/web:
        # A comment is not part of the rule.
        app:
          - ...
          - ui
`)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, r := range cfg.Checks.Deps.Imports {
		got = append(got, fmt.Sprint(r.Section, " ", r.Dir, " ", r.Imports, " ", r.At.Start.Line, "-", r.At.End.Line))
	}
	want := []string{"src web [cart /tools] 5-5", "src cart [] 6-6", "src/web app [... ui] 9-11"}
	if !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
	if name := cfg.Checks.Deps.Imports[0].At.Start.File; !strings.HasSuffix(name, "vibekill.yaml") {
		t.Errorf("got file %q, want the config file", name)
	}
}

// TestCheckNames checks that each check is named by its group and rule.
func TestCheckNames(t *testing.T) {
	name := regexp.MustCompile(`^[a-z]+/[a-z]+(-[a-z]+)*$`)
	for _, c := range allChecks(&config{}) {
		if !name.MatchString(c.Name) {
			t.Errorf("check %q is not named group/rule, such as reuse/copied", c.Name)
		}
	}
}

// TestQuestions checks how the questions section is read, and that the checks
// accept a config file with it.
func TestQuestions(t *testing.T) {
	const own = "\n  decide/own:\n    view: comment\n    statement: S\n    message: M\n"
	tests := []struct {
		name string
		yaml string
		// want holds the name, threshold and statement of each question, or the
		// end of the error.
		want string
	}{
		{"none", "", ""},
		{"empty", "questions:", ""},
		{"two", "questions:" + own + strings.Replace(own, "own", "a", 1)[1:], "decide/a 0.8 S, decide/own 0.8 S"},
		{"threshold", "questions:" + own + "    threshold: 0", "decide/own 0 S"},
		{"no prefix", "questions:" + strings.Replace(own, "decide/", "", 1), "own: the name of a question starts with decide/"},
		{"unknown view", "questions:" + strings.Replace(own, "comment", "type", 1), `decide/own: unknown view "type": use comment, file, function, section, test`},
		{"exported in a view without it", "questions:" + strings.Replace(own, "comment", "test", 1) + "    exported: true", "decide/own: the view test does not support the field exported"},
		{"unknown field", "questions:" + own + "    langs: [go]", "line 6: field langs not found in type decide.Question"},
		{"misspelled path", "questions:" + own + "    skip-paths: [\"**/no\", nett]", `line 6: path "nett" matches no file or directory`},
		{"no statement", "questions:" + strings.Replace(own, "S", `""`, 1), "decide/own: a question needs a statement"},
		{"no message", "questions:" + strings.Replace(own, "M", `""`, 1), "decide/own: a question needs a message"},
		{"threshold over 1", "questions:" + own + "    threshold: 70", "decide/own: threshold 70 is not from 0 to 1"},
	}
	for _, tt := range tests {
		cfg, err := loadYAML(t, tt.yaml)
		if err != nil {
			t.Errorf("%s: the checks do not accept the file: %v", tt.name, err)
			continue
		}
		questions, err := cfg.questions()
		if err != nil {
			if !strings.HasSuffix(err.Error(), tt.want) || tt.want == "" {
				t.Errorf("%s: got error %q, want %q", tt.name, err, tt.want)
			}
			continue
		}
		var got []string
		for _, q := range questions {
			got = append(got, fmt.Sprintf("%s %v %s", q.Name, *q.Threshold, q.Statement))
		}
		if got := strings.Join(got, ", "); got != tt.want {
			t.Errorf("%s: got %q, want %q", tt.name, got, tt.want)
		}
	}
}

// TestLibrary checks that the questions of the library can be asked, are named
// after their file, and are in the guide.
func TestLibrary(t *testing.T) {
	files, err := filepath.Glob("../../skill/questions/*.yaml")
	if err != nil || len(files) == 0 {
		t.Fatalf("got %d files, error %v", len(files), err)
	}
	guide, err := os.ReadFile("../../skill/decide.md")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range files {
		cfg, err := load([]string{name}, ".")
		if err != nil {
			t.Error(err)
			continue
		}
		questions, err := cfg.questions()
		if err != nil {
			t.Error(err)
			continue
		}
		base := filepath.Base(name)
		if !strings.Contains(string(guide), "](questions/"+base+")") {
			t.Errorf("%s is not in skill/decide.md", base)
		}
		for _, q := range questions {
			short := strings.TrimPrefix(q.Name, "decide/")
			if !strings.HasPrefix(short, strings.TrimSuffix(base, ".yaml")+"-") {
				t.Errorf("%s: the name of %s does not start with the name of the file", base, q.Name)
			}
			if !strings.Contains(string(guide), "| `"+short+"` |") {
				t.Errorf("%s is not in skill/decide.md", q.Name)
			}
		}
	}
}

func TestLoadDefaultConfig(t *testing.T) {
	cfg, err := load(nil, ".")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range allChecks(cfg) {
		if cfg.Checks.levels[c.Name] == "" {
			t.Errorf("default.yaml has no level for %s", c.Name)
		}
	}
}
