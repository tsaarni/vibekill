package doc_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/tsaarni/vibekill"
	"github.com/tsaarni/vibekill/check/doc"
	"github.com/tsaarni/vibekill/lang/markdown"
)

func write(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for name, text := range files {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func check(t *testing.T, root, dir string, changed *vibekill.Changed) []string {
	t.Helper()
	r, err := vibekill.Run([]string{filepath.Join(root, dir)}, []vibekill.Language{markdown.New()}, doc.Checks(root), changed)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, f := range r.Findings {
		out = append(out, filepath.Base(f.Pos.File)+": "+f.Msg)
	}
	return out
}

func repo(t *testing.T) string {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return root
}

func TestBrokenLinks(t *testing.T) {
	root := repo(t)
	write(t, root, map[string]string{
		"README.md":        "# Start here\n",
		"site/page.mdx":    "# Page\n",
		"docs/Setup.md":    "# Set up\n",
		"docs/img/a.png":   "",
		"docs/gen.md":      "<!-- DO NOT EDIT -->\n# API\n",
		"docs/use/main.go": "package main\n",
		"docs/use/a.md": `# Use
[ok](../Setup.md#set-up) [ok](../../README.md#start-here) [ok](/docs/img) [ok](#use) [ok](main.go#L1)
[ok](../../site/page.mdx#unknown) [ok](../gen.md#api) [ok](#)
[missing](gone.md) [case](../setup.md) [ending](../Setup#set-up) [ending](/docs/Setup/) [case](/Docs/IMG/a.png)
[heading](../Setup.md#price) [heading](#price) [heading](../gen.md#price)
[empty]() [outside](../../../other/x.md)
`,
	})
	want := []string{
		"a.md: gone.md does not exist: fix the link or remove it",
		"a.md: ../setup.md does not exist: did you mean ../Setup.md?",
		"a.md: ../Setup does not exist: did you mean ../Setup.md?",
		"a.md: /docs/Setup/ does not exist: did you mean /docs/Setup.md?",
		"a.md: /Docs/IMG/a.png does not exist: did you mean /docs/img/a.png?",
		"a.md: ../Setup.md has no heading for #price: fix the link",
		"a.md: this file has no heading for #price: fix the link",
		"a.md: ../gen.md has no heading for #price: fix the link",
		"a.md: link has no target: add one or remove the link",
		"a.md: ../../../other/x.md is outside the repository: link to a file in it, or to a web address",
	}
	// The files that the links point to are the same if they are not checked.
	for _, dir := range []string{".", "docs/use"} {
		if got := check(t, root, dir, nil); !slices.Equal(got, want) {
			t.Errorf("in %s: got\n%s\nwant\n%s", dir, strings.Join(got, "\n"), strings.Join(want, "\n"))
		}
	}
}

// TestLinksToRemovedFiles checks that a change shows the links that it breaks
// by moving a file, but not those that were broken before.
func TestLinksToRemovedFiles(t *testing.T) {
	root := repo(t)
	git := func(args ...string) {
		t.Helper()
		args = append([]string{"-C", root, "-c", "user.name=a", "-c", "user.email=a@example.com"}, args...)
		if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	write(t, root, map[string]string{
		"a.md":       "[old](lib/old.md) [dir](lib) [before](never.md)\n\n[more](b.md)\n",
		"b.md":       "[never](never.md)\n",
		"lib/old.md": "# A file with some text\n\nIt is moved.\n",
	})
	git("init", "-q")
	git("add", ".")
	git("commit", "-qm", "a")
	git("mv", "lib/old.md", "new.md")
	_ = os.Remove(filepath.Join(root, "lib"))
	write(t, root, map[string]string{"c.md": "[c](never.md)\n"})
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(root); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(wd) })
	changed, err := vibekill.ChangedSince("HEAD")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"a.md: lib/old.md does not exist: fix the link or remove it",
		"a.md: lib does not exist: fix the link or remove it",
		"c.md: never.md does not exist: fix the link or remove it",
	}
	if got := check(t, root, ".", changed); !slices.Equal(got, want) {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}
