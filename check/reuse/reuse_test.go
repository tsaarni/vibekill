package reuse_test

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/tsaarni/vibekill"
	"github.com/tsaarni/vibekill/check/reuse"
)

type synthLang struct {
	file *vibekill.File
}

func (l synthLang) Name() string               { return "synth" }
func (l synthLang) Aliases() []string          { return nil }
func (l synthLang) MatchFile(path string) bool { return strings.HasSuffix(path, ".syn") }
func (l synthLang) SkipDir(string) bool        { return false }
func (l synthLang) Caps() vibekill.Capabilities {
	return vibekill.Capabilities{}
}
func (l synthLang) Parse(path string, _ []byte, _ *vibekill.ParseContext) (*vibekill.File, error) {
	l.file.Path = path
	return l.file, nil
}

func span(line int) vibekill.Span {
	return vibekill.Span{
		Start: vibekill.Pos{File: "a.syn", Line: line, Column: 1},
		End:   vibekill.Pos{File: "a.syn", Line: line, Column: 10},
	}
}

func TestReuseIR(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a.syn"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	var funcs []*vibekill.Func
	for i := range 60 {
		calls := []vibekill.Call{{CalleeKey: fmt.Sprintf("ext.F%d", i), Span: span(i + 1)}}
		if i < 5 {
			calls = append(calls, vibekill.Call{CalleeKey: "mod.writeErr", Span: span(i + 1)})
		}
		funcs = append(funcs, &vibekill.Func{
			Name:     fmt.Sprintf("filler%d", i),
			HasBody:  true,
			NameSpan: span(i + 1),
			Span:     span(i + 1),
			Calls:    calls,
		})
	}
	funcs = append(funcs,
		&vibekill.Func{
			Name:      "writeErr",
			HasBody:   true,
			StmtCount: 1,
			NameSpan:  span(100),
			Span:      span(100),
			Calls:     []vibekill.Call{{CalleeKey: "http.Error", Span: span(100)}},
		},
		&vibekill.Func{
			Name:     "handle",
			HasBody:  true,
			NameSpan: span(110),
			Span:     span(110),
			Calls:    []vibekill.Call{{CalleeKey: "http.Error", Span: span(111)}},
		},
		&vibekill.Func{
			Name:     "load",
			HasBody:  true,
			NameSpan: span(120),
			Span:     span(120),
			Calls: []vibekill.Call{
				{CalleeKey: "ext.Open", Span: span(121)},
				{CalleeKey: "ext.Parse", Span: span(122)},
				{CalleeKey: "ext.Check", Span: span(123)},
				{CalleeKey: "ext.Close", Span: span(124)},
			},
		},
		&vibekill.Func{
			Name:     "reload",
			HasBody:  true,
			NameSpan: span(130),
			Span:     span(130),
			Calls: []vibekill.Call{
				{CalleeKey: "ext.Open", Span: span(131)},
				{CalleeKey: "ext.Parse", Span: span(132)},
				{CalleeKey: "ext.Check", Span: span(133)},
				{CalleeKey: "ext.Close", Span: span(134)},
				{CalleeKey: "ext.Notify", Span: span(135)},
			},
		},
	)

	f := &vibekill.File{
		ModulePath: "mod",
		LocalKeys:  []string{"mod.writeErr", "mod.handle", "mod.load", "mod.reload"},
		Funcs:      funcs,
	}
	r, err := vibekill.Run([]string{dir}, []vibekill.Language{synthLang{file: f}}, reuse.Checks(reuse.Default()), nil)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, fd := range r.Findings {
		got = append(got, fd.Check)
	}
	if !slices.Contains(got, "similar-func") {
		t.Errorf("expected similar-func finding, got %v", r.Findings)
	}
	if !slices.Contains(got, "wrapper-bypass") {
		t.Errorf("expected wrapper-bypass finding, got %v", r.Findings)
	}
}
