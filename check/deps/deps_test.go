package deps_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/tsaarni/vibekill"
	"github.com/tsaarni/vibekill/check/deps"
	"github.com/tsaarni/vibekill/lang/java"
	"github.com/tsaarni/vibekill/lang/typescript"
)

// write creates the files in dir, by path relative to dir.
func write(t *testing.T, dir string, files map[string]string) {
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

// chdir changes the working directory to dir, and returns a function that
// changes it back.
func chdir(t *testing.T, dir string) func() {
	t.Helper()
	wd, _ := os.Getwd()
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	return func() { os.Chdir(wd) }
}

// run checks dir from inside it with the dependency check name and rules, so
// that the paths in the findings are relative, and returns each finding with
// its detail lines.
func run(t *testing.T, dir string, lang vibekill.Language, name string, rules deps.Rules, changed func() *vibekill.Changed) []string {
	t.Helper()
	defer chdir(t, dir)()
	var c *vibekill.Changed
	if changed != nil {
		c = changed()
	}
	checks := slices.DeleteFunc(deps.Checks(rules, "."), func(c vibekill.Check) bool { return c.Name != name })
	r, err := vibekill.Run([]string{"."}, []vibekill.Language{lang}, checks, c)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, f := range r.Findings {
		got = append(got, f.String())
		for _, d := range f.Detail {
			got = append(got, "\t"+d)
		}
	}
	return got
}

func check(t *testing.T, got, want []string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestCycleTypeScript(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, map[string]string{
		"web/ui/view.ts":         "import { state } from '../store/state';\nexport const view = () => state;\n",
		"web/ui/list.ts":         "import { state } from '../store/state';\nexport const list = () => state;\n",
		"web/ui/date.ts":         "export function formatDate(d: Date): string { return d.toISOString(); }\n",
		"web/store/state.ts":     "import { fetchAll } from '../api/client';\nexport const state = fetchAll();\n",
		"web/api/client.ts":      "import { formatDate } from '../ui/date';\nexport function fetchAll() { return formatDate(new Date()); }\n",
		"web/api/client.test.ts": "import { view } from '../ui/view';\nview();\n",
		"web/lib/clock.ts":       "export const now = () => new Date();\n",
	})
	check(t, run(t, dir, typescript.New(), "dependency-cycle", nil, nil), []string{
		"web/api/client.ts:1:10: web/api depends on web/ui, which depends back on it: break the cycle at this dependency (dependency-cycle)",
		"\tcycle: web/api -> web/ui (1 file) -> web/store (2 files) -> web/api (1 file)",
		"\tuses: formatDate (web/ui/date.ts:1)",
		"\tfix: move formatDate from web/ui to a directory that depends on none of the cycle, or let the caller pass it in",
	})
}

func TestCycleJava(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, map[string]string{
		"src/com/acme/order/Order.java":     "package com.acme.order;\n\nimport com.acme.billing.Invoice;\n\npublic class Order { Invoice invoice; }\n",
		"src/com/acme/billing/Invoice.java": "package com.acme.billing;\n\nimport com.acme.order.Order;\n\npublic class Invoice { Order order; }\n",
		"src/com/acme/shared/Money.java":    "package com.acme.shared;\n\npublic class Money {}\n",
	})
	check(t, run(t, dir, java.New(), "dependency-cycle", nil, nil), []string{
		"src/com/acme/billing/Invoice.java:3:1: src/com/acme/billing depends on src/com/acme/order, which depends back on it: break the cycle at this dependency (dependency-cycle)",
		"\tcycle: src/com/acme/billing -> src/com/acme/order (1 file) -> src/com/acme/billing (1 file)",
		"\tuses: Order (src/com/acme/order/Order.java:5)",
		"\tfix: move Order from src/com/acme/order to a directory that depends on none of the cycle, or let the caller pass it in",
	})
}

// TestCycleGroup checks that a cycle inside a larger group lists the group.
func TestCycleGroup(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, map[string]string{
		"a/a.ts": "import { b } from '../b/b';\nexport const a = () => b();\n",
		"b/b.ts": "import { a } from '../a/a';\nimport { c } from '../c/c';\nexport const b = () => a() + c();\n",
		"c/c.ts": "import { a } from '../a/a';\nexport const c = () => a();\n",
	})
	check(t, run(t, dir, typescript.New(), "dependency-cycle", nil, nil), []string{
		"a/a.ts:1:10: a depends on b, which depends back on it: break the cycle at this dependency (dependency-cycle)",
		"\tcycle: a -> b (1 file) -> a (1 file)",
		"\tgroup: 3 directories depend on each other: a, b, c",
		"\twithout it: no group is left",
		"\tuses: b (b/b.ts:3)",
		"\tfix: move b from b to a directory that depends on none of the cycle, or let the caller pass it in",
	})
}

// TestCycleGroupLeft checks that a finding says how large a group is left
// without the dependency it reports.
func TestCycleGroupLeft(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, map[string]string{
		"a/a.ts": "import { b } from '../b/b';\nexport const a = () => b();\n",
		"b/b.ts": "import { a } from '../a/a';\nimport { c } from '../c/c';\nexport const b = () => a() + c();\n",
		"c/c.ts": "import { b } from '../b/b';\nexport const c = () => b();\n",
	})
	check(t, run(t, dir, typescript.New(), "dependency-cycle", nil, nil), []string{
		"a/a.ts:1:10: a depends on b, which depends back on it: break the cycle at this dependency (dependency-cycle)",
		"\tcycle: a -> b (1 file) -> a (1 file)",
		"\tgroup: 3 directories depend on each other: a, b, c",
		"\twithout it: the largest group left has 2 of the 3 directories",
		"\tuses: b (b/b.ts:3)",
		"\tfix: move b from b to a directory that depends on none of the cycle, or let the caller pass it in",
	})
}

// commit makes dir a git repository with its files committed.
func commit(t *testing.T, dir string) {
	t.Helper()
	for _, args := range [][]string{{"init", "-q"}, {"add", "-A"}, {"commit", "-qm", "base"}} {
		cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@t"}, args...)...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
}

// changedSinceHEAD returns a function for run that reads the changes since
// HEAD in the working directory.
func changedSinceHEAD(t *testing.T) func() *vibekill.Changed {
	return func() *vibekill.Changed {
		c, err := vibekill.ChangedSince("HEAD")
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
}

// TestCycleDiff checks that with -diff only a cycle that grew is reported,
// at the import that the change added.
func TestCycleDiff(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, map[string]string{
		"a/a.ts": "import { b } from '../b/b';\nexport const a = () => b();\n",
		"b/b.ts": "import { a } from '../a/a';\nexport const b = () => a();\n",
		"c/c.ts": "export const c = 1;\n",
		"x/x.ts": "import { y } from '../y/y';\nexport const x = () => y();\n",
		"y/y.ts": "import { x } from '../x/x';\nexport const y = () => x();\n",
	})
	commit(t, dir)
	write(t, dir, map[string]string{
		"b/b.ts": "import { a } from '../a/a';\nimport { c } from '../c/c';\nexport const b = () => a() + c;\n",
		"c/c.ts": "import { a } from '../a/a';\nexport const c = a;\n",
		"x/x.ts": "import { y } from '../y/y';\nexport const x = () => y() + 1;\n",
	})
	check(t, run(t, dir, typescript.New(), "dependency-cycle", nil, changedSinceHEAD(t)), []string{
		"b/b.ts:2:10: b depends on c, which depends back on it: break the cycle at this dependency (dependency-cycle)",
		"\tcycle: b -> c (1 file) -> a (1 file) -> b (1 file)",
		"\tuses: c (c/c.ts:2)",
		"\tfix: move c from c to a directory that depends on none of the cycle, or let the caller pass it in",
	})
}

// TestPrint checks the levels, a cycle, the names that the most files use
// first, and the libraries of npm imports, without CSS imports and test
// files.
func TestPrint(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, map[string]string{
		"web/ui/view.ts":      "import { state } from '../store/state';\nimport { useState } from 'react';\nimport { jsx } from 'react/jsx-runtime';\nimport { Button } from '@patternfly/react-core';\nimport './view.css';\nexport const view = () => [state, useState, jsx, Button];\n",
		"web/ui/list.ts":      "import { alpha, state } from '../store/state';\nexport const list = () => [alpha, state];\n",
		"web/ui/view.test.ts": "import { fetchAll } from '../api/client';\nfetchAll();\n",
		"web/store/state.ts":  "import { fetchAll } from '../api/client';\nimport { useState } from 'react';\nexport const state = [fetchAll(), useState];\nexport const alpha = 1;\n",
		"web/api/client.ts":   "export function fetchAll() { return 1; }\n",
		"x/x.ts":              "import { y } from '../y/y';\nimport { useState } from 'react';\nexport const x = () => [y(), useState];\n",
		"y/y.ts":              "import { x } from '../x/x';\nimport { useState } from 'react';\nexport const y = () => [x(), useState];\n",
	})
	check(t, printDeps(t, dir, typescript.New(), "."), []string{
		"[typescript] 5 directories",
		"",
		"level 2",
		"  web/ui",
		"    -> web/store  2 files  state, alpha",
		"",
		"level 1",
		"  web/store",
		"    -> web/api    1 file   fetchAll",
		"",
		"level 0",
		"  web/api",
		"  x (cycle 1)",
		"    -> y          1 file   y",
		"  y (cycle 1)",
		"    -> x          1 file   x",
		"",
		"cycles, with the directories that depend on each other",
		"  cycle 1  x, y",
		"",
		"external libraries, with the directories that use them",
		"  @patternfly/react-core  1/5  web/ui",
		"  react                   4/5  all but web/api",
		"",
	})
}

// TestPrintDir checks that a directory is shown with its subdirectories as
// one, and that a file with two imports from it counts once.
func TestPrintDir(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, map[string]string{
		"app/main.ts":          "import { a } from '../data/a';\nimport { b } from '../data/state/b';\nexport const main = [a, b];\n",
		"data/a.ts":            "import { b } from './state/b';\nimport { p } from '../protocol/p';\nexport const a = [b, p];\n",
		"data/state/b.ts":      "import { p } from '../../protocol/p';\nimport { useState } from 'react';\nexport const b = [p, useState];\n",
		"database/x.ts":        "export const x = 1;\n",
		"protocol/p.ts":        "export const p = 1;\n",
		"data/state/b.test.ts": "import { x } from '../../database/x';\nx;\n",
	})
	check(t, printDeps(t, dir, typescript.New(), "data"), []string{
		"[typescript] data",
		"",
		"imports",
		"  protocol  2 files  p",
		"",
		"imported by",
		"  app       1 file   a, b",
		"",
		"external libraries",
		"  react     1 file",
		"",
	})
	check(t, printDeps(t, dir, typescript.New(), "missing"), []string{""})
	write(t, dir, map[string]string{"app/[id]/page.ts": "export const page = 1;\n"})
	if got := printDeps(t, dir, typescript.New(), "app/[id]"); got[0] != "[typescript] app/[id]" {
		t.Errorf("a directory with brackets is not found: %q", got)
	}
}

// printDeps writes the dependencies of only in the repository dir with
// deps.Print, from inside dir, and returns the lines.
func printDeps(t *testing.T, dir string, lang vibekill.Language, only string) []string {
	t.Helper()
	defer chdir(t, dir)()
	var b strings.Builder
	if _, err := vibekill.Run([]string{"."}, []vibekill.Language{lang}, []vibekill.Check{deps.Print(&b, ".", only)}, nil); err != nil {
		t.Fatal(err)
	}
	return strings.Split(strings.TrimSuffix(b.String(), "\n"), "\n")
}

// TestPrintJava checks that imports of nested types and static members
// depend on the package of the top-level type.
func TestPrintJava(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, map[string]string{
		"src/com/acme/billing/Invoice.java": "package com.acme.billing;\n\npublic class Invoice { public static class Line {} public static final int MAX = 1; }\n",
		"src/com/acme/order/Order.java":     "package com.acme.order;\n\nimport com.acme.billing.Invoice.Line;\nimport static com.acme.billing.Invoice.MAX;\nimport java.util.Map.Entry;\n\npublic class Order { Line line; Entry<String, String> e; }\n",
		"src/com/acme/ship/Ship.java":       "package com.acme.ship;\n\nimport com.acme.billing.Invoice.*;\n\npublic class Ship { Line line; }\n",
	})
	check(t, printDeps(t, dir, java.New(), "."), []string{
		"[java] 3 directories",
		"",
		"level 1",
		"  src/com/acme/order",
		"    -> src/com/acme/billing  1 file  Invoice",
		"  src/com/acme/ship",
		"    -> src/com/acme/billing  1 file  Invoice",
		"",
		"level 0",
		"  src/com/acme/billing",
		"",
		"external libraries, with the directories that use them",
		"  java.util  1/3  src/com/acme/order",
		"",
	})
}

// TestPrintJavaSplitPackage checks that an import from a package with files
// in several directories depends only on the directory that defines the
// imported type.
func TestPrintJavaSplitPackage(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, map[string]string{
		"core/com/acme/crypto/Signer.java":    "package com.acme.crypto;\n\npublic class Signer {}\n",
		"services/com/acme/crypto/Vault.java": "package com.acme.crypto;\n\npublic class Vault {}\n",
		"core/com/acme/token/Token.java":      "package com.acme.token;\n\nimport com.acme.crypto.Signer;\n\npublic class Token { Signer signer; }\n",
		"services/com/acme/login/Login.java":  "package com.acme.login;\n\nimport com.acme.crypto.*;\n\npublic class Login { Vault vault; }\n",
		"services/com/acme/admin/Admin.java":  "package com.acme.admin;\n\nimport com.acme.crypto.Generated;\n\npublic class Admin { Generated generated; }\n",
	})
	check(t, printDeps(t, dir, java.New(), "."), []string{
		"[java] 5 directories",
		"",
		"level 1",
		"  core/com/acme/token",
		"    -> core/com/acme/crypto      1 file  Signer",
		"  services/com/acme/login",
		"    -> services/com/acme/crypto  1 file",
		"",
		"level 0",
		"  core/com/acme/crypto",
		"  services/com/acme/admin",
		"  services/com/acme/crypto",
		"",
	})
}
