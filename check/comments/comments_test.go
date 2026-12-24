package comments_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/tsaarni/vibekill"
	"github.com/tsaarni/vibekill/check/comments"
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

func span(file string, startLine, endLine int) vibekill.Span {
	return vibekill.Span{
		Start: vibekill.Pos{File: file, Line: startLine, Column: 1},
		End:   vibekill.Pos{File: file, Line: endLine, Column: 1},
	}
}

func runSynth(t *testing.T, caps vibekill.Capabilities, files map[string]*vibekill.File, cfg comments.Config) []string {
	t.Helper()
	dir := t.TempDir()
	for name := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	r, err := vibekill.Run([]string{dir}, []vibekill.Language{synthLang{caps: caps, files: files}}, comments.Checks(cfg), nil)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, f := range r.Findings {
		out = append(out, f.Check+":"+f.Msg)
	}
	return out
}

func TestCommentLengthRecurs(t *testing.T) {
	long := strings.Repeat("word ", 31)
	file := func(longs, shorts int) *vibekill.File {
		fn := &vibekill.Func{Name: "f"}
		for i := range longs + shorts {
			text := "short"
			if i < longs {
				text = long
			}
			fn.Comments = append(fn.Comments, &vibekill.CommentGroup{Span: span("x", 10*i+1, 10*i+1), Text: text})
		}
		return &vibekill.File{Funcs: []*vibekill.Func{fn}, Comments: fn.Comments}
	}
	cfg := comments.Default()
	for _, tc := range []struct {
		name          string
		longs, shorts int
		want          int
	}{
		{"one long comment is fine", 1, 0, 0},
		{"two are not yet a habit", 2, 0, 0},
		{"three of four are", 3, 1, 3},
		{"three of seven are not", 3, 4, 0},
	} {
		var got []string
		for _, f := range runSynth(t, vibekill.Capabilities{}, map[string]*vibekill.File{"a.syn": file(tc.longs, tc.shorts)}, cfg) {
			if strings.HasPrefix(f, "comment/too-long:") {
				got = append(got, f)
			}
		}
		if len(got) != tc.want {
			t.Errorf("%s: got %d findings %v, want %d", tc.name, len(got), got, tc.want)
		}
	}
}

// TestStrayDoc checks that a doc comment that starts with the name of another
// declaration is reported, and that parameters, names such as iOS and the doc
// of a group of declarations are not taken for one.
func TestStrayDoc(t *testing.T) {
	doc := func(line int, text string) *vibekill.CommentGroup {
		return &vibekill.CommentGroup{Span: span("a.syn", line, line), Text: text}
	}
	fn := func(line int, name, text string, declIdents ...string) *vibekill.Func {
		return &vibekill.Func{Name: name, DeclIdents: append(declIdents, name), Complexity: 1, Doc: doc(line, text)}
	}
	files := map[string]*vibekill.File{"a.syn": {
		PackageName: "demo",
		Funcs: []*vibekill.Func{
			fn(1, "addFunc", "collectComments collects the comments of the file."),
			fn(2, "addFunc", "addFunc adds fn to the file."),
			fn(3, "send", "maxRetries is how often send tries again.", "req", "maxRetries"),
			fn(7, "dial", "iOS and gRPC clients dial here."),
		},
		Types: []*vibekill.Type{
			{Name: "importIndex", DeclIdents: []string{"importIndex"}, Doc: doc(20, "The collectComments method collects all comments.")},
			{Name: "cache", DeclIdents: []string{"cache", "maxSize"}, Doc: doc(21, "The maxSize field caps the cache.")},
		},
	}}
	shared := doc(14, "parseArgs splits argv.")
	files["a.syn"].Funcs = append(files["a.syn"].Funcs,
		&vibekill.Func{Name: "parseArgs", DeclIdents: []string{"parseArgs"}, Complexity: 1, Doc: shared},
		&vibekill.Func{Name: "joinArgs", DeclIdents: []string{"joinArgs"}, Complexity: 1, Doc: shared})
	var got []string
	for _, f := range runSynth(t, vibekill.Capabilities{}, files, comments.Default()) {
		if strings.HasPrefix(f, "comment/wrong-name:") {
			got = append(got, f)
		}
	}
	want := []string{
		"comment/wrong-name:doc comment of addFunc starts with collectComments: move it to collectComments, or rewrite it for addFunc",
		"comment/wrong-name:doc comment of importIndex starts with collectComments: move it to collectComments, or rewrite it for importIndex",
	}
	if !slices.Equal(got, want) {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// TestUnneeded checks that the comment of a function is reported only if the
// function is simple and not exported, and never if comment/missing asks for it.
func TestUnneeded(t *testing.T) {
	line := 0
	fn := func(name string, lines, complexity int) *vibekill.Func {
		line++
		doc := &vibekill.CommentGroup{Span: span("a.syn", line, line), Text: "Something about it."}
		return &vibekill.Func{Name: name, HasBody: true, Lines: lines, Complexity: complexity, Doc: doc}
	}
	// group returns functions that share the comment of the first one.
	group := func(fns ...*vibekill.Func) []*vibekill.Func {
		for _, f := range fns {
			f.Doc = fns[0].Doc
		}
		return fns
	}
	exported, bare := fn("exported", 5, 1), fn("bare", 5, 1)
	exported.Exported, bare.Doc = true, nil
	for _, tt := range []struct {
		name  string
		funcs []*vibekill.Func
		test  bool
		// missing is the complexity from which comment/missing asks for a comment.
		missing int
		want    []string
	}{
		{"simple", []*vibekill.Func{fn("simple", 19, 7)}, false, 20, []string{"simple"}},
		{"in a test file", []*vibekill.Func{fn("helper", 5, 1)}, true, 20, nil},
		{"long", []*vibekill.Func{fn("long", 20, 1)}, false, 20, nil},
		{"complex", []*vibekill.Func{fn("complex", 5, 8)}, false, 20, nil},
		{"asked by comment/missing", []*vibekill.Func{fn("asked", 5, 6)}, false, 6, nil},
		{"exported", []*vibekill.Func{exported}, false, 20, nil},
		{"no comment", []*vibekill.Func{bare}, false, 20, nil},
		{"shared", group(fn("a", 1, 1), fn("b", 1, 1)), false, 20, []string{"a"}},
		{"shared with a complex one", group(fn("a", 1, 1), fn("b", 5, 8)), false, 20, nil},
	} {
		cfg := comments.Default()
		cfg.Missing.Complexity = tt.missing
		var got []string
		for _, f := range runSynth(t, vibekill.Capabilities{}, map[string]*vibekill.File{"a.syn": {Test: tt.test, Funcs: tt.funcs}}, cfg) {
			if msg, ok := strings.CutPrefix(f, "comment/unneeded:"); ok {
				got = append(got, strings.Fields(msg)[0])
			}
		}
		if !slices.Equal(got, tt.want) {
			t.Errorf("%s: reported %v, want %v", tt.name, got, tt.want)
		}
	}
}
