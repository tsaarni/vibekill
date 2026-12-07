package api_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/tsaarni/vibekill"
	"github.com/tsaarni/vibekill/check/api"
)

// synthLang parses tiny line-based directives ("mod", "export", "import", "use")
// into IR so check/api tests stay completely independent of language adapters.
type synthLang struct{}

func (synthLang) Name() string                { return "synth" }
func (synthLang) Aliases() []string           { return nil }
func (synthLang) MatchFile(path string) bool  { return strings.HasSuffix(path, ".syn") }
func (synthLang) SkipDir(string) bool         { return false }
func (synthLang) Caps() vibekill.Capabilities { return vibekill.Capabilities{} }
func (synthLang) Parse(path string, src []byte, _ *vibekill.ParseContext) (*vibekill.File, error) {
	f := &vibekill.File{Path: path}
	for i, line := range strings.Split(string(src), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		sp := vibekill.Span{
			Start: vibekill.Pos{File: path, Line: i + 1, Column: 1},
			End:   vibekill.Pos{File: path, Line: i + 1, Column: len(line) + 1},
		}
		switch fields[0] {
		case "mod":
			f.ModulePath = fields[1]
		case "export":
			f.Exports = append(f.Exports, vibekill.Export{Name: fields[1], Kind: "func", Span: sp})
		case "import":
			f.Imports = append(f.Imports, vibekill.Import{ModulePath: fields[1], Span: sp})
		case "use":
			f.UsedExports = append(f.UsedExports, vibekill.ExportRef{ModulePath: fields[1], Name: fields[2], Span: sp})
		}
	}
	return f, nil
}

func TestAPINewIR(t *testing.T) {
	dir := t.TempDir()
	write := func(name, src string) {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	git := func(args ...string) {
		cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@t"}, args...)...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}

	write("lib/lib.syn", "mod m/lib\nexport Old\n")
	write("app/app.syn", "mod m/app\nimport m/lib\nuse m/lib Old\n")
	git("init", "-q")
	git("add", "-A")
	git("commit", "-qm", "base")

	write("lib/lib.syn", "mod m/lib\nexport Old\nexport UsedNew\nexport UnusedNew\n")
	write("app/app.syn", "mod m/app\nimport m/lib\nuse m/lib Old\nuse m/lib UsedNew\n")

	wd, _ := os.Getwd()
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(wd)

	changed, err := vibekill.ChangedSince("HEAD")
	if err != nil {
		t.Fatal(err)
	}
	r, err := vibekill.Run([]string{"."}, []vibekill.Language{synthLang{}}, api.Checks(), changed)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, f := range r.Findings {
		got = append(got, f.String())
	}
	want := []string{
		"lib/lib.syn:4:1: UnusedNew is new API that no other package uses: unexport it unless it is meant as API (api-new)",
	}
	if !slices.Equal(got, want) {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}
