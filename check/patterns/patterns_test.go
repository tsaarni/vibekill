package patterns_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/tsaarni/vibekill"
	"github.com/tsaarni/vibekill/check/patterns"
)

type synthLang struct {
	caps  vibekill.Capabilities
	files map[string]*vibekill.File
}

func (l synthLang) Name() string               { return "synth" }
func (l synthLang) Aliases() []string          { return nil }
func (l synthLang) MatchFile(path string) bool { return strings.HasSuffix(path, ".syn") }
func (l synthLang) SkipDir(string) bool        { return false }
func (l synthLang) Caps() vibekill.Capabilities {
	return l.caps
}
func (l synthLang) Parse(path string, _ []byte, _ *vibekill.ParseContext) (*vibekill.File, error) {
	f := l.files[filepath.Base(path)]
	f.Path = path
	return f, nil
}

func span(file string, line int) vibekill.Span {
	return vibekill.Span{
		Start: vibekill.Pos{File: file, Line: line, Column: 1},
		End:   vibekill.Pos{File: file, Line: line, Column: 10},
	}
}

func TestPatternsIR(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"a.syn", "b.syn"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	files := map[string]*vibekill.File{
		"a.syn": {
			PackageName: "utils",
			Span:        span("a.syn", 1),
			Idents:      map[string]int{"tiny": 2, "unusedHook": 1},
			Funcs: []*vibekill.Func{
				{Name: "GetName", GetterField: "Name", NameSpan: span("a.syn", 2)},
				{Name: "Forward", PassThrough: true, NameSpan: span("a.syn", 3), Calls: []vibekill.Call{{CalleeKey: ".tiny"}}},
				{Name: "tiny", Private: true, IsMethod: true, HasBody: true, StmtCount: 1, NameSpan: span("a.syn", 4)},
				{Name: "unusedHook", Private: true, IsMethod: true, HasBody: true, StmtCount: 1, NameSpan: span("a.syn", 5)},
				{Name: "newFoo", ReturnsLiteral: true, NameSpan: span("a.syn", 6)},
			},
			Types: []*vibekill.Type{
				{Name: "Store", Kind: "interface", Methods: []string{"Save"}, NameSpan: span("a.syn", 7)},
				{Name: "SqlStore", Kind: "class", FieldCount: 0, Implements: []string{"Store"}, Methods: []string{"Save"}, NameSpan: span("a.syn", 8)},
				{Name: "SubClass", Kind: "class", FieldCount: 0, HasSuperclass: true, Methods: []string{"Run"}, NameSpan: span("a.syn", 9)},
				{Name: "Namespace", Kind: "class", FieldCount: 0, Methods: []string{"Help"}, NameSpan: span("a.syn", 10)},
			},
			LangFindings: []vibekill.LangFinding{
				{Check: "empty-catch", Span: span("a.syn", 11), Msg: "catch block swallows error without handling it"},
			},
		},
		"b.syn": {
			PackageName: "utils",
			Span:        span("b.syn", 1),
		},
	}

	caps := vibekill.Capabilities{
		PackageScoped:           true,
		FileScopedUnexported:    true,
		SingleUsePrivateMethods: true,
		RepoScopedInterfaces:    true,
	}
	r, err := vibekill.Run([]string{dir}, []vibekill.Language{synthLang{caps: caps, files: files}}, patterns.Checks(), nil)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, f := range r.Findings {
		got = append(got, f.Check+":"+f.Msg)
	}
	want := []string{
		"util-package:package name utils says nothing about its contents",
		"getter:getter GetName only returns a field: name it Name",
		"pass-through:Forward only passes its parameters on to another function",
		"single-use-func:tiny is short and called from one place only: inline it",
		"literal-constructor:newFoo only returns a struct literal",
		"one-impl-interface:interface Store has one implementation in the repository, SqlStore",
		"empty-type-methods:Namespace is an empty class with methods: plain functions may do",
		"empty-catch:catch block swallows error without handling it",
	}
	if !slices.Equal(got, want) {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}
