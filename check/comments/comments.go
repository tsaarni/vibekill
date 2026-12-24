// Package comments checks that comments are present where a reader needs them
// and short everywhere else.
package comments

import (
	"strings"

	"github.com/tsaarni/vibekill"
)

// Config holds the settings of the comment checks, by check name.
type Config struct {
	Missing  MissingConfig  `yaml:"comment/missing"`
	Unneeded UnneededConfig `yaml:"comment/unneeded"`
	TooLong  TooLongConfig  `yaml:"comment/too-long"`
	TooMany  TooManyConfig  `yaml:"comment/too-many"`
}

// MissingConfig says when a function needs a doc comment: at least Complexity,
// at least Lines, or at least ExportedLines if it is exported.
type MissingConfig struct {
	Complexity    int `yaml:"complexity"`
	Lines         int `yaml:"lines"`
	ExportedLines int `yaml:"exported-lines"`
}

// UnneededConfig says when a function is simple: fewer than Lines lines and a
// complexity below Complexity.
type UnneededConfig struct {
	Lines      int `yaml:"lines"`
	Complexity int `yaml:"complexity"`
}

// TooLongConfig holds the max words of a comment inside a function body.
type TooLongConfig struct {
	Words int `yaml:"words"`
}

// TooManyConfig holds the max comment lines per code line inside functions.
type TooManyConfig struct {
	Func         float64 `yaml:"func"`
	File         float64 `yaml:"file"`
	FreeLines    int     `yaml:"free-lines"`
	FileMinLines int     `yaml:"file-min-lines"`
}

// Default returns the settings that the vibekill command uses.
func Default() Config {
	return Config{
		Missing:  MissingConfig{Complexity: 20, Lines: 80, ExportedLines: 8},
		Unneeded: UnneededConfig{Lines: 20, Complexity: 8},
		TooLong:  TooLongConfig{Words: 25},
		TooMany:  TooManyConfig{Func: 0.25, File: 0.10, FreeLines: 2, FileMinLines: 40},
	}
}

// Checks returns the comment checks with the settings in cfg.
func Checks(cfg Config) []vibekill.Check {
	return []vibekill.Check{
		{Name: "comment/missing-on-package", Doc: "package has no package comment", Run: missingOnPackage},
		{Name: "comment/missing-on-file", Doc: "file has no comment at the top that says what it is about", Run: missingOnFile},
		{Name: "comment/missing", Doc: "complex, long or large exported function, or in Go an exported type, has no comment above it", Run: cfg.missing},
		{Name: "comment/unneeded", Doc: "comment above a simple function that is not exported", Run: cfg.unneeded},
		{Name: "comment/wrong-name", Doc: "comment above a function or type starts with another name, or in Go not with its own", Run: wrongName},
		{Name: "comment/too-long", Doc: "comments in code are long by habit", Run: cfg.tooLong},
		{Name: "comment/too-many", Doc: "too many comment lines per code line in a function or file", Run: cfg.tooMany},
		{Name: "comment/repeats-code", Doc: "comment only repeats the name or code next to it", Run: repeatsCode},
		{Name: "comment/divider", Doc: "banner or divider comment such as // ----- or // === Section ===", Run: divider},
	}
}

func (c Config) complex(f *vibekill.File, fn *vibekill.Func) bool {
	return !f.Test && fn.HasBody && (fn.Complexity >= c.Missing.Complexity || fn.Lines >= c.Missing.Lines)
}

func hasText(cg *vibekill.CommentGroup) bool {
	return cg != nil && strings.TrimSpace(cg.Text) != ""
}
