// Package patterns reports code patterns that make code harder to read or hide a problem.
package patterns

import (
	"strings"

	"github.com/tsaarni/vibekill"
)

// Config holds the settings of the pattern checks, by check name.
type Config struct {
	Clump     ClumpConfig     `yaml:"pattern/param-clump"`
	EmptyArgs EmptyArgsConfig `yaml:"pattern/empty-args"`
	Condition ConditionConfig `yaml:"pattern/long-condition"`
}

// ConditionConfig holds the max terms joined by logical operators in one
// expression.
type ConditionConfig struct {
	Terms int `yaml:"terms"`
}

// ClumpConfig says when shared parameters are a clump: at least Params
// parameter types shared by at least Funcs functions.
type ClumpConfig struct {
	Params int `yaml:"params"`
	Funcs  int `yaml:"funcs"`
}

// EmptyArgsConfig says when a call has too many empty arguments: at least
// Empty of at least Args.
type EmptyArgsConfig struct {
	Args  int `yaml:"args"`
	Empty int `yaml:"empty"`
}

// Default returns the settings that apply if the project does not change them,
// such as how many functions must share parameters before they are reported.
func Default() Config {
	return Config{Clump: ClumpConfig{Params: 4, Funcs: 5}, EmptyArgs: EmptyArgsConfig{Args: 5, Empty: 2}, Condition: ConditionConfig{Terms: 4}}
}

// Checks returns the pattern checks with the settings in cfg. Each reports
// every instance it finds.
func Checks(cfg Config) []vibekill.Check {
	return []vibekill.Check{
		{Name: "pattern/getter", Doc: "method named GetX that only returns a field", Needs: vibekill.Getters, Run: getter},
		{Name: "pattern/pass-through", Doc: "function that only calls another with the same arguments", Run: passThrough},
		{Name: "pattern/single-use-func", Doc: "short unexported function called from one place only, which could be inlined", Run: singleUseFunc},
		{Name: "pattern/one-impl-interface", Doc: "interface with one implementation", Needs: vibekill.Interfaces, Repo: true, Run: oneImplInterface},
		{Name: "pattern/empty-type-methods", Doc: "empty struct or class with methods, used as a namespace", Repo: true, Run: emptyTypeMethods},
		{Name: "pattern/long-condition", Doc: "boolean expression joining many terms, which a named function would explain", Run: cfg.Condition.longCondition},
		{Name: "pattern/literal-constructor", Doc: "unexported newX function that only returns a literal", Needs: vibekill.LiteralConstructors, Run: literalConstructor},
		{Name: "pattern/param-clump", Doc: "functions that share a group of parameter types, which belong in one type", Repo: true, Run: cfg.Clump.paramClump},
		{Name: "pattern/empty-args", Doc: "call passes several nil, null or undefined arguments to a long parameter list", Repo: true, Run: cfg.EmptyArgs.emptyArgs},
		{Name: "pattern/util-package", Doc: "package or module named util, helper, common, misc or similar", Run: utilPackage},
		{Name: "error/log-and-return", Doc: "error is logged and also returned or rethrown, so it gets reported twice", Run: idiom(vibekill.LoggedAndPassedOn, "error is both logged and passed on: pass it on, and log it only where it is handled")},
		{Name: "error/failed-to", Doc: "error message wrapped as \"failed to ...\", which piles up when wrapped", Run: idiom(vibekill.FailedToMessage, `error message starts with "failed to": say only what was being done, such as "open config"`)},
		{Name: "error/blank-err", Doc: "error assigned to _ and ignored", Needs: vibekill.DiscardedErrors, Run: idiom(vibekill.DiscardedError, "error is discarded with _ = err: handle it or return it")},
		{Name: "error/empty-catch", Doc: "catch block swallows error without handling it", Needs: vibekill.EmptyCatches, Run: idiom(vibekill.EmptyCatch, "caught error is ignored: handle it or rethrow it")},
		{Name: "bypass/nolint", Doc: "linter or typechecker silenced with a directive comment", Run: idiom(vibekill.SilencedLinter, "linter is silenced by %s: fix what it reports")},
		{Name: "bypass/skip-test", Doc: "test skipped instead of fixed", Run: idiom(vibekill.SkippedTest, "test is skipped: fix it or delete it")},
		{Name: "error/recover", Doc: "panic swallowed with recover", Needs: vibekill.RecoveredPanics, Run: idiom(vibekill.RecoveredPanic, "panic is recovered: return an error instead, unless this is a crash boundary")},
	}
}

func idiom(kind vibekill.IdiomKind, msg string) func(*vibekill.Pass) {
	return func(p *vibekill.Pass) {
		for _, f := range p.Files {
			for _, i := range f.Idioms {
				if i.Kind == kind {
					p.Report(i.Span, "%s", strings.ReplaceAll(msg, "%s", f.Text(i.Span)))
				}
			}
		}
	}
}
