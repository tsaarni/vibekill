// Package paths selects parts of a repository by the paths that a project writes
// in its config file.
package paths

import (
	"fmt"
	"path"
	"strings"

	"github.com/bmatcuk/doublestar/v4"
	"go.yaml.in/yaml/v3"
)

// Filter selects directories by their path relative to the repository root. The
// zero value selects everything.
type Filter struct {
	// Paths limits the selection to these directories. Empty selects all.
	Paths []Pattern `yaml:"paths"`
	// SkipPaths leaves out these directories, also if Paths has them.
	SkipPaths []Pattern `yaml:"skip-paths"`
}

// IsZero reports whether the filter selects everything because it has no paths.
func (f Filter) IsZero() bool {
	return len(f.Paths)+len(f.SkipPaths) == 0
}

// Selects reports whether the filter selects dir, which is relative to the
// repository root and has slashes. A directory outside the repository, such as
// ../lib, matches no pattern.
func (f Filter) Selects(dir string) bool {
	return (len(f.Paths) == 0 || match(f.Paths, dir)) && !match(f.SkipPaths, dir)
}

// Pattern is a directory with everything below it, such as web or **/testdata.
// ** matches any number of directories.
type Pattern string

// UnmarshalYAML returns an error for a pattern that is not valid or not
// relative.
func (p *Pattern) UnmarshalYAML(n *yaml.Node) error {
	if n.Value == "" || path.IsAbs(n.Value) || !doublestar.ValidatePattern(n.Value) {
		return fmt.Errorf("line %d: path %q is not a slash-separated pattern relative to the repository root", n.Line, n.Value)
	}
	*p = Pattern(n.Value)
	return nil
}

func match(ps []Pattern, dir string) bool {
	if dir == ".." || strings.HasPrefix(dir, "../") {
		return false
	}
	for d := dir; ; d = path.Dir(d) {
		for _, p := range ps {
			// Match fails only for a malformed pattern, which UnmarshalYAML rejects.
			if ok, _ := doublestar.Match(string(p), d); ok {
				return true
			}
		}
		if d == "." || d == "/" {
			return false
		}
	}
}
