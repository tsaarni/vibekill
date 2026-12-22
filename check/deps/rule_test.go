package deps_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/tsaarni/vibekill"
	"github.com/tsaarni/vibekill/check/deps"
	"github.com/tsaarni/vibekill/lang/typescript"
)

// rules parses one rule for each line, such as "src web: ui base" for what
// web in the section src may import. The rules are at these lines of
// .vibekill.yaml.
func rules(text string) deps.Rules {
	var out deps.Rules
	for i, line := range strings.Split(strings.TrimSpace(text), "\n") {
		covers, imports, _ := strings.Cut(line, ":")
		at := strings.Fields(covers)
		pos := vibekill.Pos{File: ".vibekill.yaml", Line: i + 1}
		out = append(out, deps.Rule{Section: at[0], Dir: at[1], Imports: strings.Fields(imports), At: vibekill.Span{Start: pos, End: pos}})
	}
	return out
}

// TestRuleImports checks which imports the rules allow. In imports, "a > b"
// is an import that is allowed, and "a ! b" one that is reported.
func TestRuleImports(t *testing.T) {
	tests := []struct {
		name, rules string
		imports     []string
	}{
		{"strict layers", "src web: service\nsrc service: repository\nsrc repository:",
			[]string{"src/web > src/service", "src/service > src/repository", "src/web ! src/repository", "src/repository ! src/web"}},
		{"subdirectories", "src adapters: app domain\nsrc app: domain\nsrc domain:",
			[]string{"src/adapters/db > src/domain/user", "src/domain/user ! src/adapters/db", "src/domain/user > src/domain/order"}},
		{"one section", "src/billing invoice: tax\nsrc/billing tax:",
			[]string{"src/other > src/billing/tax", "src/billing/invoice ! src/other", "src/billing/tax ! src/billing/invoice"}},
		{"part of a directory", "modules orders: billing/api\nmodules billing:",
			[]string{"modules/orders > modules/billing/api", "modules/orders ! modules/billing/db", "modules/billing/db > modules/billing/api"}},
		{"exception", "src features/*: ui\nsrc features/checkout: ... payments\nsrc ui:\nsrc payments:",
			[]string{"src/features/checkout > src/payments", "src/features/checkout > src/ui", "src/features/cart ! src/payments", "src/features/cart ! src/features/checkout"}},
		{"replaces without inherit", "src features/*: ui\nsrc features/checkout: payments\nsrc ui:\nsrc payments:",
			[]string{"src/features/checkout > src/payments", "src/features/checkout ! src/ui"}},
		{"root files", ". cmd: . internal\n. .: internal\n. internal:",
			[]string{"cmd/x > .", ". > internal/git", ". ! cmd/x", "internal/git ! ."}},
		{"root files from a section", "check size: /.\ncheck reuse:",
			[]string{"check/size > .", "check/reuse ! .", "check/size ! lang"}},
		{"same structure in each module", "src modules: shared database\nsrc/modules/* service: ... domain\nsrc/modules/* domain:\nsrc shared:\nsrc database:",
			[]string{"src/modules/a/service > src/database", "src/modules/a/service > src/modules/a/domain", "src/modules/a/service ! src/modules/b/domain", "src/modules/a/domain ! src/database"}},
		{"wildcard and names", "apps *: log config\napps config: log\napps log:",
			[]string{"apps/a > apps/log", "apps/config > apps/log", "apps/log ! apps/config", "apps/a ! apps/b"}},
		{"path from the root", "src web: ui\nsrc ui:\nsrc log:\nsrc/web app: ... ui /src/log\nsrc/web ui: ...",
			[]string{"src/web/app > src/web/ui", "src/web/app > src/ui", "src/web/app > src/log", "src/web/ui ! src/log", "src/web/ui ! src/web/app"}},
		{"section inside a rule", "src web: shared\nsrc shared:\nsrc/web app:",
			[]string{"src/web/new > src/shared", "src/web/new ! src/web/app", "src/web/app ! src/shared"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			sources := map[string]string{}
			var want []string
			for i, im := range tt.imports {
				f := strings.Fields(im)
				up := "./" + strings.Repeat("../", len(strings.Split(f[0], "/")))
				if f[0] == "." {
					up = "./"
				}
				sources[f[0]+"/index.ts"] += fmt.Sprintf("import { x as x%d } from '%s%s/index';\n", i, up, f[2])
				sources[f[2]+"/index.ts"] += ""
				if f[1] == "!" {
					want = append(want, f[0]+" may not import "+f[2])
				}
			}
			for name := range sources {
				sources[name] += "export const x = 1;\n"
			}
			write(t, dir, sources)
			var got []string
			for _, line := range run(t, dir, typescript.New(), "dependency-rule", rules(tt.rules), nil) {
				if _, msg, ok := strings.Cut(line, ": "); ok && line[0] != '\t' {
					got = append(got, strings.TrimSuffix(msg, " (dependency-rule)"))
				}
			}
			check(t, slices.Sorted(slices.Values(got)), slices.Sorted(slices.Values(want)))
		})
	}
}

// TestRuleFinding checks the text of a finding, and that with -diff only the
// import that the change added is reported.
func TestRuleFinding(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, map[string]string{
		"src/web/page.ts":   "import { save } from '../db/save';\nexport const page = save;\n",
		"src/cart/price.ts": "export const price = 1;\n",
		"src/db/save.ts":    "export const save = 1;\n",
	})
	commit(t, dir)
	write(t, dir, map[string]string{
		"src/cart/price.ts": "import { save } from '../db/save';\nexport const price = save;\n",
	})
	rs := rules("src web: cart\nsrc cart:\nsrc db:")
	cart := []string{
		"src/cart/price.ts:1:10: src/cart may not import src/db (dependency-rule)",
		"\trule: .vibekill.yaml:2: src/cart may import nothing",
		"\tuses: save (src/db/save.ts:1)",
		"\tfix: move save from src/db to a directory that src/cart may import, or let the caller pass it in",
	}
	check(t, run(t, dir, typescript.New(), "dependency-rule", rs, nil), append(cart[:4:4],
		"src/web/page.ts:1:10: src/web may not import src/db (dependency-rule)",
		"\trule: .vibekill.yaml:1: src/web may import src/cart",
		"\tuses: save (src/db/save.ts:1)",
		"\tfix: move save from src/db to a directory that src/web may import, or let the caller pass it in",
	))
	check(t, run(t, dir, typescript.New(), "dependency-rule", rs, changedSinceHEAD(t)), cart)
}

// TestRulePaths checks that in git a path that matches no directory is
// reported, and that a directory without code or that git ignores counts.
func TestRulePaths(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, map[string]string{
		"src/web/a.ts":     "export const a = 1;\n",
		"docs/notes/n.md":  "No code here.\n",
		".gitignore":       "gen/\n",
		"src/gen/gen.ts":   "export const gen = 1;\n",
		"src/shared/s.ts":  "export const s = 1;\n",
		"src/other/oth.ts": "export const o = 1;\n",
	})
	commit(t, dir)
	rs := rules("src web: shraed gen /docs/notes ...\nsrc wbe: shared")
	check(t, run(t, dir, typescript.New(), "dependency-rule", rs, nil), []string{
		".vibekill.yaml:1: src/shraed matches no directory (dependency-rule)",
		".vibekill.yaml:2: src/wbe matches no directory (dependency-rule)",
	})
}

// TestRuleAmbiguous checks that two rules for a directory of which neither is
// more specific are reported, unless a third one decides.
func TestRuleAmbiguous(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, map[string]string{
		"src/a/api/x.ts": "export const x = 1;\n",
		"src/b/api/y.ts": "export const y = 1;\n",
	})
	rs := rules("src */api:\nsrc a/*:\nsrc b/*:\nsrc b/api:")
	check(t, run(t, dir, typescript.New(), "dependency-rule", rs, nil), []string{
		".vibekill.yaml:2: src/a/* and src/*/api at line 1 are both for src/a/api: add a line for src/a/api (dependency-rule)",
	})

	// The two rules can also be reached through "...", from two directories.
	write(t, dir, map[string]string{
		"src/a/api/sub/x.ts":      "export const x = 1;\n",
		"src/a/api/sub/deep/y.ts": "export const y = 1;\n",
	})
	rs = rules("src */api:\nsrc a/*:\nsrc/a/api .:\nsrc/a/api sub: ...")
	check(t, run(t, dir, typescript.New(), "dependency-rule", rs, nil), []string{
		".vibekill.yaml:2: src/a/* and src/*/api at line 1 are both for src/a/api: add a line for src/a/api (dependency-rule)",
	})
}

// TestUnlistedDir checks that directories without a rule in the innermost
// section are reported once for each section, and with -diff only new ones.
func TestUnlistedDir(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, map[string]string{
		"src/web/app/a.ts":      "export const a = 1;\n",
		"src/web/old/deep/o.ts": "export const o = 1;\n",
		"src/web/w.ts":          "export const w = 1;\n",
		"src/model/jpa/j.ts":    "export const j = 1;\n",
		"src/model/xml/x.ts":    "export const x = 1;\n",
		"tools/t.ts":            "export const t = 1;\n",
	})
	commit(t, dir)
	rs := rules("src web:\nsrc model/jpa:\nsrc/web app:")
	check(t, run(t, dir, typescript.New(), "unlisted-dir", rs, nil), []string{
		".vibekill.yaml:1: 1 directory has no line in section src of the import rules: src/model/xml (unlisted-dir)",
		".vibekill.yaml:3: 1 directory has no line in section src/web of the import rules: src/web/old (unlisted-dir)",
	})
	write(t, dir, map[string]string{"src/web/new/n.ts": "export const n = 1;\n"})
	check(t, run(t, dir, typescript.New(), "unlisted-dir", rs, changedSinceHEAD(t)), []string{
		"src/web/new/n.ts:1:1: 1 directory has no line in section src/web of the import rules: src/web/new (unlisted-dir)",
	})
}

// TestUnlistedDirCovered checks that a directory is not reported when a rule
// of another section covers a path inside the innermost section.
func TestUnlistedDirCovered(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, map[string]string{
		"modules/orders/billing/b.ts": "export const b = 1;\n",
		"web/features/cart/c.ts":      "export const c = 1;\n",
		"web/features/checkout/c.ts":  "export const c = 1;\n",
	})
	rs := rules("modules/* api:\nmodules/orders billing:\nweb features/*:\nweb/features checkout: ...")
	check(t, run(t, dir, typescript.New(), "unlisted-dir", rs, nil), nil)
}

func TestRulesValidate(t *testing.T) {
	tests := []struct{ name, rules, want string }{
		{"section with slash", "/src web:", `line 1: section "/src" is not a path`},
		{"dir with dots", "src ../web:", `line 1: "../web" is not a path relative to src`},
		{"double star", "src web/**:", `"web/**" is not a path`},
		{"trailing slash", "src web: ui/", `"ui/" is not a path`},
		{"bad pattern", "src [a:", `"[a" is not a path`},
		{"same directory in two sections", "src web/ui:\nsrc/web ui:", "line 2: src/web/ui already has a rule at line 1"},
		{"valid", ". .: ...\n. src: /. /docs\nsrc *: . a/*\nsrc/* .:", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := rules(tt.rules).Validate()
			if tt.want == "" && err != nil || tt.want != "" && (err == nil || !strings.Contains(err.Error(), tt.want)) {
				t.Errorf("got error %v, want %q", err, tt.want)
			}
		})
	}
}
