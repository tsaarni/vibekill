package decide_test

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/tsaarni/vibekill"
	"github.com/tsaarni/vibekill/decide"
	"github.com/tsaarni/vibekill/internal/paths"
	"github.com/tsaarni/vibekill/lang/golang"
	"github.com/tsaarni/vibekill/lang/java"
	"github.com/tsaarni/vibekill/lang/markdown"
	"github.com/tsaarni/vibekill/lang/python"
	"github.com/tsaarni/vibekill/lang/typescript"
)

// TestCases checks which code the question of each view is asked about, where
// its hint is printed, and the text that is sent.
func TestCases(t *testing.T) {
	dir := t.TempDir()
	for name, text := range map[string]string{
		"a.go": `package a

// Open is exported.
func Open() {}

// shut is not exported.
func shut() int {
	return 1 // One.
}

func plain() {}
`,
		"a_test.go": `package a

import "testing"

func TestMain(m *testing.M) {}

func TestOpen(t *testing.T) {}

// TestShut has a comment.
func TestShut(t *testing.T) {}

// helper is not a test.
func helper() {}

func Testify() {}
`,
		"b.ts": "// Two functions.\nconst one = () => 1, two = () => 2;\n",
		"b.test.ts": `describe("b", () => {
	// It has a comment.
	it("adds", () => {});
	test.each([1, 2])("each %d", (n) => {});
	test.skip("skipped", () => {});
	test.describe("group", () => {});
	beforeEach(() => {});
});
`,
		"d.py":              "def ring():\n    \"\"\"Rings the bell.\"\"\"\n    bell()\n",
		"test_d.py":         "def test_ring(): ...\ndef helper(): ...\n",
		"lib/x/e.go":        "package x\n\nfunc deep() {}\n",
		"lib/f.go":          "package lib\n\nfunc top() {}\n",
		"docs/use.md":       "Read this.\n\n# Use\n\n## Install\n\nRun it.\n",
		".claude/skill.mdx": "# Skill\n\n<Note>\n\nBe brief.\n\n</Note>\n",
		"CTest.java": `class CTest {
	@Test
	void adds() {}

	void helper() {}
}
`,
	} {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, name)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	inRepo := func(sub string) string {
		rel, err := filepath.Rel(dir, sub)
		if err != nil {
			t.Fatal(err)
		}
		return filepath.ToSlash(rel)
	}
	yes, no := true, false
	for _, tt := range []struct {
		name string
		q    decide.Question
		want []string
	}{
		{"comments", decide.Question{View: "comment"}, []string{"a.go:3 Open", "a.go:6 shut", "b.ts:1 one", "d.py:2 ring"}},
		{"exported", decide.Question{View: "comment", Exported: &yes}, []string{"a.go:3 Open", "d.py:2 ring"}},
		{"not exported", decide.Question{View: "function", Exported: &no, Filter: paths.Filter{SkipPaths: []paths.Pattern{{Text: "lib"}}}}, []string{"a.go:7 shut", "a.go:11 plain", "b.ts:2 one", "b.ts:2 two"}},
		{"paths", decide.Question{View: "function", Filter: paths.Filter{Paths: []paths.Pattern{{Text: "lib"}}}}, []string{"f.go:3 top", "e.go:3 deep"}},
		{"skipped paths", decide.Question{View: "function", Filter: paths.Filter{Paths: []paths.Pattern{{Text: "lib"}}, SkipPaths: []paths.Pattern{{Text: "**/e.go"}}}}, []string{"f.go:3 top"}},
		{"tests", decide.Question{View: "test"}, []string{"CTest.java:2 CTest.adds", "a_test.go:7 TestOpen", "a_test.go:10 TestShut", "b.test.ts:3 adds", "b.test.ts:4 each %d", "test_d.py:1 test_ring"}},
		{"files", decide.Question{View: "file"}, []string{"a.go:1 a.go", "b.ts:1 b.ts", "d.py:1 d.py", "f.go:1 f.go", "e.go:1 e.go"}},
		{"sections", decide.Question{View: "section"}, []string{"skill.mdx:1 Skill", "use.md:1 use.md", "use.md:5 Install"}},
	} {
		langs := []vibekill.Language{markdown.New(), golang.New(), java.New(), python.New(), typescript.New()}
		cases, _, err := decide.Cases([]string{dir}, langs, []decide.Question{tt.q}, inRepo, nil)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, c := range cases {
			got = append(got, fmt.Sprintf("%s:%d %s", filepath.Base(c.Pos.File), c.Pos.Line, c.Name))
			if want, ok := map[string]string{
				"shut":     "// shut is not exported.\nfunc shut() int {\n\treturn 1 // One.\n}",
				"b.ts":     "// Two functions.\nconst one = () => 1, two = () => 2;\n",
				"ring":     "def ring():\n    \"\"\"Rings the bell.\"\"\"\n    bell()",
				"TestShut": "// TestShut has a comment.\nfunc TestShut(t *testing.T) {}",
				"Install":  "# Use\n\n## Install\n\nRun it.",
				"adds":     "// It has a comment.\n\tit(\"adds\", () => {})",
			}[c.Name]; ok && c.Text != want {
				t.Errorf("%s: text of %s is %q, want %q", tt.name, c.Name, c.Text, want)
			}
		}
		if !slices.Equal(got, tt.want) {
			t.Errorf("%s: got %q, want %q", tt.name, got, tt.want)
		}
	}

	// A request holds all questions about the same code, also of different views.
	questions := []decide.Question{{Name: "c", View: "comment"}, {Name: "f", View: "function"}, {Name: "private", View: "function", Exported: &no}}
	cases, _, err := decide.Cases([]string{filepath.Join(dir, "a.go")}, []vibekill.Language{golang.New()}, questions, inRepo, nil)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, r := range decide.Requests(cases) {
		asked := r[0].Name + ":"
		for _, c := range r {
			asked += " " + c.Question.Name
		}
		got = append(got, asked)
	}
	if want := []string{"Open: c f", "shut: c f private", "plain: f private"}; !slices.Equal(got, want) {
		t.Errorf("requests are %q, want %q", got, want)
	}
}
