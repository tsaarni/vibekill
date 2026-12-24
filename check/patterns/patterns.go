// Package patterns reports code patterns that agents tend to overuse.
package patterns

import "github.com/tsaarni/vibekill"

// Config holds the settings of the pattern checks, by check name.
type Config struct {
	Clump     ClumpConfig     `yaml:"pattern/param-clump"`
	EmptyArgs EmptyArgsConfig `yaml:"pattern/empty-args"`
	Condition ConditionConfig `yaml:"pattern/long-condition"`
}

// ConditionConfig holds the max terms joined by && or || in one expression.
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

// Default returns the settings that the vibekill command uses.
func Default() Config {
	return Config{Clump: ClumpConfig{Params: 4, Funcs: 5}, EmptyArgs: EmptyArgsConfig{Args: 5, Empty: 2}, Condition: ConditionConfig{Terms: 4}}
}

// Checks returns the pattern checks with the settings in cfg. Each reports
// every instance it finds.
func Checks(cfg Config) []vibekill.Check {
	return []vibekill.Check{
		{Name: "pattern/getter", Doc: "method named GetX that only returns a field", Run: getter},
		{Name: "pattern/pass-through", Doc: "function that only calls another with the same arguments", Run: passThrough},
		{Name: "pattern/single-use-func", Doc: "short unexported function called from one place only, which could be inlined", Run: singleUseFunc},
		{Name: "pattern/one-impl-interface", Doc: "interface with one implementation", Repo: true, Run: oneImplInterface},
		{Name: "pattern/empty-type-methods", Doc: "empty struct or class with methods, used as a namespace", Repo: true, Run: emptyTypeMethods},
		{Name: "pattern/long-condition", Doc: "boolean expression joining many terms with && or ||, which a named function would explain", Run: cfg.Condition.longCondition},
		{Name: "pattern/literal-constructor", Doc: "unexported newX function that only returns a struct literal", Run: literalConstructor},
		{Name: "pattern/param-clump", Doc: "functions that share a group of parameter types, which belong in one struct", Repo: true, Run: cfg.Clump.paramClump},
		{Name: "pattern/empty-args", Doc: "call passes several nil, null or undefined arguments to a long parameter list", Repo: true, Run: cfg.EmptyArgs.emptyArgs},
		{Name: "pattern/util-package", Doc: "package or module named util, helper, common, misc or similar", Run: utilPackage},
		{Name: "error/log-and-return", Doc: "error is logged and also returned or rethrown, so it gets reported twice", Run: langCheck("error/log-and-return")},
		{Name: "error/failed-to", Doc: "error message wrapped as \"failed to ...\", which piles up when wrapped", Run: langCheck("error/failed-to")},
		{Name: "error/blank-err", Doc: "error assigned to _ and ignored", Run: langCheck("error/blank-err")},
		{Name: "error/empty-catch", Doc: "catch block swallows error without handling it", Run: langCheck("error/empty-catch")},
		{Name: "bypass/nolint", Doc: "linter or typechecker silenced with a directive comment", Run: langCheck("bypass/nolint")},
		{Name: "bypass/skip-test", Doc: "test skipped instead of fixed", Run: langCheck("bypass/skip-test")},
		{Name: "error/recover", Doc: "panic swallowed with recover", Run: langCheck("error/recover")},
	}
}

func langCheck(name string) func(*vibekill.Pass) {
	return func(p *vibekill.Pass) {
		for _, f := range p.Files {
			for _, lf := range f.LangFindings {
				if lf.Check == name {
					p.Report(lf.Span, "%s", lf.Msg)
				}
			}
		}
	}
}
