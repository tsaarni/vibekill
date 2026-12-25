package vibekill_test

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/tsaarni/vibekill"
)

type stubLang struct {
	name string
	ext  string
	skip string
}

func (l stubLang) Name() string                   { return l.name }
func (l stubLang) Aliases() []string              { return nil }
func (l stubLang) MatchFile(path string) bool     { return strings.HasSuffix(path, l.ext) }
func (l stubLang) Compiled(string, []string) bool { return false }
func (l stubLang) Generated(src []byte) bool      { return strings.HasPrefix(string(src), "generated") }
func (l stubLang) SkipDir(name string) bool       { return name == l.skip }
func (l stubLang) Caps() vibekill.Capabilities {
	return vibekill.Capabilities{Provides: []vibekill.Fact{vibekill.Code}}
}

func (l stubLang) Parse(path string, src []byte, ctx *vibekill.ParseContext) (*vibekill.File, error) {
	if strings.Contains(string(src), "broken") {
		return nil, errors.New(path + ": syntax error")
	}
	lines := strings.Count(string(src), "\n") + 1
	span := vibekill.Span{
		Start: vibekill.Pos{File: path, Line: 1, Column: 1, Offset: 0},
		End:   vibekill.Pos{File: path, Line: lines, Column: 1, Offset: len(src)},
	}
	return &vibekill.File{
		Path: path,
		Span: span,
		Decls: []vibekill.DeclSpan{
			{Name: "F", Span: span},
		},
		Funcs: []*vibekill.Func{
			{Name: "F", DeclName: "F", Span: span, NameSpan: span, Lines: lines},
		},
		Idents: map[string]int{"F": 1, l.name: 1},
	}, nil
}

func filesRead(t *testing.T, dir string, roots ...string) []string {
	t.Helper()
	for i, r := range roots {
		roots[i] = filepath.Join(dir, r)
	}
	var got []string
	list := vibekill.Check{Name: "list", Run: func(p *vibekill.Pass) {
		for _, f := range p.Files {
			rel, _ := filepath.Rel(dir, f.Path)
			got = append(got, filepath.ToSlash(rel))
		}
	}}
	if _, err := vibekill.Run(roots, []vibekill.Language{stubLang{name: "x", ext: ".x"}}, []vibekill.Check{list}, nil); err != nil {
		t.Fatal(err)
	}
	return got
}

func TestRunIsolatesLanguages(t *testing.T) {
	dir := t.TempDir()
	for name, body := range map[string]string{
		"a.go":              "package p\nfunc F() {}\n",
		"b.ts":              "export function F() {}\n",
		"gen.go":            "generated\n",
		"vendor/skip.go":    "package v\n",
		"node_modules/x.ts": "export function X() {}\n",
	} {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	langs := []vibekill.Language{
		stubLang{name: "go", ext: ".go", skip: "vendor"},
		stubLang{name: "typescript", ext: ".ts", skip: "node_modules"},
	}
	var dirPasses, repoPasses []string
	checks := []vibekill.Check{
		{
			Name: "dir-check",
			Run: func(p *vibekill.Pass) {
				dirPasses = append(dirPasses, p.Lang.Name())
				if len(p.Files) != 1 {
					t.Errorf("%s dir pass got %d files, want 1", p.Lang.Name(), len(p.Files))
				}
				p.Report(p.Files[0].Span, "seen %s", p.Lang.Name())
			},
		},
		{
			Name: "repo-check",
			Repo: true,
			Run: func(p *vibekill.Pass) {
				repoPasses = append(repoPasses, p.Lang.Name())
				if p.Idents["go"] > 0 && p.Idents["typescript"] > 0 {
					t.Errorf("repo pass mixed idents across languages: %v", p.Idents)
				}
			},
		},
	}

	res, err := vibekill.Run([]string{dir}, langs, checks, nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.Funcs != 2 {
		t.Fatalf("Funcs = %d, want 2 (generated and skipped dirs excluded)", res.Funcs)
	}
	if len(dirPasses) != 2 || len(repoPasses) != 2 {
		t.Fatalf("passes = dir:%v repo:%v, want 2 each", dirPasses, repoPasses)
	}
	if len(res.Findings) != 2 {
		t.Fatalf("Findings = %d, want 2", len(res.Findings))
	}
	for _, f := range res.Findings {
		if f.Decl != "F" {
			t.Errorf("Finding.Decl = %q, want F", f.Decl)
		}
	}
}

func TestGroupComments(t *testing.T) {
	src := "// first line\n// second line\n//go:generate foo\n\n/**\n * JSDoc summary.\n * Second line.\n */\nx := 1 // inline one\ny := 2 // inline two\n"
	mk := func(line int, raw, text string, directive bool) vibekill.Comment {
		off := strings.Index(src, raw)
		return vibekill.Comment{
			Span: vibekill.Span{
				Start: vibekill.Pos{File: "a.ts", Line: line, Column: 1, Offset: off},
				End:   vibekill.Pos{File: "a.ts", Line: line, Column: len(raw) + 1, Offset: off + len(raw)},
			},
			Text:        text,
			IsLine:      strings.HasPrefix(raw, "//"),
			IsDirective: directive,
		}
	}

	groups := vibekill.GroupComments([]byte(src), []vibekill.Comment{
		mk(1, "// first line", "first line", false),
		mk(2, "// second line", "second line", false),
		mk(3, "//go:generate foo", "go:generate foo", true),
		mk(5, "/**\n * JSDoc summary.\n * Second line.\n */", "JSDoc summary.\nSecond line.", false),
		mk(9, "// inline one", "inline one", false),
		mk(10, "// inline two", "inline two", false),
	})
	if len(groups) != 4 {
		t.Fatalf("got %d groups, want 4 (trailing inline comments must not merge)", len(groups))
	}
	if groups[0].Text != "first line\nsecond line" {
		t.Errorf("group[0].Text = %q", groups[0].Text)
	}
	if groups[1].Text != "JSDoc summary.\nSecond line." {
		t.Errorf("group[1].Text = %q", groups[1].Text)
	}
	if groups[2].Text != "inline one" || groups[3].Text != "inline two" {
		t.Errorf("inline groups = %q, %q", groups[2].Text, groups[3].Text)
	}
}

func TestRunSkipsUnparsableFiles(t *testing.T) {
	dir := t.TempDir()
	for name, src := range map[string]string{"a.x": "ok", "b.x": "broken"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	r, err := vibekill.Run([]string{dir}, []vibekill.Language{stubLang{name: "x", ext: ".x"}}, []vibekill.Check{{Name: "none", Run: func(*vibekill.Pass) {}}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if r.Funcs != 1 || len(r.Skipped) != 1 || !strings.Contains(r.Skipped[0].Error(), "b.x: syntax error") {
		t.Errorf("Funcs = %d, Skipped = %v, want 1 function and b.x skipped", r.Funcs, r.Skipped)
	}
}

// TestRunSkipsIgnoredFiles checks that files that git ignores are left out,
// unless they are tracked or the run starts from them.
// TestRunReadsFilesOnce checks that a file is read once, also if it has symbolic
// links or is in two of the roots.
func TestRunReadsFilesOnce(t *testing.T) {
	dir := t.TempDir()
	for _, d := range []string{"in", "out"} {
		if err := os.Mkdir(filepath.Join(dir, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"in/b.x", "out/c.x"} {
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for link, target := range map[string]string{"in/a.x": "b.x", "in/d.x": "../out/c.x", "in/e.x": "missing.x"} {
		if err := os.Symlink(target, filepath.Join(dir, link)); err != nil {
			t.Fatal(err)
		}
	}
	for _, tt := range []struct{ roots, want []string }{
		{[]string{"in"}, []string{"in/b.x", "in/d.x"}},
		{[]string{"in/a.x"}, []string{"in/a.x"}},
		{[]string{".", "in"}, []string{"in/b.x", "out/c.x"}},
	} {
		if got := filesRead(t, dir, tt.roots...); !slices.Equal(got, tt.want) {
			t.Errorf("files from %v = %v, want %v", tt.roots, got, tt.want)
		}
	}
}

func TestRunSkipsWorktrees(t *testing.T) {
	dir := t.TempDir()
	for name, src := range map[string]string{
		"a.x": "", "copy/a.x": "", "copy/.git": "gitdir: /src/app/.git/worktrees/copy\n",
		"sub/b.x": "", "sub/.git": "gitdir: ../.git/worktrees/main/modules/sub\n", "worktrees/c.x": "",
	} {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for root, want := range map[string][]string{".": {"a.x", "sub/b.x", "worktrees/c.x"}, "copy": {"copy/a.x"}} {
		if got := filesRead(t, dir, root); !slices.Equal(got, want) {
			t.Errorf("files from %s = %v, want %v", root, got, want)
		}
	}
}

func TestRunSkipsIgnoredFiles(t *testing.T) {
	dir := t.TempDir()
	for name, src := range map[string]string{
		".gitignore": "out/\n*.gen.x\n", "a.x": "", "b.gen.x": "", "out/c.x": "", "out/d.x": "",
	} {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, args := range [][]string{{"init", "-q"}, {"add", "-f", "out/d.x"}} {
		if out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	for root, want := range map[string][]string{
		".":       {"a.x", "out/d.x"},
		"b.gen.x": {"b.gen.x"},
	} {
		if got := filesRead(t, dir, root); !slices.Equal(got, want) {
			t.Errorf("files from %s = %v, want %v", root, got, want)
		}
	}
}
