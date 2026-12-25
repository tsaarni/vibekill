// Package dirs selects directories by the patterns that a project writes in its
// config file.
package dirs

import (
	"fmt"
	"path"
	"strings"

	"github.com/bmatcuk/doublestar/v4"
	"go.yaml.in/yaml/v3"
)

// Patterns is a list of directories relative to the repository root, such as
// web or **/testdata. ** matches any number of directories.
type Patterns []string

// UnmarshalYAML returns an error for a pattern that is not valid or not
// relative.
func (ps *Patterns) UnmarshalYAML(n *yaml.Node) error {
	var list []string
	if err := n.Decode(&list); err != nil {
		return err
	}
	for _, p := range list {
		if p == "" || path.IsAbs(p) || !doublestar.ValidatePattern(p) {
			return fmt.Errorf("line %d: path %q is not a slash-separated pattern relative to the repository root", n.Line, p)
		}
	}
	*ps = list
	return nil
}

// Match reports whether dir or a directory above it matches one of the
// patterns. dir is relative to the repository root and has slashes. One outside
// the repository, such as ../lib, never matches.
func (ps Patterns) Match(dir string) bool {
	if dir == ".." || strings.HasPrefix(dir, "../") {
		return false
	}
	for d := dir; ; d = path.Dir(d) {
		for _, p := range ps {
			// Match fails only for a malformed pattern, which UnmarshalYAML rejects.
			if ok, _ := doublestar.Match(p, d); ok {
				return true
			}
		}
		if d == "." || d == "/" {
			return false
		}
	}
}
