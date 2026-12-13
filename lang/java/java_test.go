package java_test

import (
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
	"github.com/tsaarni/vibekill/lang/java"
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

func runComments(t *testing.T, dir string, cfg comments.Config) []string {
	t.Helper()
	r, err := vibekill.Run([]string{dir}, []vibekill.Language{java.New()}, comments.Checks(cfg), nil)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, f := range r.Findings {
		out = append(out, strings.TrimPrefix(f.String(), dir+"/"))
	}
	return out
}

func TestCommentsBadJava(t *testing.T) {
	cfg := comments.Default()
	cfg.Doc.Complexity = 5
	cfg.Doc.ExportedLines = 5
	got := runComments(t, "testdata/comments/bad", cfg)
	want := []string{
		`Bad.java:3:1: comment draws a separator line: let the code structure show the sections (separator)`,
		`Bad.java:17:3: comment repeats the code on the next line: delete it (restate)`,
		`Bad.java:21:2: doc comment repeats the names in the declaration: say what it is for (restate)`,
		`Bad.java:62:2: overCommented has 4 comment lines for 4 code lines (1.00), max 0.25: comment only what the code cannot say (comment-density)`,
		`Bad.java:73:2: complexOverride has complexity 5 and 16 lines: add a doc comment that explains what is not obvious (doc)`,
		`Bad.java:90:2: exported longUndocumented has no doc comment: say what it does for the caller (doc)`,
		`Store.java:1:1: file has no comment at the top that says what it is about: add one at the top of the file (file-doc)`,
		`Store.java:4:2: exported get has no doc comment: say what it does for the caller (doc)`,
	}
	if !slices.Equal(got, want) {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestCommentsGoodJava(t *testing.T) {
	cfg := comments.Default()
	cfg.Doc.Complexity = 5
	cfg.Doc.ExportedLines = 5
	if got := runComments(t, "testdata/comments/good", cfg); len(got) > 0 {
		t.Errorf("unexpected findings:\n%s", strings.Join(got, "\n"))
	}
}

func TestPatternsJava(t *testing.T) {
	r, err := vibekill.Run([]string{"testdata/patterns"}, []vibekill.Language{java.New()}, patterns.Checks(patterns.Default()), nil)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, f := range r.Findings {
		got = append(got, strings.TrimPrefix(f.String(), "testdata/patterns/"))
	}
	want := []string{
		`src/main/java/com/example/impl/NamespaceOnly.java:3:14: NamespaceOnly is an empty class with methods: plain functions may do (empty-type-methods)`,
		`src/main/java/com/example/impl/NamespaceOnly.java:8:20: forward only passes its parameters on to another function: call that one directly (pass-through)`,
		`src/main/java/com/example/impl/NamespaceOnly.java:16:21: tinyHelper is short and called from one place only: inline it (single-use-func)`,
		`src/main/java/com/example/impl/Service.java:5:1: linter is silenced by @SuppressWarnings("unchecked"): fix what it reports (nolint)`,
		`src/main/java/com/example/impl/Service.java:11:3: linter is silenced by // NOPMD: fix what it reports (nolint)`,
		`src/main/java/com/example/impl/Service.java:14:5: catch block swallows error without handling it: handle it or rethrow it (empty-catch)`,
		`src/main/java/com/example/impl/Service.java:18:5: error is both logged and rethrown: rethrow it, and log it only where it is handled (log-and-return)`,
		`src/main/java/com/example/impl/Service.java:30:5: error is both logged and rethrown: rethrow it, and log it only where it is handled (log-and-return)`,
		`src/main/java/com/example/impl/Service.java:32:10: error message starts with "failed to": say only what was being done, such as "open config" (failed-to)`,
		`src/main/java/com/example/repo/Repo.java:3:18: interface Repo has one implementation in the repository, SqlRepo: use the type unless callers need to swap it (one-impl-interface)`,
		`src/main/java/com/example/util/A.java:1:1: package name util says nothing about its contents: move each part to the package it belongs to (util-package)`,
		`src/test/java/com/example/impl/ServiceTest.java:4:2: test is skipped: fix it or delete it (skip-test)`,
		`src/test/java/com/example/impl/ServiceTest.java:7:2: test is skipped: fix it or delete it (skip-test)`,
		`src/test/java/com/example/impl/ServiceTest.java:10:2: test is skipped: fix it or delete it (skip-test)`,
	}
	if !slices.Equal(got, want) {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestDeclSpanAndSwitchComplexityJava(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{
		"Router.java": `package com.example;

public class Router {
	private int count;

	public int route(int x) {
		try {
			switch (x) {
				case 1: return 1;
				case 2: return 2;
				default: return 0;
			}
		} catch (RuntimeException e) {}
		return count;
	}
}
`,
	})

	// Parse directly to verify complexity (1 base + 2 cases + 1 catch = 4, not 5).
	src, err := os.ReadFile(filepath.Join(dir, "Router.java"))
	if err != nil {
		t.Fatal(err)
	}
	f, err := java.New().Parse(filepath.Join(dir, "Router.java"), src, &vibekill.ParseContext{Data: map[string]any{}})
	if err != nil {
		t.Fatal(err)
	}
	if len(f.Funcs) != 1 {
		t.Fatalf("got %d funcs, want 1", len(f.Funcs))
	}
	if f.Funcs[0].Complexity != 4 {
		t.Errorf("route complexity = %d, want 4 (default branch must not increment complexity)", f.Funcs[0].Complexity)
	}

	// Verify Finding.Decl resolves to Router.route (method before enclosing class).
	r, err := vibekill.Run([]string{dir}, []vibekill.Language{java.New()}, patterns.Checks(patterns.Default()), nil)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, fd := range r.Findings {
		if fd.Check == "empty-catch" {
			found = true
			if fd.Decl != "Router.route" {
				t.Errorf("empty-catch Decl = %q, want %q", fd.Decl, "Router.route")
			}
		}
	}
	if !found {
		t.Fatal("expected empty-catch finding")
	}
}

func TestReuseJava(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{
		"com/example/net/Alpha.java": `package com.example.net;

import com.ext.Crypto;

public class Alpha {
	private int x;

	public byte[] loadKey(String path) {
		byte[] raw = Crypto.readPem(path);
		byte[] decoded = Crypto.decodeBlock(raw);
		byte[] verified = Crypto.verifyChain(decoded);
		return Crypto.fingerprint(verified);
	}
}
`,
		"com/example/net/Beta.java": `package com.example.net;

import com.ext.Crypto;

public class Beta {
	private int y;

	public byte[] parseCert(String file) {
		byte[] raw = Crypto.readPem(file);
		byte[] decoded = Crypto.decodeBlock(raw);
		byte[] verified = Crypto.verifyChain(decoded);
		return Crypto.fingerprint(verified);
	}
}
`,
		"com/example/net/Other.java": `package com.example.net;

public class Other {
	private int z;
	public int f1() { return z + 1; }
	public int f2() { return z + 2; }
	public int f3() { return z + 3; }
	public int f4() { return z + 4; }
}
`,
	})

	r, err := vibekill.Run([]string{dir}, []vibekill.Language{java.New()}, callReuseChecks(), nil)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, f := range r.Findings {
		if f.Check == "similar-func" {
			found = true
		}
	}
	if !found {
		t.Errorf("expected similar-func finding across Alpha.loadKey and Beta.parseCert, got %v", r.Findings)
	}
}

func TestReuseJavaNewAndMethodRefAndStaticWrapper(t *testing.T) {
	dir := t.TempDir()
	var fillers strings.Builder
	fillers.WriteString("package com.example.web;\n\nimport com.ext.Http;\nimport com.ext.Codec;\n\npublic class Fillers {\n")
	for i := range 20 {
		fillers.WriteString("\tpublic static void f" + string(rune('A'+i)) + "() { Codec.op" + string(rune('A'+i)) + "(); ")
		if i < 5 {
			fillers.WriteString("Errors.writeErr(500); ")
		}
		fillers.WriteString("}\n")
	}
	fillers.WriteString("}\n")

	writeFiles(t, dir, map[string]string{
		"com/example/web/Fillers.java": fillers.String(),
		"com/example/web/Errors.java": `package com.example.web;

import com.ext.Http;

public class Errors {
	public static void writeErr(int code) {
		Http.sendStatus(code);
	}

	public static void directCaller() {
		Http.sendStatus(400);
	}
}
`,
		"com/example/web/BuilderA.java": `package com.example.web;

import com.ext.Client;
import com.ext.Decoder;
import com.ext.Signer;
import java.util.List;

public class BuilderA {
	public void build(List<String> items) {
		Client c = new Client();
		items.stream().map(Decoder::decode).forEach(Signer::sign);
		c.finish();
	}
}
`,
		"com/example/web/BuilderB.java": `package com.example.web;

import com.ext.Client;
import com.ext.Decoder;
import com.ext.Signer;
import java.util.List;

public class BuilderB {
	public void assemble(List<String> items) {
		Client c = new Client();
		items.stream().map(Decoder::decode).forEach(Signer::sign);
		c.finish();
	}
}
`,
	})

	r, err := vibekill.Run([]string{dir}, []vibekill.Language{java.New()}, callReuseChecks(), nil)
	if err != nil {
		t.Fatal(err)
	}
	hasSimilar := false
	hasWrapper := false
	for _, f := range r.Findings {
		if f.Check == "similar-func" && strings.Contains(f.Msg, "BuilderA") || (f.Check == "similar-func" && strings.Contains(f.Msg, "assemble")) {
			hasSimilar = true
		}
		if f.Check == "wrapper-bypass" && strings.Contains(f.Msg, "Errors.writeErr") {
			hasWrapper = true
		}
	}
	if !hasSimilar || !hasWrapper {
		t.Fatalf("expected similar-func (via new + ::) and wrapper-bypass (via static Errors.writeErr), got: %v", r.Findings)
	}
}

func TestAPINewJava(t *testing.T) {
	dir := t.TempDir()
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(),
			"GIT_CONFIG_GLOBAL=/dev/null",
			"GIT_AUTHOR_NAME=test", "GIT_AUTHOR_EMAIL=test@example.com",
			"GIT_COMMITTER_NAME=test", "GIT_COMMITTER_EMAIL=test@example.com",
		)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	git("init")
	writeFiles(t, dir, map[string]string{
		"com/example/lib/Used.java": `package com.example.lib;

public class Used {}
`,
		"com/example/app/App.java": `package com.example.app;

import com.example.lib.Used;

public class App {
	private Used u;
}
`,
	})
	git("add", ".")
	git("commit", "-m", "init")

	// Add a new unused public class in the already-imported package com.example.lib.
	writeFiles(t, dir, map[string]string{
		"com/example/lib/UnusedNew.java": `package com.example.lib;

public class UnusedNew {}
`,
	})

	origWD, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(origWD)

	changed, err := vibekill.ChangedSince("HEAD")
	if err != nil {
		t.Fatal(err)
	}
	r, err := vibekill.Run([]string{"."}, []vibekill.Language{java.New()}, api.Checks(), changed)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Findings) != 1 || r.Findings[0].Check != "api-new" || !strings.Contains(r.Findings[0].Msg, "UnusedNew") {
		t.Fatalf("got findings %v, want single api-new finding for UnusedNew", r.Findings)
	}
}

func TestSyntaxErrorJava(t *testing.T) {
	_, err := java.New().Parse("Broken.java", []byte("public class Broken { void f( { }"), nil)
	if err == nil {
		t.Fatal("expected syntax error for broken Java")
	}
	if !strings.Contains(err.Error(), "Broken.java:") {
		t.Errorf("error = %q, want file:line:col prefix", err.Error())
	}
}

// callReuseChecks returns the reuse checks without copied-func, whose findings
// on the identical fixtures here would replace the similar-func findings.
func callReuseChecks() []vibekill.Check {
	return slices.DeleteFunc(reuse.Checks(reuse.Default()), func(c vibekill.Check) bool { return c.Name == "copied-func" })
}
