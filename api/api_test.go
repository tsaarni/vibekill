package api_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/tsaarni/vibekill"
	"github.com/tsaarni/vibekill/api"
	"github.com/tsaarni/vibekill/lang/golang"
)

func TestAPINewGo(t *testing.T) {
	dir := t.TempDir()
	write := func(name, src string) {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	git := func(args ...string) {
		cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@t"}, args...)...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
		}
	}
	write("go.mod", "module m\n")
	write("net/net.go", "package net\n\nfunc Old() {}\n\nfunc dial() {}\n")
	write("lib/lib.go", "package lib\n\nfunc Old() {}\n")
	write("lib/lib_test.go", "package lib_test\n\nimport (\n\t\"testing\"\n\n\t\"m/lib\"\n)\n\nfunc TestOld(t *testing.T) { lib.Old() }\n")
	write("main.go", "package main\n\nimport \"m/net\"\n\nfunc main() { net.Old() }\n")
	git("init", "-q")
	git("add", "-A")
	git("commit", "-qm", "base")

	write("net/net.go", `package net

func Old() {}

func Dial() {} // was dial, now exported but used only here

func Used() {}

type Flow struct{}

const Max = 1

func (Flow) Method() {} // methods are left out

func helper() { Dial() }
`)
	write("net/new.go", "package net\n\nvar Moved = 1\n")
	write("lib/lib.go", "package lib\n\nfunc Old() {}\n\nfunc API() {}\n")
	write("main.go", "package main\n\nimport \"m/net\"\n\nfunc main() { net.Old(); net.Used(); _ = net.Max }\n")

	wd, _ := os.Getwd()
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(wd)
	changed, err := vibekill.ChangedSince("HEAD")
	if err != nil {
		t.Fatal(err)
	}
	r, err := vibekill.Run([]string{"."}, []vibekill.Language{golang.New()}, api.Checks(), changed)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, f := range r.Findings {
		got = append(got, f.String())
	}
	want := []string{
		"net/net.go:5:6: Dial is new API that no other package uses: unexport it unless it is meant as API (api-new)",
		"net/net.go:9:6: Flow is new API that no other package uses: unexport it unless it is meant as API (api-new)",
		"net/new.go:3:5: Moved is new API that no other package uses: unexport it unless it is meant as API (api-new)",
	}
	if !slices.Equal(got, want) {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}
