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
		"package-doc:package demo has no package comment",
		"separator:comment draws a separator line: let the code structure show the sections",
		"comment-length:comment has 35 words, max 30",
		"doc:exported Work has no doc comment: say what it does for the caller",
		"restate:comment repeats the code on the next line",
		"doc:doc comment of GetUserName should start with GetUserName",
		"restate:doc comment repeats the names in the declaration: say what it is for",
		"doc:exported type Store has no doc comment: say what it is for",
	}
	if !slices.Equal(got, want) {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}
