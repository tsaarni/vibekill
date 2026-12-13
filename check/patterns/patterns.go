// Package patterns reports code patterns that agents tend to overuse.
package patterns

import "github.com/tsaarni/vibekill"

// Config holds the settings of the pattern checks, by check name.
type Config struct {
	Clump ClumpConfig `yaml:"param-clump"`
}

// ClumpConfig says when shared parameters are a clump: at least Params
// parameter types shared by at least Funcs functions.
type ClumpConfig struct {
	Params int `yaml:"params"`
	Funcs  int `yaml:"funcs"`
}

// Default returns the settings that the vibekill command uses.
func Default() Config {
	return Config{Clump: ClumpConfig{Params: 4, Funcs: 5}}
}

// Checks returns the pattern checks with the settings in cfg. Each reports
// every instance it finds.
func Checks(cfg Config) []vibekill.Check {
	return []vibekill.Check{
		{Name: "getter", Doc: "method named GetX that only returns a field", Run: getter},
		{Name: "pass-through", Doc: "function that only calls another with the same arguments", Run: passThrough},
		{Name: "single-use-func", Doc: "short unexported function called from one place only, which could be inlined", Run: singleUseFunc},
		{Name: "one-impl-interface", Doc: "interface with one implementation", Repo: true, Run: oneImplInterface},
		{Name: "empty-type-methods", Doc: "empty struct or class with methods, used as a namespace", Repo: true, Run: emptyTypeMethods},
		{Name: "literal-constructor", Doc: "unexported newX function that only returns a struct literal", Run: literalConstructor},
		{Name: "param-clump", Doc: "functions that share a group of parameter types, which belong in one struct", Repo: true, Run: cfg.Clump.paramClump},
		{Name: "util-package", Doc: "package or module named util, helper, common, misc or similar", Run: utilPackage},
		{Name: "log-and-return", Doc: "error is logged and also returned or rethrown, so it gets reported twice", Run: langCheck("log-and-return")},
		{Name: "failed-to", Doc: "error message wrapped as \"failed to ...\", which piles up when wrapped", Run: langCheck("failed-to")},
		{Name: "blank-err", Doc: "error assigned to _ and ignored", Run: langCheck("blank-err")},
		{Name: "empty-catch", Doc: "catch block swallows error without handling it", Run: langCheck("empty-catch")},
		{Name: "nolint", Doc: "linter or typechecker silenced with a directive comment", Run: langCheck("nolint")},
		{Name: "skip-test", Doc: "test skipped instead of fixed", Run: langCheck("skip-test")},
		{Name: "recover", Doc: "panic swallowed with recover", Run: langCheck("recover")},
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
