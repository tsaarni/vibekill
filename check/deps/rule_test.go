package deps_test

import (
	"strings"
	"testing"

	"github.com/tsaarni/vibekill"
	"github.com/tsaarni/vibekill/check/deps"
	"github.com/tsaarni/vibekill/lang/java"
	"github.com/tsaarni/vibekill/lang/typescript"
)

// at returns a note at line of .vibekill.yaml with reason.
func at(line int, reason string) deps.Note {
	pos := vibekill.Pos{File: ".vibekill.yaml", Line: line}
	return deps.Note{Reason: reason, At: vibekill.Span{Start: pos, End: pos}}
}

// shopLayers are layers of a shop, where cmd/shop must go through the closed
// layer service and the features do not depend on each other.
var shopLayers = deps.Config{Rule: deps.RuleConfig{Layers: []deps.Layer{
	{Name: "cli", Paths: []string{"cmd/*"}},
	{Name: "features", Paths: []string{"features/*"}, Independent: true, Note: at(4, "Each feature can be removed alone.")},
	{Name: "service", Paths: []string{"service"}, Closed: true},
	{Name: "shared", Paths: []string{"shared"}},
}}}

func TestRuleLayers(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, map[string]string{
		"cmd/shop/main.ts":         "import { serve } from '../../service/api';\nimport { money } from '../../shared/money';\nexport const name = 'shop';\nserve(money);\n",
		"features/billing/bill.ts": "import { order } from '../orders/order';\nexport const bill = () => order();\n",
		"features/orders/order.ts": "import { serve } from '../../service/api';\nexport const order = () => serve(1);\n",
		"service/api.ts":           "import { money } from '../shared/money';\nexport const serve = (x: number) => x + money;\n",
		"shared/money.ts":          "import { round } from '../tools/round';\nexport const money = round(1);\n",
		"tools/round.ts":           "import { name } from '../cmd/shop/main';\nexport const round = (x: number) => name.length + x;\n",
	})
	check(t, run(t, dir, typescript.New(), "dependency-rule", shopLayers, nil), []string{
		"cmd/shop/main.ts:2:10: cmd/shop (layer cli) depends on shared (layer shared) and skips the closed layer service (dependency-rule)",
		"\tuses: money (shared/money.ts:2)",
		"\tfix: move money from shared to layer service, or let the caller pass it in",
		"\tallowed: cmd/shop may depend on features/*, service",
		"features/billing/bill.ts:1:10: features/billing depends on features/orders, and both are in the independent layer features (dependency-rule)",
		"\trule: .vibekill.yaml:4: Each feature can be removed alone.",
		"\tuses: order (features/orders/order.ts:2)",
		"\tfix: move order from features/orders to a lower layer, or let the caller pass it in",
		"\tallowed: features/billing may depend on service",
		"shared/money.ts:1:10: shared (layer shared) depends on cmd/shop in the higher layer cli through tools (dependency-rule)",
		"\tpath: shared -> tools (1 file) -> cmd/shop (1 file)",
		"\tuses: round (tools/round.ts:2)",
		"\tfix: move round from tools to layer shared or lower, or let the caller pass it in",
	})
}

// TestRuleLayersDiff checks that with -diff a dependency through a directory
// in no layer is reported at the import that the change added.
func TestRuleLayersDiff(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, map[string]string{
		"cmd/shop/main.ts": "export const name = 'shop';\n",
		"shared/money.ts":  "import { round } from '../tools/round';\nexport const money = round(1);\n",
		"tools/round.ts":   "export const round = (x: number) => x;\n",
	})
	commit(t, dir)
	write(t, dir, map[string]string{
		"tools/round.ts": "import { name } from '../cmd/shop/main';\nexport const round = (x: number) => name.length + x;\n",
	})
	check(t, run(t, dir, typescript.New(), "dependency-rule", shopLayers, changedSinceHEAD(t)), []string{
		"tools/round.ts:1:10: shared (layer shared) depends on cmd/shop in the higher layer cli through tools (dependency-rule)",
		"\tpath: shared -> tools (1 file) -> cmd/shop (1 file)",
		"\tuses: round (tools/round.ts:2)",
		"\tfix: move round from tools to layer shared or lower, or let the caller pass it in",
	})
}

func TestRuleRules(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, map[string]string{
		"core/core.ts": "import { useState } from 'react';\nimport { view } from '../ui/view';\nimport { x } from '../lib/x';\nimport { y } from '../other/y';\nexport const c = () => [useState, view, x, y];\n",
		"ui/view.ts":   "import { useState } from 'react';\nexport const view = useState;\n",
		"lib/x.ts":     "export const x = 1;\n",
		"other/y.ts":   "export const y = 1;\n",
	})
	cfg := deps.Config{Rule: deps.RuleConfig{Rules: []deps.Rule{
		{To: []string{"react/**"}, UsedOnlyBy: []string{"ui/**"}, Note: at(3, "Only the UI renders.")},
		{From: []string{"core"}, MustNotDependOn: []string{"ui"}},
		{From: []string{"core"}, DependsOnlyOn: []string{"lib"}, Note: deps.Note{Fix: "Pass it in from the caller."}},
	}}}
	check(t, run(t, dir, typescript.New(), "dependency-rule", cfg, nil), []string{
		"core/core.ts:1:10: core depends on react, which is used only by ui/** (dependency-rule)",
		"\trule: .vibekill.yaml:3: Only the UI renders.",
		"\tuses: useState",
		"\tfix: move the code that uses react to ui/**",
		"core/core.ts:2:10: core depends on ui, which is not one of the directories it may depend on (dependency-rule)",
		"\tuses: view (ui/view.ts:2)",
		"\tfix: Pass it in from the caller.",
		"\tallowed: core may depend on lib",
		"core/core.ts:2:10: core depends on ui, which it must not depend on (dependency-rule)",
		"\tuses: view (ui/view.ts:2)",
		"\tfix: move view from ui to a directory that core may depend on, or let the caller pass it in",
		"core/core.ts:4:10: core depends on other, which is not one of the directories it may depend on (dependency-rule)",
		"\tuses: y (other/y.ts:1)",
		"\tfix: Pass it in from the caller.",
		"\tallowed: core may depend on lib",
	})
}

// TestRuleJava checks that Java packages are matched with slashes, printed
// with dots, and that a path written with dots is reported.
func TestRuleJava(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, map[string]string{
		"src/com/acme/order/Order.java": "package com.acme.order;\n\nimport java.sql.Connection;\nimport java.util.List;\n\npublic class Order { Connection c; List<String> l; }\n",
	})
	cfg := deps.Config{Rule: deps.RuleConfig{Rules: []deps.Rule{
		{To: []string{"java/sql/**"}, UsedOnlyBy: []string{"src/com/acme/db"}, Note: at(3, "")},
		{To: []string{"java.util.**"}, UsedOnlyBy: []string{"src/com/acme/db"}, Note: at(5, "")},
	}}}
	check(t, run(t, dir, java.New(), "dependency-rule", cfg, nil), []string{
		".vibekill.yaml:5: java.util.** matches no directory or import: write Java packages with slashes, such as java/util/** (dependency-rule)",
		"src/com/acme/order/Order.java:3:1: src/com/acme/order depends on java.sql, which is used only by src/com/acme/db (dependency-rule)",
		"\trule: .vibekill.yaml:3",
		"\tuses: Connection",
		"\tfix: move the code that uses java.sql to src/com/acme/db",
	})
}

// TestRulePaths checks that in git a path that names only directories and
// matches none is reported once, that a directory that git ignores counts,
// and that a path that may name an import is not reported.
func TestRulePaths(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, map[string]string{
		"lang/go/parse.ts":    "export const parse = 1;\n",
		"check/size/size.ts":  "export const size = 1;\n",
		"docs/notes/notes.md": "No code here.\n",
		".gitignore":          "gen/\n",
		"gen/gen.ts":          "export const gen = 1;\n",
	})
	commit(t, dir)
	cfg := deps.Config{Rule: deps.RuleConfig{
		Layers: []deps.Layer{
			{Name: "checks", Paths: []string{"chek/*"}, Note: at(3, "")},
			{Name: "docs", Paths: []string{"docs/**"}, Note: at(5, "")},
			{Name: "generated", Paths: []string{"gen"}, Note: at(6, "")},
		},
		Rules: []deps.Rule{{To: []string{"lang/**", "reactt/**"}, UsedOnlyBy: []string{"lang/**", "web/**"}, Note: at(7, "")}},
	}}
	check(t, run(t, dir, typescript.New(), "dependency-rule", cfg, nil), []string{
		".vibekill.yaml:3: chek/* matches no directory (dependency-rule)",
		".vibekill.yaml:7: web/** matches no directory: correct the path, or remove the entry if it names a package, because used-only-by takes only directories (dependency-rule)",
	})
}

// TestRulePathsDiff checks that with -diff a path that matches no directory
// is reported when any line of its layer changed, not only the first.
func TestRulePathsDiff(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, map[string]string{
		"check/size/size.ts": "export const size = 1;\n",
		".vibekill.yaml":     "layers:\n  - name: checks\n    paths: [check/*]\n",
	})
	commit(t, dir)
	write(t, dir, map[string]string{".vibekill.yaml": "layers:\n  - name: checks\n    paths: [chek/*]\n"})
	note := at(2, "")
	note.At.End.Line = 3
	cfg := deps.Config{Rule: deps.RuleConfig{Layers: []deps.Layer{{Name: "checks", Paths: []string{"chek/*"}, Note: note}}}}
	check(t, run(t, dir, typescript.New(), "dependency-rule", cfg, changedSinceHEAD(t)), []string{
		".vibekill.yaml:2: chek/* matches no directory (dependency-rule)",
	})
}

func TestRuleValidate(t *testing.T) {
	tests := []struct {
		name string
		cfg  deps.RuleConfig
		want string
	}{
		{"layer without name", deps.RuleConfig{Layers: []deps.Layer{{Paths: []string{"a"}, Note: at(2, "")}}}, "line 2: a layer needs a name"},
		{"layer twice", deps.RuleConfig{Layers: []deps.Layer{{Name: "a", Paths: []string{"a"}}, {Name: "a", Paths: []string{"b"}, Note: at(4, "")}}}, "line 4: layer a is defined twice"},
		{"layer without paths", deps.RuleConfig{Layers: []deps.Layer{{Name: "a"}}}, "line 0: layer a needs paths"},
		{"bad path", deps.RuleConfig{Layers: []deps.Layer{{Name: "a", Paths: []string{"a/[b"}}}}, `path "a/[b" is not a slash-separated pattern`},
		{"dot in path", deps.RuleConfig{Layers: []deps.Layer{{Name: "a", Paths: []string{"./a"}}}}, `path "./a" is not`},
		{"no from or to", deps.RuleConfig{Rules: []deps.Rule{{UsedOnlyBy: []string{"a"}}}}, "a rule needs either from or to"},
		{"from and to", deps.RuleConfig{Rules: []deps.Rule{{From: []string{"a"}, To: []string{"b"}}}}, "a rule needs either from or to"},
		{"from with two lists", deps.RuleConfig{Rules: []deps.Rule{{From: []string{"a"}, DependsOnlyOn: []string{"b"}, MustNotDependOn: []string{"c"}}}}, "a rule with from needs either"},
		{"to with from list", deps.RuleConfig{Rules: []deps.Rule{{To: []string{"a"}, UsedOnlyBy: []string{"b"}, MustNotDependOn: []string{"c"}}}}, "a rule with to needs used-only-by"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.cfg.Validate()
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("got error %v, want %q", err, tt.want)
			}
		})
	}
	ok := deps.RuleConfig{
		Layers: []deps.Layer{{Name: "model", Paths: []string{".", "lang/*", "**/x"}}},
		Rules:  []deps.Rule{{To: []string{"github.com/a/b/**"}, UsedOnlyBy: []string{"lang/**"}}, {From: []string{"a"}, DependsOnlyOn: []string{"b"}}},
	}
	if err := ok.Validate(); err != nil {
		t.Errorf("valid config: %v", err)
	}
}
