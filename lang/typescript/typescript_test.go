package typescript_test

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
	"github.com/tsaarni/vibekill/lang/typescript"
)

func writeFiles(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for name, src := range files {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func gitIn(t *testing.T, dir string) func(args ...string) {
	return func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@t"}, args...)...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
		}
	}
}

func chdir(t *testing.T, dir string) {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chdir(wd) })
}

func TestReuseTS(t *testing.T) {
	var b strings.Builder
	b.WriteString("import * as ext from 'ext-lib';\nimport * as http from 'http-lib';\n\n")
	for i := range 60 {
		fmt.Fprintf(&b, "export function filler%d(): void {\n\text.f%d();\n", i, i)
		if i < 5 {
			b.WriteString("\tsendErr('boom');\n")
		}
		b.WriteString("}\n\n")
	}
	b.WriteString(`export function sendErr(msg: string): void {
	http.writeError(500, msg);
}

export function load(): void {
	ext.open();
	ext.parse();
	ext.check();
	ext.close();
}

export function reload(): void {
	ext.open();
	ext.parse();
	ext.check();
	ext.close();
	ext.notify();
}

export function handle(): void {
	http.writeError(400, "bad");
}
`)
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{"api.ts": b.String()})

	r, err := vibekill.Run([]string{dir}, []vibekill.Language{typescript.New()}, reuse.Checks(reuse.Default()), nil)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, f := range r.Findings {
		got = append(got, fmt.Sprintf("%s: %s", f.Check, f.Msg))
	}
	hasSimilar := false
	hasWrapper := false
	for _, line := range got {
		if strings.HasPrefix(line, "reuse/similar-func: load looks like reload") {
			hasSimilar = true
		}
		if strings.HasPrefix(line, "reuse/wrapper-bypass: direct call to http-lib.writeError") {
			hasWrapper = true
		}
	}
	if !hasSimilar || !hasWrapper {
		t.Fatalf("expected reuse/similar-func and reuse/wrapper-bypass findings, got:\n%s", strings.Join(got, "\n"))
	}
}

func TestCopiedFuncTS(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{
		"a/dock.ts": `export function onKey(e: KeyboardEvent): boolean {
	return isEditable(e.target);
}

function isEditable(target: EventTarget | null): boolean {
	return target instanceof HTMLElement && (target.isContentEditable || /^(INPUT|TEXTAREA)$/.test(target.tagName));
}

function formatPayload(value: unknown): string {
	if (typeof value === "string") return value;
	return JSON.stringify(value, null, 2);
}
`,
		"b/timeline.ts": `export function onScroll(e: KeyboardEvent): boolean {
	return editable(e.target) || formatPayload(e.key) === "";
}

// Same body as isEditable, other names.
function editable(el: EventTarget | null): boolean {
	return el instanceof HTMLElement && (el.isContentEditable || /^(INPUT|TEXTAREA)$/.test(el.tagName));
}

function formatPayload(value: unknown): string {
	return typeof value === "string" ? value : JSON.stringify(value, null, 2);
}

export class A {
	run(x: number): number { return x + 1 + 2 + 3 + 4 + 5 + 6 + 7; }
}

export class B {
	run(y: number): number { return y + 1 + 2 + 3 + 4 + 5 + 6 + 8; }
}
`,
	})

	checks := append(patterns.Checks(patterns.Default()), reuse.Checks(reuse.Default())...)
	r, err := vibekill.Run([]string{dir}, []vibekill.Language{typescript.New()}, checks, nil)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, f := range r.Findings {
		if f.Check == "reuse/copied-func" || f.Check == "pattern/single-use-func" {
			got = append(got, fmt.Sprintf("%s:%d: %s: %s", filepath.Base(f.Pos.File), f.Pos.Line, f.Check, f.Msg))
		}
	}
	want := []string{
		"dock.ts:5: reuse/copied-func: isEditable is a copy of editable at b/timeline.ts:6: keep one and call it",
		"dock.ts:9: reuse/copied-func: formatPayload nearly copies formatPayload at b/timeline.ts:10 (0.85): keep one, or name what differs",
		"timeline.ts:6: reuse/copied-func: editable is a copy of isEditable at a/dock.ts:5: keep one and call it",
		"timeline.ts:10: reuse/copied-func: formatPayload nearly copies formatPayload at a/dock.ts:9 (0.85): keep one, or name what differs",
	}
	if !slices.Equal(got, want) {
		t.Errorf("got:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestAPINewTS(t *testing.T) {
	dir := t.TempDir()
	git := gitIn(t, dir)
	writeFiles(t, dir, map[string]string{
		"tsconfig.json": `{
			// JSONC with comments and trailing commas
			"compilerOptions": {
				"baseUrl": ".",
				"paths": {
					"@/*": ["src/*",],
				},
			},
		}`,
		"src/net.ts":    "export function oldFn(): void {}\n",
		"src/def.ts":    "export default function mainHandler(): void {}\n",
		"src/sub.ts":    "export function existing(): void {}\n",
		"src/barrel.ts": "export * from './sub';\n",
		"src/app.ts":    "import { oldFn } from '@/net';\nimport mainHandler from './def';\noldFn();\nmainHandler();\n",
	})
	git("init", "-q")
	git("add", "-A")
	git("commit", "-qm", "base")

	writeFiles(t, dir, map[string]string{
		"src/net.ts": `export function oldFn(): void {}
export function usedFn(): void {}
export function unusedNew(): void {}
`,
		"src/sub.ts": `export function existing(): void {}
export function reexported(): void {}
`,
		"src/app.ts": `import { oldFn, usedFn } from '@/net';
import mainHandler from './def';
oldFn();
usedFn();
mainHandler();
`,
	})

	chdir(t, dir)

	changed, err := vibekill.ChangedSince("HEAD")
	if err != nil {
		t.Fatal(err)
	}
	r, err := vibekill.Run([]string{"."}, []vibekill.Language{typescript.New()}, api.Checks(), changed)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, f := range r.Findings {
		got = append(got, f.String())
	}
	want := []string{
		`src/net.ts:3:17: unusedNew is new API that no other package uses: unexport it unless it is meant as API (api/new)`,
	}
	if !slices.Equal(got, want) {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestTSXAndSyntaxError(t *testing.T) {
	lang := typescript.New()
	tsxSrc := `export function Button({ label }: { label: string }) {
	return <button>{label}</button>;
}
`
	f, err := lang.Parse("Button.tsx", []byte(tsxSrc), &vibekill.ParseContext{Data: map[string]any{}})
	if err != nil {
		t.Fatalf("TSX parse failed: %v", err)
	}
	if len(f.Funcs) != 1 || f.Funcs[0].Name != "Button" {
		t.Fatalf("Funcs = %+v, want Button", f.Funcs)
	}
	if _, err := lang.Parse("bad.ts", []byte("export function (\n"), &vibekill.ParseContext{Data: map[string]any{}}); err == nil {
		t.Fatal("expected syntax error for invalid TS")
	}
}

func TestCommentsBadTS(t *testing.T) {
	cfg := comments.Default()
	cfg.Missing.Complexity = 5
	cfg.Missing.ExportedLines = 1
	r, err := vibekill.Run([]string{"testdata/comments/bad"}, []vibekill.Language{typescript.New()}, commentChecks(cfg), nil)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, f := range r.Findings {
		got = append(got, strings.TrimPrefix(f.String(), "testdata/comments/bad/"))
	}
	want := []string{
		`bad.ts:1:1: file has no comment that says what it is about: add one at the top, with a blank line below it (comment/missing-on-file)`,
		`bad.ts:7:2: comment repeats the code on the next line: delete it (comment/repeats-code)`,
		`bad.ts:7:2: dial has 7 comment lines for 8 code lines, max 2: comment only what the code cannot say (comment/too-many)`,
		`bad.ts:9:2: comment repeats the code on the next line: delete it (comment/repeats-code)`,
		`bad.ts:11:3: comment repeats the code on the next line: delete it (comment/repeats-code)`,
		`bad.ts:19:2: comment repeats the code on the next line: delete it (comment/repeats-code)`,
		`bad.ts:24:1: complicated has complexity 8 and 17 lines: add a doc comment that explains what is not obvious (comment/missing)`,
		`bad.ts:46:1: doc comment repeats the names in the declaration: say what it is for (comment/repeats-code)`,
		`bad.ts:63:1: exported send has no doc comment: say what it does for the caller (comment/missing)`,
		`bad.ts:68:2: narrated has 7 comment lines for 7 code lines, max 2: comment only what the code cannot say (comment/too-many)`,
		`bad.ts:72:2: comment repeats the code on the next line: delete it (comment/repeats-code)`,
		`bad.ts:84:1: comment draws a separator line: let the code structure show the sections (comment/divider)`,
		`bad.ts:86:1: comment draws a separator line: let the code structure show the sections (comment/divider)`,
		`bad.ts:90:1: comment draws a separator line: let the code structure show the sections (comment/divider)`,
		`bad.ts:92:1: comment draws a separator line: let the code structure show the sections (comment/divider)`,
		`bad.ts:94:1: comment draws a separator line: let the code structure show the sections (comment/divider)`,
		`bad.ts:109:1: comment draws a separator line: let the code structure show the sections (comment/divider)`,
		`config.ts:1:1: file has no comment that says what it is about: add one at the top, with a blank line below it (comment/missing-on-file)`,
	}
	if !slices.Equal(got, want) {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestCommentsGoodTS(t *testing.T) {
	cfg := comments.Default()
	cfg.Missing.Complexity = 5
	r, err := vibekill.Run([]string{"testdata/comments/good"}, []vibekill.Language{typescript.New()}, commentChecks(cfg), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Findings) > 0 {
		t.Errorf("unexpected findings: %v", r.Findings)
	}
}

func TestPatternsTS(t *testing.T) {
	r, err := vibekill.Run([]string{"testdata/patterns"}, []vibekill.Language{typescript.New()}, patterns.Checks(patterns.Default()), nil)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, f := range r.Findings {
		got = append(got, strings.TrimPrefix(f.String(), "testdata/patterns/"))
	}
	want := []string{
		`app/app.test.ts:2:2: test is skipped: fix it or delete it (bypass/skip-test)`,
		`app/app.test.ts:3:2: test is skipped: fix it or delete it (bypass/skip-test)`,
		`app/app.ts:1:17: open only passes its parameters on to another function: call that one directly (pattern/pass-through)`,
		`app/app.ts:5:14: forward only passes its parameters on to another function: call that one directly (pattern/pass-through)`,
		`app/app.ts:15:10: helper is short and called from one place only: inline it (pattern/single-use-func)`,
		`app/app.ts:19:18: interface Store has one implementation in the repository, MemoryStore: use the type unless callers need to swap it (pattern/one-impl-interface)`,
		`app/app.ts:48:4: error is both logged and passed on: pass it on, and log it only where it is handled (error/log-and-return)`,
		`app/app.ts:54:4: caught error is ignored: handle it or rethrow it (error/empty-catch)`,
		`app/app.ts:55:8: error message starts with "failed to": say only what was being done, such as "open config" (error/failed-to)`,
		`app/app.ts:59:2: linter is silenced by // @ts-ignore: fix what it reports (bypass/nolint)`,
		`app/app.ts:61:2: linter is silenced by // eslint-disable-next-line no-console: fix what it reports (bypass/nolint)`,
		`app/app.ts:76:14: MathHelpers is an empty class with methods: plain functions may do (pattern/empty-type-methods)`,
		`app/app.ts:93:2: caught error is ignored: handle it or rethrow it (error/empty-catch)`,
		`app/app.ts:94:2: caught error is ignored: handle it or rethrow it (error/empty-catch)`,
		`app/app.ts:98:10: init is short and called from one place only: inline it (pattern/single-use-func)`,
		`utils.ts:1:1: module name utils says nothing about its contents: move each part to the module it belongs to (pattern/util-package)`,
	}
	if !slices.Equal(got, want) {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// TestDeclOfFinding checks that a finding names the function or method that it
// is in, or that its comment is above, so that dismissing the finding does not
// hide others in the class or file.
func TestDeclOfFinding(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{"a.ts": `/** One. */
function one() { return 1; }

/** Two. */
export class Two {
	/** Three. */
	private three() {
		// Inside three.
		return 3;
	}
}
`})
	var got []string
	every := vibekill.Check{Name: "every", Run: func(p *vibekill.Pass) {
		for _, cg := range p.Files[0].Comments {
			p.Report(cg.Span, "comment")
		}
	}}
	r, err := vibekill.Run([]string{dir}, []vibekill.Language{typescript.New()}, []vibekill.Check{every}, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range r.Findings {
		got = append(got, f.Decl)
	}
	if want := []string{"one", "Two", "Two.three", "Two.three"}; !slices.Equal(got, want) {
		t.Errorf("declarations = %v, want %v", got, want)
	}
}

// TestFieldComments checks which comments belong to a field, and which fields
// are exported.
func TestFieldComments(t *testing.T) {
	src := `export class T {
	// above
	addr = 1; // after
	private a = 2; // private
	#b = 3;
	/** @internal */
	d = 4;
	constructor(
		// parameter
		private readonly c: number, // its end
	) {}
}
`
	f, err := typescript.New().Parse("a.ts", []byte(src), &vibekill.ParseContext{Data: map[string]any{}})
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
	want := []string{"addr true above after", "a false private", "#b false", "d true ", "c false parameter its end"}
	if !slices.Equal(got, want) {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// TestJavaScript checks what the parser adds for JavaScript files: JSX in .js,
// CommonJS, types in comments, and fields that the constructor assigns.
func TestJavaScript(t *testing.T) {
	src := `#!/usr/bin/env node
const fs = require("fs");
const { open, close: shut } = require("./door");
const lock = require("./lock").lock;
require("./setup");
const { some = 1, ...rest } = require("./parts");

/** @type {Handler} */
function helper() { const late = require("./late"); return <b>{late}</b>; }

/** @returns {void} Shows the door. */
function show() { fs.read(); open(); shut(); lock(); }

class Door {
	size = 1;
	constructor() { this.size = 2; this.name = "x"; }
}

module.exports = { show, Door, other: 1 };
exports.run = exports.start = function () { return 1; };
`
	f, err := typescript.New().Parse("/r/a.js", []byte(src), &vibekill.ParseContext{Data: map[string]any{}})
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, im := range f.Imports {
		got = append(got, "import "+im.ModulePath)
	}
	for _, ref := range f.UsedExports {
		got = append(got, "use "+ref.ModulePath+"."+ref.Name)
	}
	for _, ex := range f.Exports {
		got = append(got, "export "+ex.Name)
	}
	for _, fn := range f.Funcs {
		line := fmt.Sprint("func ", fn.Name, " ", fn.Exported)
		if fn.Doc != nil {
			line += " " + fn.Doc.Text
		}
		for _, c := range fn.Calls {
			line += " " + c.CalleeKey
		}
		got = append(got, strings.TrimSpace(line))
	}
	for _, typ := range f.Types {
		for _, field := range typ.Fields {
			got = append(got, "field "+field.Name)
		}
	}
	want := []string{
		"import fs", "import /r/door", "import /r/lock", "import /r/setup", "import /r/parts", "import /r/late",
		"use fs.*", "use /r/door.open", "use /r/door.close", "use /r/lock.lock", "use /r/setup.*", "use /r/parts.*", "use /r/late.*", "use fs.read",
		"export show", "export Door", "export other", "export run", "export start",
		"func helper false", "func show true @returns {void} Shows the door. fs.read /r/door.open /r/door.close /r/lock.lock", "func run true",
		"field size", "field name",
	}
	if !slices.Equal(got, want) {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// TestCompiled checks that JavaScript compiled next to its source is left out,
// and that a file renamed from .js to .ts is still compared with the old one.
func TestCompiled(t *testing.T) {
	dir := t.TempDir()
	git := gitIn(t, dir)
	writeFiles(t, dir, map[string]string{
		"net.js":     "export function oldFn() {}\n",
		"app.ts":     "import { oldFn } from './net';\noldFn();\n",
		"app.js":     "export function compiled() {}\n",
		"lib.min.js": "export function minified() {}\n",
	})
	git("init", "-q")
	git("add", "-A")
	git("commit", "-qm", "base")
	git("mv", "net.js", "net.ts")
	writeFiles(t, dir, map[string]string{"net.ts": "export function oldFn() {}\nexport function newFn() {}\n"})
	chdir(t, dir)

	changed, err := vibekill.ChangedSince("HEAD")
	if err != nil {
		t.Fatal(err)
	}
	var files []string
	list := vibekill.Check{Name: "list", Run: func(p *vibekill.Pass) {
		for _, f := range p.Files {
			files = append(files, f.Path)
		}
	}}
	r, err := vibekill.Run([]string{"."}, []vibekill.Language{typescript.New()}, append(api.Checks(), list), changed)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"app.ts", "net.ts"}; !slices.Equal(files, want) {
		t.Errorf("files = %v, want %v", files, want)
	}
	if len(r.Findings) != 1 || !strings.HasPrefix(r.Findings[0].Msg, "newFn is new API") {
		t.Errorf("findings = %v, want only newFn", r.Findings)
	}
}

// commentChecks returns the comment checks without comment/in-function, which
// replaces the findings of the others inside functions.
func commentChecks(cfg comments.Config) []vibekill.Check {
	return slices.DeleteFunc(comments.Checks(cfg), func(c vibekill.Check) bool { return c.Name == "comment/in-function" })
}
