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

func TestCommentsIR(t *testing.T) {
	sep := &vibekill.CommentGroup{
		Span: span("a.syn", 1, 1),
		List: []vibekill.Comment{{Span: span("a.syn", 1, 1), Raw: "// === Section ===", Text: "=== Section ===", IsLine: true}},
		Text: "=== Section ===",
	}
	longComment := &vibekill.CommentGroup{
		Span: span("a.syn", 3, 4),
		List: []vibekill.Comment{{Span: span("a.syn", 3, 4), Raw: "// " + strings.Repeat("word ", 35), Text: strings.Repeat("word ", 35), IsLine: true}},
		Text: strings.Repeat("word ", 35),
	}
	restateComment := &vibekill.CommentGroup{
		Span: span("a.syn", 10, 10),
		List: []vibekill.Comment{{Span: span("a.syn", 10, 10), Raw: "// return value", Text: "return value", IsLine: true}},
		Text: "return value",
	}
	badDoc := &vibekill.CommentGroup{
		Span: span("a.syn", 20, 20),
		List: []vibekill.Comment{{Span: span("a.syn", 20, 20), Raw: "// Gets user name", Text: "Gets user name", IsLine: true}},
		Text: "Gets user name",
	}

	taggedDoc := &vibekill.CommentGroup{
		Span: span("a.syn", 27, 30),
		List: []vibekill.Comment{{Span: span("a.syn", 27, 30), Raw: "/** Short summary.\n * @param a " + strings.Repeat("detail ", 30) + "\n * @return result\n */", Text: "Short summary.\n@param a " + strings.Repeat("detail ", 30) + "\n@return result", IsLine: false}},
		Text: "Short summary.\n@param a " + strings.Repeat("detail ", 30) + "\n@return result",
	}

	files := map[string]*vibekill.File{
		"a.syn": {
			PackageName: "demo",
			Span:        span("a.syn", 1, 30),
			Comments:    []*vibekill.CommentGroup{sep, longComment, restateComment, badDoc, taggedDoc},
			Funcs: []*vibekill.Func{
				{
					Name:       "Work",
					Exported:   true,
					HasBody:    true,
					Lines:      10,
					Complexity: 2,
					SigSpan:    span("a.syn", 9, 9),
					Comments:   []*vibekill.CommentGroup{restateComment},
					CodeLines:  map[int]bool{11: true},
					StmtsByLine: map[int]vibekill.StmtInfo{
						11: {HeadIdents: []string{"value"}, KindWords: []string{"return"}},
					},
				},
				{
					Name:            "Overridden",
					Exported:        true,
					SkipExportedDoc: true,
					HasBody:         true,
					IsMethod:        true,
					Lines:           10,
					Complexity:      2,
					SigSpan:         span("a.syn", 15, 15),
				},
				{
					Name:       "GetUserName",
					Exported:   true,
					HasBody:    true,
					Lines:      3,
					Complexity: 1,
					Doc:        badDoc,
					DeclIdents: []string{"GetUserName", "user", "name"},
					SigSpan:    span("a.syn", 21, 21),
				},
			},
			Types: []*vibekill.Type{
				{Name: "Store", Kind: "interface", Exported: true, NameSpan: span("a.syn", 25, 25)},
			},
		},
	}

	cfg := comments.Default()
	cfg.Doc.ExportedLines = 5
	caps := vibekill.Capabilities{HasPackageDoc: true, DocRequiresNamePrefix: true, RequireExportedTypeDoc: true}
	got := runSynth(t, caps, files, cfg)
	want := []string{
		"package-doc:package demo has no package comment: say what the package is for",
		"separator:comment draws a separator line: let the code structure show the sections",
		"doc:exported Work has no doc comment: say what it does for the caller",
		"restate:comment repeats the code on the next line: delete it",
		"doc:doc comment of GetUserName should start with GetUserName",
		"restate:doc comment repeats the names in the declaration: say what it is for",
		"doc:exported type Store has no doc comment: say what it is for",
	}
	if !slices.Equal(got, want) {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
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
			if strings.HasPrefix(f, "comment-length:") {
				got = append(got, f)
			}
		}
		if len(got) != tc.want {
			t.Errorf("%s: got %d findings %v, want %d", tc.name, len(got), got, tc.want)
		}
	}
}

// TestStrayDoc checks that a doc comment that starts with the name of another
// declaration is reported, and that the identifiers of the declaration,
// labels, linknames, shared docs, default exports and English words are not
// taken for one.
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
			fn(4, "Read", "blockReader must implement io.Reader.", "blockReader", "p"),
			fn(5, "cvtInt", "convertOp: intXX -> uintXX"),
			fn(6, "runtime_readProfile", "readProfile returns the next chunk."),
			fn(7, "dial", "iOS and gRPC clients dial here."),
			fn(8, "parse", "parse_args splits the arguments."),
			fn(9, "bind", "jQuery, iPhone and eBay apps call this."),
			fn(11, "loadProfile", "`fetchUser()` loads the user."),
			fn(10, "decSyscall", "decGSsyscall leaves the call."),
			fn(12, "splitAddr", "base64Encode encodes the address."),
			fn(13, "default", "handleRequest serves the page."),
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
		if strings.HasPrefix(f, "doc:") {
			got = append(got, f)
		}
	}
	want := []string{
		"doc:doc comment of addFunc starts with collectComments: move it to collectComments, or rewrite it for addFunc",
		"doc:doc comment of parse starts with parse_args: move it to parse_args, or rewrite it for parse",
		"doc:doc comment of decSyscall starts with decGSsyscall: move it to decGSsyscall, or rewrite it for decSyscall",
		"doc:doc comment of loadProfile starts with fetchUser: move it to fetchUser, or rewrite it for loadProfile",
		"doc:doc comment of splitAddr starts with base64Encode: move it to base64Encode, or rewrite it for splitAddr",
		"doc:doc comment of importIndex starts with collectComments: move it to collectComments, or rewrite it for importIndex",
	}
	if !slices.Equal(got, want) {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}
