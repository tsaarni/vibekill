// Package comments checks that comments are present where a reader needs them
// and short everywhere else.
package comments

import (
	"strings"

	"github.com/tsaarni/vibekill"
)

// Config holds the settings of the comment checks, by check name.
type Config struct {
	Doc     DocConfig     `yaml:"doc"`
	Length  LengthConfig  `yaml:"comment-length"`
	Density DensityConfig `yaml:"comment-density"`
}

// DocConfig says when a function needs a doc comment: at least Complexity,
// at least Lines, or at least ExportedLines if it is exported.
type DocConfig struct {
	Complexity    int `yaml:"complexity"`
	Lines         int `yaml:"lines"`
	ExportedLines int `yaml:"exported-lines"`
}

// LengthConfig holds the max words of a comment by its place.
type LengthConfig struct {
	Doc        int `yaml:"doc"`
	ComplexDoc int `yaml:"complex-doc"`
	PackageDoc int `yaml:"package-doc"`
	Body       int `yaml:"body"`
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
		Length:  LengthConfig{Doc: 30, ComplexDoc: 60, PackageDoc: 80, Body: 25},
		Density: DensityConfig{Func: 0.25, File: 0.10, FreeLines: 2, FileMinLines: 40},
	}
}

// Checks returns the comment checks with the settings in cfg.
func Checks(cfg Config) []vibekill.Check {
	return []vibekill.Check{
		{Name: "package-doc", Doc: "package has no package comment", Run: pkgDoc},
		{Name: "doc", Doc: "complex, long or large exported function has no doc comment", Run: cfg.doc},
		{Name: "comment-length", Doc: "comment has more words than the limit for its place", Run: cfg.length},
		{Name: "comment-density", Doc: "too many comment lines per code line in a function or file", Run: cfg.density},
		{Name: "restate", Doc: "comment only repeats the name or code next to it", Run: restate},
		{Name: "separator", Doc: "banner or divider comment such as // ----- or // === Section ===", Run: separator},
	}
}

func (c Config) complex(f *vibekill.File, fn *vibekill.Func) bool {
	return !f.Test && fn.HasBody && (fn.Complexity >= c.Doc.Complexity || fn.Lines >= c.Doc.Lines)
}

func hasText(cg *vibekill.CommentGroup) bool {
	return cg != nil && strings.TrimSpace(cg.Text) != ""
}
