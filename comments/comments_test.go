package comments_test

import (
	"strings"
	"testing"

	"github.com/tsaarni/vibekill"
	"github.com/tsaarni/vibekill/comments"
	"github.com/tsaarni/vibekill/lang/golang"
	"github.com/tsaarni/vibekill/lang/typescript"
)

func run(t *testing.T, dir string, lang vibekill.Language, cfg comments.Config) []string {
	t.Helper()
	r, err := vibekill.Run([]string{dir}, []vibekill.Language{lang}, comments.Checks(cfg), nil)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, f := range r.Findings {
		out = append(out, strings.TrimPrefix(f.String(), dir+"/"))
	}
	return out
}

func TestBad(t *testing.T) {
	want := []string{
		`bad.go:1:1: package bad has no package comment (package-doc)`,
		`bad.go:8:1: Dial has 7 comment lines for 9 code lines (0.78), max 0.25: comment only what the code cannot say (comment-density)`,
		`bad.go:9:2: comment repeats the code on the next line (restate)`,
		`bad.go:11:2: comment repeats the code on the next line (restate)`,
		`bad.go:13:3: comment repeats the code on the next line (restate)`,
		`bad.go:16:2: comment has 35 words, max 25 (comment-length)`,
		`bad.go:21:2: comment repeats the code on the next line (restate)`,
		`bad.go:27:1: complicated has complexity 8 and 17 lines: add a doc comment that explains what is not obvious (doc)`,
		`bad.go:45:6: exported type Server has no doc comment: say what it is for (doc)`,
		`bad.go:49:1: doc comment repeats the names in the declaration: say what it is for (restate)`,
		`bad.go:54:1: comment has 34 words, max 30 (comment-length)`,
		`bad.go:54:1: doc comment of Serve should start with Serve (doc)`,
		`bad.go:65:1: exported Send has no doc comment: say what it does for the caller (doc)`,
		`bad.go:69:1: narrated has 7 comment lines for 7 code lines (1.00), max 0.25: comment only what the code cannot say (comment-density)`,
		`bad.go:74:2: comment repeats the code on the next line (restate)`,
		`bad.go:86:1: comment draws a separator line: let the code structure show the sections (separator)`,
		`bad.go:88:1: comment draws a separator line: let the code structure show the sections (separator)`,
		`bad.go:92:1: comment draws a separator line: let the code structure show the sections (separator)`,
		`bad.go:94:1: comment draws a separator line: let the code structure show the sections (separator)`,
		`bad.go:96:1: comment draws a separator line: let the code structure show the sections (separator)`,
		`bad.go:111:1: comment draws a separator line: let the code structure show the sections (separator)`,
		`bad.go:114:1: diagram has 5 comment lines for 0 code lines (+Inf), max 0.25: comment only what the code cannot say (comment-density)`,
	}
	got := run(t, "testdata/bad", golang.New(), badConfig())
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestGood(t *testing.T) {
	if got := run(t, "testdata/good", golang.New(), lowComplexity()); len(got) > 0 {
		t.Errorf("unexpected findings:\n%s", strings.Join(got, "\n"))
	}
}

func TestBadTS(t *testing.T) {
	want := []string{
		`bad.ts:6:1: dial has 7 comment lines for 8 code lines (0.88), max 0.25: comment only what the code cannot say (comment-density)`,
		`bad.ts:7:2: comment repeats the code on the next line (restate)`,
		`bad.ts:9:2: comment repeats the code on the next line (restate)`,
		`bad.ts:11:3: comment repeats the code on the next line (restate)`,
		`bad.ts:14:2: comment has 35 words, max 25 (comment-length)`,
		`bad.ts:19:2: comment repeats the code on the next line (restate)`,
		`bad.ts:24:1: complicated has complexity 8 and 17 lines: add a doc comment that explains what is not obvious (doc)`,
		`bad.ts:42:18: exported type Server has no doc comment: say what it is for (doc)`,
		`bad.ts:46:1: doc comment repeats the names in the declaration: say what it is for (restate)`,
		`bad.ts:53:1: comment has 35 words, max 30 (comment-length)`,
		`bad.ts:63:1: exported send has no doc comment: say what it does for the caller (doc)`,
		`bad.ts:67:1: narrated has 7 comment lines for 7 code lines (1.00), max 0.25: comment only what the code cannot say (comment-density)`,
		`bad.ts:72:2: comment repeats the code on the next line (restate)`,
		`bad.ts:84:1: comment draws a separator line: let the code structure show the sections (separator)`,
		`bad.ts:86:1: comment draws a separator line: let the code structure show the sections (separator)`,
		`bad.ts:90:1: comment draws a separator line: let the code structure show the sections (separator)`,
		`bad.ts:92:1: comment draws a separator line: let the code structure show the sections (separator)`,
		`bad.ts:94:1: comment draws a separator line: let the code structure show the sections (separator)`,
		`bad.ts:109:1: comment draws a separator line: let the code structure show the sections (separator)`,
	}
	got := run(t, "testdata/ts/bad", typescript.New(), badConfig())
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestGoodTS(t *testing.T) {
	if got := run(t, "testdata/ts/good", typescript.New(), lowComplexity()); len(got) > 0 {
		t.Errorf("unexpected findings:\n%s", strings.Join(got, "\n"))
	}
}

func TestSelf(t *testing.T) {
	if got := run(t, "..", golang.New(), comments.Default()); len(got) > 0 {
		t.Errorf("vibekill fails its own comment checks:\n%s", strings.Join(got, "\n"))
	}
}

func lowComplexity() comments.Config {
	cfg := comments.Default()
	cfg.Doc.Complexity = 5
	return cfg
}

func badConfig() comments.Config {
	cfg := lowComplexity()
	cfg.Doc.ExportedLines = 1
	return cfg
}
