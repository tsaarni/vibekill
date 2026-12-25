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
	files map[string]*vibekill.File
}

func (l synthLang) Name() string                   { return "synth" }
func (l synthLang) Aliases() []string              { return nil }
func (l synthLang) MatchFile(path string) bool     { return strings.HasSuffix(path, ".syn") }
func (l synthLang) Compiled(string, []string) bool { return false }
func (l synthLang) Generated([]byte) bool          { return false }
func (l synthLang) SkipDir(string) bool            { return false }
func (l synthLang) Caps() vibekill.Capabilities {
	return vibekill.Capabilities{Provides: []vibekill.Fact{vibekill.Code}}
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
			if f.Check == "pattern/param-clump" {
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
		"a takes *File, *Lang, *Node, []byte like b and c: pass them as one value",
		"b takes *File, *Lang, *Node, []byte like a and c: pass them as one value",
		"c takes *File, *Lang, *Node, []byte like a and b: pass them as one value",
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
		LocalKeys: []string{"m.record", ".new"},
		Funcs: []*vibekill.Func{{Name: "f", Calls: []vibekill.Call{
			// This call is reported.
			call("m.record", 1, 6, 2),
			// This call has one empty argument.
			call("m.record", 2, 6, 1),
			// This call has a short parameter list.
			call("m.record", 3, 4, 2),
			// This callee is not in the repository.
			call("lib.fetch", 4, 8, 3),
			// This call of a method is reported by its name.
			call(".new", 5, 6, 3),
		}}},
	}
	r, err := vibekill.Run([]string{dir}, []vibekill.Language{synthLang{files: map[string]*vibekill.File{"a.syn": file}}}, patterns.Checks(patterns.Default()), nil)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, f := range r.Findings {
		if f.Check == "pattern/empty-args" {
			got = append(got, f.Msg)
		}
	}
	want := []string{
		"record gets 2 of 6 arguments empty: put the optional ones in one parameter, or split it",
		"new gets 3 of 6 arguments empty: put the optional ones in one parameter, or split it",
	}
	if !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}
