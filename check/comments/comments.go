// Package comments checks that comments are present where a reader needs them
// and short everywhere else.
package comments

import (
	"strings"

	"github.com/tsaarni/vibekill"
)

// Config holds the settings of the comment checks, by check name.
type Config struct {
	Doc     DocConfig     `yaml:"doc/missing"`
	Length  LengthConfig  `yaml:"comment/length"`
	Density DensityConfig `yaml:"comment/density"`
}

// DocConfig says when a function needs a doc comment: at least Complexity,
// at least Lines, or at least ExportedLines if it is exported.
type DocConfig struct {
	Complexity    int `yaml:"complexity"`
	Lines         int `yaml:"lines"`
	ExportedLines int `yaml:"exported-lines"`
}

// LengthConfig holds the max words of a comment inside a function body.
type LengthConfig struct {
	Words int `yaml:"words"`
}

// DensityConfig holds the max comment lines per code line inside functions.
type DensityConfig struct {
	Func         float64 `yaml:"func"`
	File         float64 `yaml:"file"`
	FreeLines    int     `yaml:"free-lines"`
	FileMinLines int     `yaml:"file-min-lines"`
}

// Default returns the settings that the vibekill command uses.
func Default() Config {
	return Config{
		Doc:     DocConfig{Complexity: 20, Lines: 80, ExportedLines: 8},
		Length:  LengthConfig{Words: 25},
		Density: DensityConfig{Func: 0.25, File: 0.10, FreeLines: 2, FileMinLines: 40},
	}
}

// Checks returns the comment checks with the settings in cfg.
func Checks(cfg Config) []vibekill.Check {
	return []vibekill.Check{
		{Name: "doc/missing-package", Doc: "package has no package comment", Run: pkgDoc},
		{Name: "doc/missing-file", Doc: "file has no comment at the top that says what it is about", Run: fileDoc},
		{Name: "doc/missing", Doc: "complex, long or large exported function, or in Go an exported type, has no doc comment", Run: cfg.missing},
		{Name: "doc/wrong-name", Doc: "doc comment starts with the name of another declaration, or in Go not with its own", Run: wrongName},
		{Name: "comment/length", Doc: "comments in code are long by habit", Run: cfg.length},
		{Name: "comment/density", Doc: "too many comment lines per code line in a function or file", Run: cfg.density},
		{Name: "comment/restate", Doc: "comment only repeats the name or code next to it", Run: restate},
		{Name: "comment/separator", Doc: "banner or divider comment such as // ----- or // === Section ===", Run: separator},
	}
}

func (c Config) complex(f *vibekill.File, fn *vibekill.Func) bool {
	return !f.Test && fn.HasBody && (fn.Complexity >= c.Doc.Complexity || fn.Lines >= c.Doc.Lines)
}

func hasText(cg *vibekill.CommentGroup) bool {
	return cg != nil && strings.TrimSpace(cg.Text) != ""
}
