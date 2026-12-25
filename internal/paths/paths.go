// Package paths defines how a project writes paths in its config file, and
// selects parts of the repository by them.
package paths

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/bmatcuk/doublestar/v4"
	"go.yaml.in/yaml/v3"
)

// Filter selects files by their path relative to the repository root. The zero
// value selects everything.
type Filter struct {
	// Paths limits the selection to these files and directories. Empty selects
	// all.
	Paths []Pattern `yaml:"paths"`
	// SkipPaths leaves out these files and directories, also if Paths has them.
	SkipPaths []Pattern `yaml:"skip-paths"`
}

// IsZero reports whether the filter selects everything because it has no paths.
func (f Filter) IsZero() bool {
	return len(f.Paths)+len(f.SkipPaths) == 0
}

// Selects reports whether the filter selects file, which is relative to the
// repository root and has slashes. A file outside the repository, such as
// ../lib/a.go, matches no pattern.
func (f Filter) Selects(file string) bool {
	return (len(f.Paths) == 0 || match(f.Paths, file)) && !match(f.SkipPaths, file)
}

// Exist returns an error for the first path of the filter that is not in the
// repository at root, as it is probably misspelled. Paths with * are not
// checked.
func (f Filter) Exist(root string) error {
	for _, p := range slices.Concat(f.Paths, f.SkipPaths) {
		if strings.Contains(p.Text, "*") {
			continue
		}
		if _, err := os.Stat(filepath.Join(root, p.Text)); err != nil {
			return fmt.Errorf("line %d: path %q matches no file or directory", p.Line, p.Text)
		}
	}
	return nil
}

// Pattern is a file, or a directory with everything below it, such as web or
// **/testdata. Its text is written as Match describes, and Line is its line in
// the config file.
type Pattern struct {
	Text string
	Line int
}

// UnmarshalYAML returns an error for a pattern that is not relative to the
// repository root, and for ".", which could mean the root with or without its
// subdirectories.
func (p *Pattern) UnmarshalYAML(n *yaml.Node) error {
	text := Clean(n.Value)
	if text == "." {
		return fmt.Errorf("line %d: path %q is not clear: leave out paths to select everything", n.Line, n.Value)
	}
	if slices.ContainsFunc(strings.Split(text, "/"), func(name string) bool { return name == "" || name == "." || name == ".." }) {
		return fmt.Errorf("line %d: path %q is not a slash-separated pattern relative to the repository root", n.Line, n.Value)
	}
	*p = Pattern{text, n.Line}
	return nil
}

// Clean returns the short form of a path in the config file: web for web/ and
// ./web.
func Clean(p string) string {
	return strings.TrimPrefix(strings.TrimSuffix(p, "/"), "./")
}

// literal escapes what doublestar treats as special and a path in the config
// file does not, such as the brackets of a directory named [id].
var literal = strings.NewReplacer(`\`, `\\`, `[`, `\[`, `]`, `\]`, `{`, `\{`, `}`, `\}`, `?`, `\?`)

// Match reports whether name matches pattern as a whole. In pattern, * matches a
// part of one name and ** any number of directories. All other characters match
// only themselves.
func Match(pattern, name string) bool {
	return doublestar.MatchUnvalidated(literal.Replace(pattern), name)
}

func match(ps []Pattern, file string) bool {
	if file == ".." || strings.HasPrefix(file, "../") {
		return false
	}
	for p := file; p != "." && p != "/"; p = path.Dir(p) {
		if slices.ContainsFunc(ps, func(pattern Pattern) bool { return Match(pattern.Text, p) }) {
			return true
		}
	}
	return false
}
