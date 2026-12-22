package deps_test

import (
	"strings"
	"testing"
)

// webRules are the rules that the tests of this file explain.
const webRules = `src app: features/* ui
src features/*: ui
src features/checkout: ... payments
src ui:
src payments: ui/api`

// TestExplain checks the inherited rules, the importers, the other directories
// of the same rule and a directory that no rule covers.
func TestExplain(t *testing.T) {
	dirs := map[string]bool{}
	for _, d := range strings.Fields("scripts src/app src/features/cart src/features/checkout src/payments src/ui src/ui/api") {
		dirs[d] = true
	}
	for name, want := range map[string][]string{
		"src/features/checkout": {
			"src/features/checkout may import",
			"  src/payments  .vibekill.yaml:3 (src/features/checkout)",
			"  src/ui        .vibekill.yaml:2 (src/features/*)",
			"",
			"src/features/checkout may be imported by",
			"  src/app       .vibekill.yaml:1 (src/app)",
			"  directories that no rule covers: scripts",
		},
		"src/payments": {
			"src/payments may import",
			"  src/ui/api             .vibekill.yaml:5 (src/payments)",
			"",
			"src/payments may be imported by",
			"  src/features/checkout  .vibekill.yaml:3 (src/features/checkout)",
			"  directories that no rule covers: scripts",
		},
		"src/ui/api": {
			"src/ui/api may import",
			"  other directories in src/ui  .vibekill.yaml:4 (src/ui)",
			"",
			"src/ui/api may be imported by",
			"  other directories in src/ui  .vibekill.yaml:4 (src/ui)",
			"  src/app                      .vibekill.yaml:1 (src/app)",
			"  src/features/cart            .vibekill.yaml:2 (src/features/*)",
			"  src/features/checkout        .vibekill.yaml:2 (src/features/*)",
			"  src/payments                 .vibekill.yaml:5 (src/payments)",
			"  directories that no rule covers: scripts",
		},
		"src/features": {
			"src/features may import any directory: no rule covers it",
			"",
			"src/features may be imported by",
			"  directories that no rule covers: scripts",
			"",
			"other rules cover these directories in src/features",
			"  src/features/*         .vibekill.yaml:2 (src/features/*)",
			"  src/features/checkout  .vibekill.yaml:3 (src/features/checkout)",
		},
	} {
		t.Run(name, func(t *testing.T) {
			var b strings.Builder
			if err := rules(webRules).Explain(&b, dirs, name); err != nil {
				t.Fatal(err)
			}
			check(t, strings.Split(strings.TrimSuffix(b.String(), "\n"), "\n"), want)
		})
	}
}

// TestExplainImport checks the answer and the rule that it cites.
func TestExplainImport(t *testing.T) {
	for imp, want := range map[string]string{
		"src/features/checkout src/ui":            "yes: .vibekill.yaml:2 (src/features/*) lists src/ui",
		"src/features/cart src/features/checkout": "no: src/features/cart may import src/ui\n    .vibekill.yaml:2 (src/features/*)",
		"src/ui/api src/ui":                       "yes: .vibekill.yaml:4 (src/ui) covers both, and imports inside one rule are not checked",
		"src/payments src/ui":                     "no: src/payments may import src/ui/api\n    .vibekill.yaml:5 (src/payments)",
		"docs src/ui":                             "yes: no rule covers docs, so it may import any directory",
	} {
		from, to, _ := strings.Cut(imp, " ")
		var b strings.Builder
		ok, err := rules(webRules).ExplainImport(&b, from, to)
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.TrimSpace(b.String()); got != want || ok != strings.HasPrefix(want, "yes") {
			t.Errorf("%s: got %v %q, want %q", imp, ok, got, want)
		}
	}
	if _, err := rules("src */api: \nsrc web/*:").ExplainImport(&strings.Builder{}, "src/web/api", "src/x"); err == nil {
		t.Error("two rules for src/web/api: got no error")
	}
}
