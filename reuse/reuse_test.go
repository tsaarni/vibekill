package reuse_test

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/tsaarni/vibekill"
	"github.com/tsaarni/vibekill/lang/golang"
	"github.com/tsaarni/vibekill/reuse"
)

func TestReuseGo(t *testing.T) {
	var b strings.Builder
	b.WriteString("package api\n\nimport (\n\t\"example.com/ext\"\n\t\"net/http\"\n)\n\n")
	for i := range 60 {
		fmt.Fprintf(&b, "func filler%d(w http.ResponseWriter) {\n\text.F%d()\n", i, i)
		if i < 5 {
			b.WriteString("\twriteErr(w, nil)\n")
		}
		b.WriteString("}\n\n")
	}
	b.WriteString(`func writeErr(w http.ResponseWriter, err error) {
	http.Error(w, err.Error(), 500)
}

func load() {
	ext.Open()
	ext.Parse()
	ext.Check()
	ext.Close()
}

func reload() {
	ext.Open()
	ext.Parse()
	ext.Check()
	ext.Close()
	ext.Notify()
}

func handle(w http.ResponseWriter) {
	http.Error(w, "bad", 400)
}

func process(on bool) {
	ext.A1()
	ext.A2()
	ext.A3()
	ext.A4()
	ext.A5()
	ext.A6()
	if on {
		ext.Open()
		ext.Parse()
		ext.Check()
		ext.Close()
	}
}
`)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "api.go"), []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	r, err := vibekill.Run([]string{dir}, []vibekill.Language{golang.New()}, reuse.Checks(), nil)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, f := range r.Findings {
		got = append(got, fmt.Sprintf("%d: %s (%s)", f.Pos.Line, f.Msg, f.Check))
	}
	want := []string{
		"257: load looks like reload at " + filepath.Base(dir) + "/api.go:264 (0.86, both call ext.Check, ext.Close, ext.Open, ext.Parse): reuse it if it does the same (similar-func)",
		"265: code in reload looks like load at " + filepath.Base(dir) + "/api.go:257 (1.00, both call ext.Check, ext.Close, ext.Open, ext.Parse): reuse it if it does the same (similar-func)",
		"273: direct call to http.Error, which the repository calls through writeErr (5 against 1 direct): use writeErr unless this case differs (wrapper-bypass)",
		"284: code in process looks like load at " + filepath.Base(dir) + "/api.go:257 (1.00, both call ext.Check, ext.Close, ext.Open, ext.Parse): reuse it if it does the same (similar-func)",
	}
	if !slices.Equal(got, want) {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestReuseAcrossPackagesGo(t *testing.T) {
	var api strings.Builder
	api.WriteString("package api\n\nimport (\n\t\"example.com/ext\"\n\t\"net/http\"\n\t\"os\"\n)\n\n")
	for i := range 60 {
		fmt.Fprintf(&api, "func filler%d(w http.ResponseWriter) {\n\text.F%d()\n", i, i)
		if i < 5 {
			api.WriteString("\tWriteErr(w, nil)\n\twriteFile(nil)\n")
		}
		api.WriteString("}\n\n")
	}
	api.WriteString(`func WriteErr(w http.ResponseWriter, err error) {
	http.Error(w, err.Error(), 500)
}

func writeFile(b []byte) {
	os.WriteFile("x", b, 0)
}

func Load() {
	ext.Open()
	ext.Parse()
	ext.Check()
}
`)
	files := map[string]string{
		"go.mod":     "module example.com/m\n",
		"api/api.go": api.String(),
		"cli/cli.go": `package cli

import (
	"cmp"
	"net/http"
	"os"
	"slices"

	"example.com/m/api"
)

func handle(w http.ResponseWriter) {
	http.Error(w, "bad", 400)
	os.WriteFile("y", nil, 0)
}

func reload() {
	api.Load()
}

func up(x []int)   { slices.SortFunc(x, func(a, b int) int { return cmp.Or(cmp.Compare(a, b)) }) }
func down(x []int) { slices.SortFunc(x, func(a, b int) int { return cmp.Or(cmp.Compare(b, a)) }) }
`,
	}
	dir := t.TempDir()
	for name, src := range files {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	r, err := vibekill.Run([]string{dir}, []vibekill.Language{golang.New()}, reuse.Checks(), nil)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, f := range r.Findings {
		got = append(got, fmt.Sprintf("%s:%d: %s (%s)", filepath.Base(f.Pos.File), f.Pos.Line, f.Msg, f.Check))
	}
	want := []string{
		"cli.go:13: direct call to http.Error, which the repository calls through api.WriteErr (5 against 1 direct): use api.WriteErr unless this case differs (wrapper-bypass)",
	}
	if !slices.Equal(got, want) {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}
