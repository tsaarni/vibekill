package size_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/tsaarni/vibekill"
	"github.com/tsaarni/vibekill/check/size"
	"github.com/tsaarni/vibekill/lang/golang"
)

func TestSizeDiff(t *testing.T) {
	dir := t.TempDir()
	wd, _ := os.Getwd()
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(wd)
	write := func(name, src string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	git := func(args ...string) {
		cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@t"}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
		}
	}
	methods := func(n int) string {
		var b strings.Builder
		b.WriteString("package p\n\ntype T struct{ n int }\n")
		for i := range n {
			b.WriteString("\nfunc (t T) M" + string(rune('a'+i)) + "() int {\n\treturn t.n\n}\n")
		}
		return b.String()
	}
	write("go.mod", "module example.com/p\n")
	write("grows.go", methods(3))
	write("shrinks.go", "package p\n\n"+strings.Repeat("var _ = 1\n", 30))
	git("init", "-q")
	git("add", "-A")
	git("commit", "-qm", "base")

	write("grows.go", methods(4))
	write("shrinks.go", "package p\n\n"+strings.Repeat("var _ = 1\n", 25))

	changed, err := vibekill.ChangedSince("HEAD")
	if err != nil {
		t.Fatal(err)
	}
	cfg := size.Config{File: size.FileConfig{Lines: 10}, Type: size.TypeConfig{Methods: 2}}
	r, err := vibekill.Run([]string{"."}, []vibekill.Language{golang.New()}, size.Checks(cfg), changed)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, f := range r.Findings {
		got = append(got, f.Msg)
	}
	want := []string{
		"grows.go has 19 lines, 4 more than before (limit 10): split it before adding more",
		"T has 4 methods, 1 more than before (limit 2): move a group of them to its own type",
	}
	if !slices.Equal(got, want) {
		t.Errorf("got:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestBigTypeThemes(t *testing.T) {
	dir := t.TempDir()
	src := `package p

type Session struct {
	steerNote string
	name      string
}

func (s *Session) SteerPrompt()   {}
func (s *Session) steerQueued()   {}
func (s *Session) setSteerNote()  {}
func (s *Session) canSteerNow()   {}
func (s *Session) Rename()        {}
func (s *Session) handleRequest() {}
`
	if err := os.WriteFile(filepath.Join(dir, "s.go"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg := size.Config{File: size.FileConfig{Lines: 1000}, Type: size.TypeConfig{Methods: 5}}
	r, err := vibekill.Run([]string{dir}, []vibekill.Language{golang.New()}, size.Checks(cfg), nil)
	if err != nil {
		t.Fatal(err)
	}
	want := "Session has 6 methods (limit 5): move a group such as steer (4 methods, 1 field) to its own type"
	if len(r.Findings) != 1 || r.Findings[0].Msg != want {
		t.Errorf("got %v, want %q", r.Findings, want)
	}
}
