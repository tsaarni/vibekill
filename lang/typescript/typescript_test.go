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

func TestCommentsTS(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{
		"sample.ts": `// === Helpers ===

/**
 * Computes the invoice total including regional tax rules.
 */
export function computeTotal(items: number[], rate: number): number {
	// return items
	return items.reduce((a, b) => a + b, 0) * (1 + rate);
}

export interface Store {
	get(id: string): string;
}

/**
 * Gets the user name.
 */
export function getUserName(user: string): string {
	return user;
}

export const bigArrow = (a: number, b: number): number => {
	const c = a + b;
	const d = c * 2;
	const e = d - 1;
	const f = e + a;
	const g = f + b;
	const h = g * 3;
	return h;
};
`,
	})

	cfg := comments.Default()
	cfg.Doc.ExportedLines = 5
	r, err := vibekill.Run([]string{dir}, []vibekill.Language{typescript.New()}, comments.Checks(cfg), nil)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, f := range r.Findings {
		got = append(got, strings.TrimPrefix(f.String(), dir+"/"))
	}
	want := []string{
		`sample.ts:1:1: comment draws a separator line: let the code structure show the sections (separator)`,
		`sample.ts:7:2: comment repeats the code on the next line: delete it (restate)`,
		`sample.ts:15:1: doc comment repeats the names in the declaration: say what it is for (restate)`,
		`sample.ts:22:1: exported bigArrow has no doc comment: say what it does for the caller (doc)`,
	}
	if !slices.Equal(got, want) {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestPatternsTS(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{
		"iface.ts": `export interface Repo {
	save(id: string): void;
}
`,
		"impl.ts": `import { Repo } from "./iface";

export class SqlRepo implements Repo {
	constructor(private db: string) {}
	save(id: string): void {
		console.log(this.db, id);
	}
}

export class NamespaceOnly {
	run(): void {
		console.log("hi");
	}
}

export const forward = (a: string, b: number) => target(a, b);

function target(a: string, b: number): string {
	return a + b;
}

function tinyHelper(x: number): number {
	return x + 1;
}

export function caller(x: number): number {
	return tinyHelper(x) * 2;
}

export function errors(): void {
	try {
		target("a", 1);
	} catch (e) {
		console.error(e);
		throw e;
	}
	try {
		target("b", 2);
	} catch (e) {}
	// @ts-ignore
	throw new Error("failed to load config");
}
`,
		"other.ts": `// Same local name tinyHelper in another file must stay file-scoped.
function tinyHelper(x: number): number {
	return x + 2;
}
export function useTwice(x: number): number {
	return tinyHelper(x) + tinyHelper(x);
}
`,
		"utils.ts": `export function parse(s: string): number {
	return Number(s.trim());
}
`,
		"impl.test.ts": `describe("impl", () => {
	it.skip("broken", () => {});
	xit("also skipped", () => {});
});
`,
	})

	r, err := vibekill.Run([]string{dir}, []vibekill.Language{typescript.New()}, patterns.Checks(patterns.Default()), nil)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, f := range r.Findings {
		got = append(got, strings.TrimPrefix(f.String(), dir+"/"))
	}
	want := []string{
		`iface.ts:1:18: interface Repo has one implementation in the repository, SqlRepo: use the type unless callers need to swap it (one-impl-interface)`,
		`impl.test.ts:2:2: test is skipped: fix it or delete it (skip-test)`,
		`impl.test.ts:3:2: test is skipped: fix it or delete it (skip-test)`,
		`impl.ts:10:14: NamespaceOnly is an empty class with methods: plain functions may do (empty-type-methods)`,
		`impl.ts:16:14: forward only passes its parameters on to another function: call that one directly (pass-through)`,
		`impl.ts:22:10: tinyHelper is short and called from one place only: inline it (single-use-func)`,
		`impl.ts:33:4: error is both logged and rethrown: rethrow it, and log it only where it is handled (log-and-return)`,
		`impl.ts:39:4: catch block swallows error without handling it: handle it or rethrow it (empty-catch)`,
		`impl.ts:40:2: linter is silenced by // @ts-ignore: fix what it reports (nolint)`,
		`impl.ts:41:8: error message starts with "failed to": say only what was being done, such as "open config" (failed-to)`,
		`utils.ts:1:1: module name utils says nothing about its contents: move each part to the module it belongs to (util-package)`,
	}
	if !slices.Equal(got, want) {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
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
		if strings.HasPrefix(line, "similar-func: load looks like reload") {
			hasSimilar = true
		}
		if strings.HasPrefix(line, "wrapper-bypass: direct call to http-lib.writeError") {
			hasWrapper = true
		}
	}
	if !hasSimilar || !hasWrapper {
		t.Fatalf("expected similar-func and wrapper-bypass findings, got:\n%s", strings.Join(got, "\n"))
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
		if f.Check == "copied-func" || f.Check == "single-use-func" {
			got = append(got, fmt.Sprintf("%s:%d: %s: %s", filepath.Base(f.Pos.File), f.Pos.Line, f.Check, f.Msg))
		}
	}
	want := []string{
		"dock.ts:5: copied-func: isEditable is a copy of editable at b/timeline.ts:6: keep one and call it",
		"dock.ts:9: copied-func: formatPayload nearly copies formatPayload at b/timeline.ts:10 (0.85): keep one, or name what differs",
		"timeline.ts:6: copied-func: editable is a copy of isEditable at a/dock.ts:5: keep one and call it",
		"timeline.ts:10: copied-func: formatPayload nearly copies formatPayload at a/dock.ts:9 (0.85): keep one, or name what differs",
	}
	if !slices.Equal(got, want) {
		t.Errorf("got:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestAPINewTS(t *testing.T) {
	dir := t.TempDir()
	git := func(args ...string) {
		cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@t"}, args...)...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
		}
	}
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

	wd, _ := os.Getwd()
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(wd)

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
		`src/net.ts:3:17: unusedNew is new API that no other package uses: unexport it unless it is meant as API (api-new)`,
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

func TestCommentsBadTSFixture(t *testing.T) {
	cfg := comments.Default()
	cfg.Doc.Complexity = 5
	cfg.Doc.ExportedLines = 1
	r, err := vibekill.Run([]string{"testdata/comments/bad"}, []vibekill.Language{typescript.New()}, comments.Checks(cfg), nil)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, f := range r.Findings {
		got = append(got, strings.TrimPrefix(f.String(), "testdata/comments/bad/"))
	}
	want := []string{
		`bad.ts:1:1: file has no comment at the top that says what it is about: add one at the top of the file (file-doc)`,
		`bad.ts:6:1: dial has 7 comment lines for 8 code lines (0.88), max 0.25: comment only what the code cannot say (comment-density)`,
		`bad.ts:7:2: comment repeats the code on the next line: delete it (restate)`,
		`bad.ts:9:2: comment repeats the code on the next line: delete it (restate)`,
		`bad.ts:11:3: comment repeats the code on the next line: delete it (restate)`,
		`bad.ts:19:2: comment repeats the code on the next line: delete it (restate)`,
		`bad.ts:24:1: complicated has complexity 8 and 17 lines: add a doc comment that explains what is not obvious (doc)`,
		`bad.ts:46:1: doc comment repeats the names in the declaration: say what it is for (restate)`,
		`bad.ts:63:1: exported send has no doc comment: say what it does for the caller (doc)`,
		`bad.ts:67:1: narrated has 7 comment lines for 7 code lines (1.00), max 0.25: comment only what the code cannot say (comment-density)`,
		`bad.ts:72:2: comment repeats the code on the next line: delete it (restate)`,
		`bad.ts:84:1: comment draws a separator line: let the code structure show the sections (separator)`,
		`bad.ts:86:1: comment draws a separator line: let the code structure show the sections (separator)`,
		`bad.ts:90:1: comment draws a separator line: let the code structure show the sections (separator)`,
		`bad.ts:92:1: comment draws a separator line: let the code structure show the sections (separator)`,
		`bad.ts:94:1: comment draws a separator line: let the code structure show the sections (separator)`,
		`bad.ts:109:1: comment draws a separator line: let the code structure show the sections (separator)`,
	}
	if !slices.Equal(got, want) {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestCommentsGoodTSFixture(t *testing.T) {
	cfg := comments.Default()
	cfg.Doc.Complexity = 5
	r, err := vibekill.Run([]string{"testdata/comments/good"}, []vibekill.Language{typescript.New()}, comments.Checks(cfg), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Findings) > 0 {
		t.Errorf("unexpected findings: %v", r.Findings)
	}
}

func TestPatternsTSFixture(t *testing.T) {
	r, err := vibekill.Run([]string{"testdata/patterns"}, []vibekill.Language{typescript.New()}, patterns.Checks(patterns.Default()), nil)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, f := range r.Findings {
		got = append(got, strings.TrimPrefix(f.String(), "testdata/patterns/"))
	}
	want := []string{
		`app/app.test.ts:2:2: test is skipped: fix it or delete it (skip-test)`,
		`app/app.test.ts:3:2: test is skipped: fix it or delete it (skip-test)`,
		`app/app.ts:1:17: open only passes its parameters on to another function: call that one directly (pass-through)`,
		`app/app.ts:5:14: forward only passes its parameters on to another function: call that one directly (pass-through)`,
		`app/app.ts:15:10: helper is short and called from one place only: inline it (single-use-func)`,
		`app/app.ts:19:18: interface Store has one implementation in the repository, MemoryStore: use the type unless callers need to swap it (one-impl-interface)`,
		`app/app.ts:48:4: error is both logged and rethrown: rethrow it, and log it only where it is handled (log-and-return)`,
		`app/app.ts:54:4: catch block swallows error without handling it: handle it or rethrow it (empty-catch)`,
		`app/app.ts:55:8: error message starts with "failed to": say only what was being done, such as "open config" (failed-to)`,
		`app/app.ts:59:2: linter is silenced by // @ts-ignore: fix what it reports (nolint)`,
		`app/app.ts:61:2: linter is silenced by // eslint-disable-next-line no-console: fix what it reports (nolint)`,
		`app/app.ts:76:14: MathHelpers is an empty class with methods: plain functions may do (empty-type-methods)`,
		`app/app.ts:93:2: catch handler swallows error without handling it: handle it or rethrow it (empty-catch)`,
		`app/app.ts:94:2: catch handler swallows error without handling it: handle it or rethrow it (empty-catch)`,
		`utils.ts:1:1: module name utils says nothing about its contents: move each part to the module it belongs to (util-package)`,
	}
	if !slices.Equal(got, want) {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}
