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
				{Name: "SqlStore", Kind: "class", Implements: []string{"Store"}, Methods: []string{"Save"}, NameSpan: span("a.syn", 8)},
				{Name: "SubClass", Kind: "class", HasSuperclass: true, Methods: []string{"Run"}, NameSpan: span("a.syn", 9)},
				{Name: "Namespace", Kind: "class", Methods: []string{"Help"}, NameSpan: span("a.syn", 10)},
			},
			LangFindings: []vibekill.LangFinding{
				{Check: "empty-catch", Span: span("a.syn", 11), Msg: "catch block swallows error without handling it: handle it or rethrow it"},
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
	r, err := vibekill.Run([]string{dir}, []vibekill.Language{synthLang{caps: caps, files: files}}, patterns.Checks(patterns.Default()), nil)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, f := range r.Findings {
		got = append(got, f.Check+":"+f.Msg)
	}
	want := []string{
		"util-package:package name utils says nothing about its contents: move each part to the package it belongs to",
		"getter:getter GetName only returns a field: name it Name",
		"pass-through:Forward only passes its parameters on to another function: call that one directly",
		"single-use-func:tiny is short and called from one place only: inline it",
		"literal-constructor:newFoo only returns a struct literal: write the literal where it is used",
		"one-impl-interface:interface Store has one implementation in the repository, SqlStore: use the type unless callers need to swap it",
		"empty-type-methods:Namespace is an empty class with methods: plain functions may do",
		"empty-catch:catch block swallows error without handling it: handle it or rethrow it",
	}
	if !slices.Equal(got, want) {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestParamClump(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a.syn"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	fn := func(name string, line int, method bool, params ...string) *vibekill.Func {
		f := &vibekill.Func{Name: name, DeclName: name, NameSpan: span("a.syn", line), IsMethod: method}
		for _, p := range params {
			name, typ, _ := strings.Cut(p, " ")
			f.Params, f.ParamTypes = append(f.Params, name), append(f.ParamTypes, typ)
		}
		return f
	}
	file := &vibekill.File{Funcs: []*vibekill.Func{
		// These functions take the same four types under other names and in
		// another order.
		fn("a", 1, false, "n *Node", "lang *Lang", "src []byte", "f *File"),
		fn("b", 2, false, "lang *Lang", "n *Node", "src []byte", "file *File", "path string"),
		fn("c", 3, false, "f *File", "src []byte", "x *Node", "l *Lang"),
		// This function takes only three of the four types.
		fn("d", 4, false, "n *Node", "lang *Lang", "src []byte"),
		// Methods are left out, so the group has three functions only.
		fn("e", 5, true, "n *Node", "lang *Lang", "src []byte", "f *File"),
	}}
	run := func(cfg patterns.Config) []string {
		r, err := vibekill.Run([]string{dir}, []vibekill.Language{synthLang{files: map[string]*vibekill.File{"a.syn": file}}}, patterns.Checks(cfg), nil)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, f := range r.Findings {
			if f.Check == "param-clump" {
				got = append(got, f.Msg)
			}
		}
		return got
	}
	if got := run(patterns.Default()); len(got) != 0 {
		t.Errorf("default settings: got %v, want none", got)
	}
	got := run(patterns.Config{Clump: patterns.ClumpConfig{Params: 4, Funcs: 3}})
	want := []string{
		"a takes *File, *Lang, *Node, []byte like b and c: pass them as one struct",
		"b takes *File, *Lang, *Node, []byte like a and c: pass them as one struct",
		"c takes *File, *Lang, *Node, []byte like a and b: pass them as one struct",
	}
	if !slices.Equal(got, want) {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestEmptyArgs(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a.syn"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	call := func(key string, line, args, empty int) vibekill.Call {
		return vibekill.Call{CalleeKey: key, Span: span("a.syn", line), Args: args, EmptyArgs: empty}
	}
	file := &vibekill.File{
		LocalKeys: []string{"m.record", ".Session.New"},
		Funcs: []*vibekill.Func{{Name: "f", Calls: []vibekill.Call{
			// This call is reported.
			call("m.record", 1, 6, 2),
			// This call has one empty argument.
			call("m.record", 2, 6, 1),
			// This call has a short parameter list.
			call("m.record", 3, 4, 2),
			// This callee is not in the repository.
			call("lib.Cookie.new", 4, 8, 3),
		}}},
	}
	r, err := vibekill.Run([]string{dir}, []vibekill.Language{synthLang{files: map[string]*vibekill.File{"a.syn": file}}}, patterns.Checks(patterns.Default()), nil)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, f := range r.Findings {
		if f.Check == "empty-args" {
			got = append(got, f.Msg)
		}
	}
	want := []string{"record gets 2 of 6 arguments empty: give it an options struct, or split it"}
	if !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}
