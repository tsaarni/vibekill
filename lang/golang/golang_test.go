package golang_test

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/tsaarni/vibekill"
	"github.com/tsaarni/vibekill/check/api"
	"github.com/tsaarni/vibekill/check/comments"
	"github.com/tsaarni/vibekill/check/patterns"
	"github.com/tsaarni/vibekill/check/reuse"
	"github.com/tsaarni/vibekill/lang/golang"
)

func TestSyntaxErrorFailsParse(t *testing.T) {
	lang := golang.New()
	_, err := lang.Parse("broken.go", []byte("package p\nfunc F( {\n"), &vibekill.ParseContext{Data: map[string]any{}})
	if err == nil || !strings.Contains(err.Error(), "syntax error") {
		t.Fatalf("expected syntax error, got %v", err)
	}
}

// TestNewValue checks that a file with a value in a call of new is parsed, and
// that its calls keep their names.
func TestNewValue(t *testing.T) {
	src := "package p\n\nfunc f(q int) (*int, *[]int, *map[string]int) {\n\treturn new(round(q, 4)), new([]int), new(map[string]int)\n}\n"
	f, err := golang.New().Parse("p.go", []byte(src), &vibekill.ParseContext{Data: map[string]any{}})
	if err != nil {
		t.Fatal(err)
	}
	var calls []string
	for _, c := range f.Funcs[0].Calls {
		calls = append(calls, c.CalleeKey)
	}
	if len(calls) != 1 || !strings.HasSuffix(calls[0], "round") {
		t.Errorf("calls are %q, want only round", calls)
	}
}

// TestUsedExports checks that a name counts as an import until a local
// variable replaces it.
func TestUsedExports(t *testing.T) {
	src := `package p

import "path"

func f() string {
	path := path.Join("a", "b")
	return path.Clean()
}
`
	f, err := golang.New().Parse("p.go", []byte(src), &vibekill.ParseContext{Data: map[string]any{}})
	if err != nil {
		t.Fatal(err)
	}
	if len(f.UsedExports) != 1 || f.UsedExports[0].Name != "Join" {
		t.Errorf("UsedExports = %+v, want only path.Join", f.UsedExports)
	}
}

func runComments(t *testing.T, dir string, cfg comments.Config) []string {
	t.Helper()
	r, err := vibekill.Run([]string{dir}, []vibekill.Language{golang.New()}, commentChecks(cfg), nil)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, f := range r.Findings {
		out = append(out, strings.TrimPrefix(f.String(), dir+"/"))
	}
	return out
}

func TestCommentsBadGo(t *testing.T) {
	cfg := comments.Default()
	cfg.Missing.Complexity = 5
	cfg.Missing.ExportedLines = 1
	want := []string{
		`bad.go:1:1: file has no comment that says what it is about: add one at the top, with a blank line below it (comment/missing-on-file)`,
		`bad.go:1:1: package bad has no package comment: say what the package is for (comment/missing-on-package)`,
		`bad.go:9:2: comment repeats the code on the next line: delete it (comment/repeats-code)`,
		`bad.go:9:2: Dial has 7 comment lines for 9 code lines, max 2: comment only what the code cannot say (comment/too-many)`,
		`bad.go:11:2: comment repeats the code on the next line: delete it (comment/repeats-code)`,
		`bad.go:13:3: comment repeats the code on the next line: delete it (comment/repeats-code)`,
		`bad.go:21:2: comment repeats the code on the next line: delete it (comment/repeats-code)`,
		`bad.go:27:1: complicated has complexity 8 and 17 lines: add a doc comment that explains what is not obvious (comment/missing)`,
		`bad.go:45:6: exported type Server has no doc comment: say what it is for (comment/missing)`,
		`bad.go:49:1: doc comment repeats the names in the declaration: say what it is for (comment/repeats-code)`,
		`bad.go:54:1: doc comment of Serve should start with Serve (comment/wrong-name)`,
		`bad.go:65:1: exported Send has no doc comment: say what it does for the caller (comment/missing)`,
		`bad.go:70:2: narrated has 7 comment lines for 7 code lines, max 2: comment only what the code cannot say (comment/too-many)`,
		`bad.go:74:2: comment repeats the code on the next line: delete it (comment/repeats-code)`,
		`bad.go:86:1: comment draws a separator line: let the code structure show the sections (comment/divider)`,
		`bad.go:88:1: comment draws a separator line: let the code structure show the sections (comment/divider)`,
		`bad.go:92:1: comment draws a separator line: let the code structure show the sections (comment/divider)`,
		`bad.go:94:1: comment draws a separator line: let the code structure show the sections (comment/divider)`,
		`bad.go:96:1: comment draws a separator line: let the code structure show the sections (comment/divider)`,
		`bad.go:111:1: comment draws a separator line: let the code structure show the sections (comment/divider)`,
		`bad.go:115:2: diagram has 5 comment lines for 0 code lines, max 2: comment only what the code cannot say (comment/too-many)`,
		`bad.go:122:1: comment draws a separator line: let the code structure show the sections (comment/divider)`,
	}
	got := runComments(t, "testdata/comments/bad", cfg)
	if !slices.Equal(got, want) {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestCommentsGoodGo(t *testing.T) {
	cfg := comments.Default()
	cfg.Missing.Complexity = 5
	if got := runComments(t, "testdata/comments/good", cfg); len(got) > 0 {
		t.Errorf("unexpected findings:\n%s", strings.Join(got, "\n"))
	}
}

func TestPatternsGo(t *testing.T) {
	r, err := vibekill.Run([]string{"testdata/patterns"}, []vibekill.Language{golang.New()}, patterns.Checks(patterns.Default()), nil)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, f := range r.Findings {
		got = append(got, strings.TrimPrefix(f.String(), "testdata/patterns/"))
	}
	want := []string{
		`p/p.go:11:13: getter GetName only returns a field: name it Name (pattern/getter)`,
		`p/p.go:15:6: Open only passes its parameters on to another function: call that one directly (pattern/pass-through)`,
		`p/p.go:23:6: helper is short and called from one place only: inline it (pattern/single-use-func)`,
		`p/p.go:31:6: interface Store has one implementation in the package, store: use the type unless callers need to swap it (pattern/one-impl-interface)`,
		`p/p.go:48:6: newT only returns a literal: write the literal where it is used (pattern/literal-constructor)`,
		`p/p.go:58:2: error is both logged and passed on: pass it on, and log it only where it is handled (error/log-and-return)`,
		`p/p.go:66:2: error is discarded with _ = err: handle it or return it (error/blank-err)`,
		`p/p.go:67:9: error message starts with "failed to": say only what was being done, such as "open config" (error/failed-to)`,
		`p/p.go:71:17: panic is recovered: return an error instead, unless this is a crash boundary (error/recover)`,
		`p/p.go:72:31: linter is silenced by //nolint:ineffassign: fix what it reports (bypass/nolint)`,
		`p/p_test.go:6:2: test is skipped: fix it or delete it (bypass/skip-test)`,
		`utils/utils.go:1:1: package name utils says nothing about its contents: move each part to the package it belongs to (pattern/util-package)`,
	}
	if !slices.Equal(got, want) {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if r.Funcs != 21 {
		t.Errorf("got %d functions, want 21", r.Funcs)
	}
}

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
	r, err := vibekill.Run([]string{dir}, []vibekill.Language{golang.New()}, reuse.Checks(reuse.Default()), nil)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, f := range r.Findings {
		got = append(got, fmt.Sprintf("%d: %s (%s)", f.Pos.Line, f.Msg, f.Check))
	}
	want := []string{
		"257: load looks like reload at " + filepath.Base(dir) + "/api.go:264 (0.86, both call ext.Check, ext.Close, ext.Open, ext.Parse): reuse it if it does the same (reuse/similar-func)",
		"265: code in reload looks like load at " + filepath.Base(dir) + "/api.go:257 (1.00, both call ext.Check, ext.Close, ext.Open, ext.Parse): reuse it if it does the same (reuse/similar-func)",
		"273: direct call to http.Error, which the repository calls through writeErr (5 against 1 direct): use writeErr unless this case differs (reuse/wrapper-bypass)",
		"284: code in process looks like load at " + filepath.Base(dir) + "/api.go:257 (1.00, both call ext.Check, ext.Close, ext.Open, ext.Parse): reuse it if it does the same (reuse/similar-func)",
	}
	if !slices.Equal(got, want) {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// TestReuseAcrossPackagesGo checks that a wrapper is suggested to another
// package only if it is exported.
func TestReuseAcrossPackagesGo(t *testing.T) {
	var apiSrc strings.Builder
	apiSrc.WriteString("package api\n\nimport (\n\t\"example.com/ext\"\n\t\"net/http\"\n\t\"os\"\n)\n\n")
	for i := range 60 {
		fmt.Fprintf(&apiSrc, "func filler%d(w http.ResponseWriter) {\n\text.F%d()\n", i, i)
		if i < 5 {
			apiSrc.WriteString("\tWriteErr(w, nil)\n\twriteFile(nil)\n")
		}
		apiSrc.WriteString("}\n\n")
	}
	apiSrc.WriteString(`func WriteErr(w http.ResponseWriter, err error) {
	http.Error(w, err.Error(), 500)
}

func writeFile(b []byte) {
	os.WriteFile("x", b, 0)
}
`)
	files := map[string]string{
		"go.mod":     "module example.com/m\n",
		"api/api.go": apiSrc.String(),
		"cli/cli.go": `package cli

import (
	"net/http"
	"os"
)

func handle(w http.ResponseWriter) {
	http.Error(w, "bad", 400)
	os.WriteFile("y", nil, 0)
}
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
	r, err := vibekill.Run([]string{dir}, []vibekill.Language{golang.New()}, reuse.Checks(reuse.Default()), nil)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, f := range r.Findings {
		got = append(got, fmt.Sprintf("%s:%d: %s (%s)", filepath.Base(f.Pos.File), f.Pos.Line, f.Msg, f.Check))
	}
	want := []string{
		"cli.go:9: direct call to http.Error, which the repository calls through api.WriteErr (5 against 1 direct): use api.WriteErr unless this case differs (reuse/wrapper-bypass)",
	}
	if !slices.Equal(got, want) {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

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
		cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null")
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
		"net/net.go:5:6: Dial is new API that no other package uses: unexport it unless it is meant as API (api/new)",
		"net/net.go:9:6: Flow is new API that no other package uses: unexport it unless it is meant as API (api/new)",
		"net/new.go:3:5: Moved is new API that no other package uses: unexport it unless it is meant as API (api/new)",
	}
	if !slices.Equal(got, want) {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestCommentLengthInCode(t *testing.T) {
	long := strings.Repeat("word ", 30)
	src := "// Package p does a thing.\npackage p\n\n" +
		"// F " + long + "\nfunc F() {\n\t// " + long + "\n\tprintln()\n\t// " + long + "\n\tprintln()\n}\n\n" +
		"// T " + long + "\ntype T struct {\n\t// " + long + "\n\tA int\n}\n\n" +
		"func G() {\n\t// " + long + "\n\tprintln()\n}\n"
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "p.go"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	r, err := vibekill.Run([]string{dir}, []vibekill.Language{golang.New()}, commentChecks(comments.Default()), nil)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, f := range r.Findings {
		if f.Check == "comment/too-long" {
			got = append(got, filepath.Base(f.Pos.String()))
		}
	}
	want := []string{"p.go:6:2", "p.go:8:2", "p.go:19:2"}
	if !slices.Equal(got, want) {
		t.Fatalf("comment/too-long findings = %v, want the comments in F and G but not docs or fields %v", got, want)
	}
}

func TestFileDoc(t *testing.T) {
	dir := t.TempDir()
	for name, src := range map[string]string{
		"doc.go":     "// Package p does a thing.\npackage p\n",
		"header.go":  "// Copyright 2026 Someone.\n\n// The parts of p that talk to the network.\n\npackage p\n\nfunc A() {}\n",
		"license.go": "// Copyright 2026 Someone.\n\npackage p\n\nfunc B() {}\n",
		"funcdoc.go": "package p\n\n// C does the thing that p is about.\nfunc C() {}\n",
		"onetype.go": "package p\n\n// T holds the state of a run of p.\ntype T struct{}\n\nfunc (T) M() {}\n",
		"build.go":   "//go:build linux\n\npackage p\n\nfunc D() {}\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	r, err := vibekill.Run([]string{dir}, []vibekill.Language{golang.New()}, commentChecks(comments.Default()), nil)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, f := range r.Findings {
		if f.Check == "comment/missing-on-file" {
			got = append(got, filepath.Base(f.Pos.File))
		}
	}
	slices.Sort(got)
	if want := []string{"build.go", "funcdoc.go", "license.go"}; !slices.Equal(got, want) {
		t.Errorf("comment/missing-on-file in %v, want %v", got, want)
	}
}

func TestCopiedBlock(t *testing.T) {
	src := `package p

import (
	"errors"
	"strings"
)

func A(in []string) (string, error) {
	start := 1
	var out []string
	for _, s := range in {
		if s == "" {
			return "", errors.New("empty")
		}
		if strings.HasPrefix(s, "#") {
			continue
		}
		out = append(out, strings.TrimSpace(s))
	}
	return strings.Join(out, ","), nil
}

func B(lines []string, n int) (string, error) {
	var kept []string
	for _, l := range lines {
		if l == "" {
			return "", errors.New("no line")
		}
		if strings.HasPrefix(l, "#") {
			continue
		}
		kept = append(kept, strings.TrimSpace(l))
	}
	return strings.Join(kept, ","), nil
}

func C() map[string]int {
	return map[string]int{"a": 1, "b": 2, "c": 3, "d": 4, "e": 5, "f": 6, "g": 7, "h": 8, "i": 9, "j": 10}
}
`
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "p.go"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	r, err := vibekill.Run([]string{dir}, []vibekill.Language{golang.New()}, reuse.Checks(reuse.Default()), nil)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, f := range r.Findings {
		if f.Check == "reuse/copied-block" {
			got = append(got, f.Decl+":"+fmt.Sprint(f.Pos.Line))
		}
	}
	if want := []string{"A:10", "B:24"}; !slices.Equal(got, want) {
		t.Errorf("reuse/copied-block = %v, want %v", got, want)
	}
}

func TestLongCondition(t *testing.T) {
	src := `package p

func F(a, b, c, d, e bool) int {
	if a && (b || c) && d && e {
		return 1
	}
	if a && b && c && d {
		return 2
	}
	return 0
}

func G(a, b, c, d, e bool) bool {
	return a && b && (c || d) && e
}
`
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "p.go"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	r, err := vibekill.Run([]string{dir}, []vibekill.Language{golang.New()}, patterns.Checks(patterns.Default()), nil)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, f := range r.Findings {
		if f.Check == "pattern/long-condition" {
			got = append(got, fmt.Sprint(f.Pos.Line))
		}
	}
	if want := []string{"4"}; !slices.Equal(got, want) {
		t.Errorf("pattern/long-condition on lines %v, want %v: five terms in an if, not four, not returned", got, want)
	}
}

// TestImportLibrary checks that each import gets its module from go.mod: the
// longest required module that contains it, the own module, std for the
// standard library, or the import path itself.
func TestImportLibrary(t *testing.T) {
	dir := t.TempDir()
	gomod := "module example.com/app // the app\n\ngo 1.23\n\nrequire github.com/a/b v1.0.0\n\nrequire (\n\t\"github.com/a/b/c\" v1.0.0 // indirect\n)\n"
	src := "package p\n\nimport (\n\t\"fmt\"\n\t\"github.com/a/b/x\"\n\t\"github.com/a/b/c/d\"\n\t\"example.com/app/internal\"\n\t\"github.com/other/z\"\n)\n"
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte(gomod), 0o644); err != nil {
		t.Fatal(err)
	}
	f, err := golang.New().Parse(filepath.Join(dir, "p.go"), []byte(src), &vibekill.ParseContext{Data: map[string]any{}})
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, im := range f.Imports {
		got = append(got, im.Library)
	}
	want := []string{"std", "github.com/a/b", "github.com/a/b/c", "example.com/app", "github.com/other/z"}
	if !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

// TestFieldComments checks which comments belong to a field, and which fields
// are exported.
func TestFieldComments(t *testing.T) {
	src := `package p

type T struct {
	// above
	Addr string // after
	a, b int    // shared

	// detached

	*net.Conn
	list[net.Conn]
	plain int
}

// about the type
type U struct{ x int } // also about the type

type v struct {
	Name string // private type
}
`
	f, err := golang.New().Parse("p/a.go", []byte(src), &vibekill.ParseContext{Data: map[string]any{}})
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, typ := range f.Types {
		for _, field := range typ.Fields {
			line := fmt.Sprint(field.Name, " ", field.Exported)
			for _, cg := range field.Comments {
				line += " " + cg.Text
			}
			got = append(got, line)
		}
	}
	want := []string{"Addr true above after", "a false shared", "b false shared", "net.Conn true", "list[net.Conn] false", "plain false", "x false", "Name false private type"}
	if !slices.Equal(got, want) {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestGenerated(t *testing.T) {
	for src, want := range map[string]bool{
		"// Code generated by protoc. DO NOT EDIT.\npackage p\n":                  true,
		"/* @generated */\npackage p\n":                                           true,
		"/**\n * @generated by protoc\n */\npackage p\n":                          true,
		"// Normal comment\npackage p\n":                                          false,
		"package p\n// Code generated by protoc. DO NOT EDIT.\nfunc F() {}\n":     false,
		"# Generated by the protocol buffer compiler.  DO NOT EDIT!\npackage p\n": false,
	} {
		if got := golang.New().Generated([]byte(src)); got != want {
			t.Errorf("Generated(%q) = %v, want %v", src, got, want)
		}
	}
}

func TestDirectivesGo(t *testing.T) {
	for comment, want := range map[string]bool{
		"//go:noinline":                    true,
		"//revive:disable":                 true,
		"//nolint":                         true,
		"// nolint:revive":                 true,
		"//lint:ignore U1000 reason":       true,
		"//export name":                    true,
		"// +optional":                     true,
		"// +kubebuilder:validation:Min=1": true,
		"// #nosec G101":                   true,
		"// note: this is text":            false,
		"//http://example.com":             false,
		"// +----+":                        false,
		"// + 1 for the header":            false,
	} {
		f, err := golang.New().Parse("a.go", []byte("package p\n\n"+comment+"\nvar x int\n"), &vibekill.ParseContext{Data: map[string]any{}})
		if err != nil {
			t.Fatal(err)
		}
		if got := f.Comments[0].List[0].IsDirective; got != want {
			t.Errorf("%s: directive %v, want %v", comment, got, want)
		}
	}
}

// commentChecks returns the comment checks without comment/in-function, which
// replaces the findings of the others inside functions.
func commentChecks(cfg comments.Config) []vibekill.Check {
	return slices.DeleteFunc(comments.Checks(cfg), func(c vibekill.Check) bool { return c.Name == "comment/in-function" })
}
