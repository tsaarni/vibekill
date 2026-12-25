package comments_test

import (
	"fmt"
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

func (l synthLang) Name() string                   { return "synth" }
func (l synthLang) Aliases() []string              { return nil }
func (l synthLang) MatchFile(path string) bool     { return strings.HasSuffix(path, ".syn") }
func (l synthLang) Compiled(string, []string) bool { return false }
func (l synthLang) Generated([]byte) bool          { return false }
func (l synthLang) SkipDir(string) bool            { return false }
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

func resultOf(t *testing.T, caps vibekill.Capabilities, files map[string]*vibekill.File, cfg comments.Config) *vibekill.Result {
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
	return r
}

func runSynth(t *testing.T, caps vibekill.Capabilities, files map[string]*vibekill.File, cfg comments.Config) []string {
	t.Helper()
	var out []string
	for _, f := range resultOf(t, caps, files, cfg).Findings {
		out = append(out, f.Check+":"+f.Msg)
	}
	return out
}

func TestCommentLengthRecurs(t *testing.T) {
	long := strings.Repeat("word ", 31)
	file := func(longs, shorts int) *vibekill.File {
		fn := &vibekill.Func{Name: "f"}
		for i := range longs + shorts {
			// The words after the first tag do not count.
			text := "short @tag"
			if i < longs {
				text = long + "@tag"
			}
			fn.Comments = append(fn.Comments, &vibekill.CommentGroup{Span: span("x", 10*i+1, 10*i+1), Text: text, List: []vibekill.Comment{{Text: text, Tags: "@tag"}}})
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
			fn(8, "default", "maxRetries is how often it tries."),
			{Name: "default", Unnamed: true, Complexity: 1, Doc: doc(9, "maxRetries is how often it tries.")},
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
		"comment/wrong-name:doc comment of default starts with maxRetries: move it to maxRetries, or rewrite it for default",
		"comment/wrong-name:doc comment of importIndex starts with collectComments: move it to collectComments, or rewrite it for importIndex",
	}
	if !slices.Equal(got, want) {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// TestNotAllowed checks which comments the list reports, and that
// comment/missing does not ask for a comment that the list bans.
func TestNotAllowed(t *testing.T) {
	doc := func(line int) *vibekill.CommentGroup {
		return &vibekill.CommentGroup{Span: span("a.syn", line, line), Text: "Something about it."}
	}
	fields, private, mixed, directive := doc(5), doc(8), doc(9), doc(10)
	directive.List = []vibekill.Comment{{Text: "Something about it."}, {IsDirective: true}}
	file := func(test bool) *vibekill.File {
		return &vibekill.File{
			Test: test,
			Funcs: []*vibekill.Func{
				{Name: "Open", Exported: true, HasBody: true, Lines: 90, Doc: doc(1)},
				{Name: "long", HasBody: true, Lines: 90, Doc: doc(2)},
				{Name: "bare", HasBody: true, Lines: 90, SigSpan: span("a.syn", 3, 3)},
				{Name: "a", HasBody: true, Doc: private},
				{Name: "b", HasBody: true, Doc: private},
				{Name: "c", HasBody: true, Doc: mixed},
				{Name: "fast", HasBody: true, Doc: directive},
				{Name: "D", Exported: true, HasBody: true, Doc: mixed},
			},
			Types: []*vibekill.Type{{Name: "T", Fields: []vibekill.Field{
				{Name: "both", Comments: []*vibekill.CommentGroup{doc(4), doc(6)}},
				{Name: "Addr", Exported: true, Comments: []*vibekill.CommentGroup{doc(7)}},
				{Name: "plain"},
				{Name: "x", Comments: []*vibekill.CommentGroup{fields}},
				{Name: "Y", Exported: true, Comments: []*vibekill.CommentGroup{fields}},
			}}},
		}
	}
	for _, tt := range []struct {
		name   string
		banned []comments.Construct
		test   bool
		want   []string
	}{
		{"nothing", nil, false, []string{"missing: bare"}},
		{"functions", []comments.Construct{comments.Func}, false, []string{"not-allowed: long", "not-allowed: a", "not-allowed: fast, keep the directive"}},
		{"fields", []comments.Construct{comments.Field}, false, []string{"missing: bare", "not-allowed: field both", "not-allowed: field both"}},
		{"in a test file", []comments.Construct{comments.Func, comments.Field}, true, nil},
	} {
		cfg := comments.Default()
		cfg.NotAllowed.Unexported = tt.banned
		var got []string
		for _, f := range runSynth(t, vibekill.Capabilities{}, map[string]*vibekill.File{"a.syn": file(tt.test)}, cfg) {
			if msg, ok := strings.CutPrefix(f, "comment/not-allowed:comment on "); ok {
				name, advice, _ := strings.Cut(msg, ",")
				if strings.Contains(advice, "keep the directive") {
					name += ", keep the directive"
				}
				got = append(got, "not-allowed: "+name)
			} else if msg, ok := strings.CutPrefix(f, "comment/missing:"); ok {
				got = append(got, "missing: "+strings.Fields(msg)[0])
			}
		}
		if !slices.Equal(got, tt.want) {
			t.Errorf("%s: got %q, want %q", tt.name, got, tt.want)
		}
	}
}

// TestInFunction checks which comments inside functions are reported, and that
// the other checks do not report them again.
func TestInFunction(t *testing.T) {
	comment := func(line int, text string) *vibekill.CommentGroup {
		s := span("a.syn", line, line)
		s.Start.Offset, s.End.Offset = 10*line, 10*line+5
		return &vibekill.CommentGroup{Span: s, Text: text, List: []vibekill.Comment{{Text: text, IsLine: true, IsDirective: text == ""}}}
	}
	file := func(test bool) *vibekill.File {
		innerDoc, inInner := comment(5, "Inner docs."), comment(6, "One.\nTwo.\nThree.")
		body := []*vibekill.CommentGroup{comment(3, ""), comment(4, "-----"), innerDoc, inInner}
		return &vibekill.File{
			Test:     test,
			Doc:      comment(1, "What the file is about."),
			Comments: append([]*vibekill.CommentGroup{comment(1, "What the file is about.")}, body...),
			Funcs: []*vibekill.Func{
				{Name: "outer", Doc: comment(2, "Outer docs."), Span: span("a.syn", 2, 9), Comments: body},
				{Name: "inner", Doc: innerDoc, Span: span("a.syn", 5, 8), Comments: []*vibekill.CommentGroup{inInner}},
			},
		}
	}
	for _, tt := range []struct {
		name string
		test bool
		want []string
	}{
		{"code", false, []string{"4 comment/in-function", "6 comment/in-function"}},
		{"test file", true, []string{"4 comment/divider", "4 comment/too-many", "6 comment/too-many"}},
	} {
		r := resultOf(t, vibekill.Capabilities{}, map[string]*vibekill.File{"a.syn": file(tt.test)}, comments.Default())
		var got []string
		for _, f := range r.Findings {
			got = append(got, fmt.Sprintf("%d %s", f.Pos.Line, f.Check))
		}
		if !slices.Equal(got, tt.want) {
			t.Errorf("%s: got %q, want %q", tt.name, got, tt.want)
		}
	}
}
