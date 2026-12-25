package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"

	"github.com/tsaarni/vibekill"
)

func TestSelectLangsAliases(t *testing.T) {
	for in, want := range map[string]string{
		"go":         "Go",
		"golang":     "Go",
		"ts":         "TypeScript",
		"tsx":        "TypeScript",
		"js":         "TypeScript",
		"javascript": "TypeScript",
		"TypeScript": "TypeScript",
		"java":       "Java",
		"py":         "Python",
		"Java":       "Java",
	} {
		got, err := selectLangs(allLangs(), in)
		if err != nil {
			t.Fatalf("selectLangs(%q): %v", in, err)
		}
		if len(got) != 1 || got[0].Name() != want {
			t.Errorf("selectLangs(%q) = %v, want [%s]", in, got, want)
		}
	}
	if _, err := selectLangs(allLangs(), "rust"); err == nil {
		t.Fatal("expected error for unknown language")
	}
}

// TestLetterCase checks that a change is also found if the user typed the
// current directory or an argument in other letter case than on disk.
func TestLetterCase(t *testing.T) {
	root := filepath.Join(t.TempDir(), "Repo")
	if err := os.MkdirAll(filepath.Join(root, "Lib"), 0o755); err != nil {
		t.Fatal(err)
	}
	typed := filepath.Join(filepath.Dir(root), "repo")
	if _, err := os.Stat(typed); err != nil {
		t.Skip("this file system tells upper and lower case apart")
	}
	file := filepath.Join(root, "Lib", "a.py")
	for _, args := range [][]string{{"init", "-q"}, {"add", "."}, {"commit", "-q", "--allow-empty", "-m", "a"}} {
		args = append([]string{"-C", root, "-c", "user.name=a", "-c", "user.email=a@example.com"}, args...)
		if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	if err := os.WriteFile(file, []byte("# ---- A ----\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	old, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(old) })
	if err := os.Chdir(typed); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PWD", typed)
	useWorkDirOnDisk()
	for _, args := range [][]string{nil, {"lib"}, {"./LIB/A.py"}, {filepath.Join(typed, "lib")}} {
		s, err := newScope(nil, "", selection{}, args)
		if err != nil {
			t.Fatal(err)
		}
		changed, err := vibekill.ChangedSince("HEAD")
		if err != nil {
			t.Fatal(err)
		}
		r, err := s.run(changed)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.ContainsFunc(r.Findings, func(f vibekill.Finding) bool {
			return f.Check == "comment/adds-nothing" && inRepo(f.Pos.File, s.root) == "Lib/a.py"
		}) {
			t.Errorf("check -diff %v found %v, want comment/adds-nothing in Lib/a.py", args, r.Findings)
		}
	}
}
