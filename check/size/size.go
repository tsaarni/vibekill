// Package size reports files and types that are over a size limit and still
// grow, so that code is split before more is added to it.
package size

import (
	"cmp"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"

	"github.com/tsaarni/vibekill"
)

// Config holds the size limits, by check name.
type Config struct {
	File FileConfig `yaml:"big-file"`
	Type TypeConfig `yaml:"big-type"`
	Func FuncConfig `yaml:"big-func"`
}

// FileConfig holds the max lines of a file.
type FileConfig struct {
	Lines int `yaml:"lines"`
}

// TypeConfig holds the max methods of a struct or class.
type TypeConfig struct {
	Methods int `yaml:"methods"`
}

// FuncConfig holds the max complexity of a function, not counting nested
// functions and counting a switch once.
type FuncConfig struct {
	Complexity int `yaml:"complexity"`
}

// Checks returns the size checks with the limits in cfg.
func Checks(cfg Config) []vibekill.Check {
	return []vibekill.Check{
		{Name: "big-file", Doc: "file over the line limit that grows", Ratchet: true, Run: cfg.bigFile},
		{Name: "big-type", Doc: "struct or class over the method limit that gains methods", Ratchet: true, Run: cfg.bigType},
		{Name: "big-func", Doc: "function over the complexity limit that gets more complex", Ratchet: true, Run: cfg.bigFunc},
	}
}

func (c Config) bigFile(p *vibekill.Pass) {
	base := map[string]*vibekill.File{}
	for _, f := range baseFiles(p) {
		base[f.Path] = f
	}
	for _, f := range p.Files {
		now := lines(f)
		if f.Test || now <= c.File.Lines {
			continue
		}
		was := -1
		if b := base[f.Path]; b != nil {
			was = lines(b)
		}
		if more, ok := growth(p, now, was); ok {
			p.ReportAbout(f.Span, limit(c.File.Lines), "%s has %d lines%s (limit %d): move a part that belongs together, such as a type and its functions, to its own file",
				filepath.Base(f.Path), now, more, c.File.Lines)
		}
	}
}

func (c Config) bigFunc(p *vibekill.Pass) {
	type key struct{ path, name string }
	before := map[key]int{}
	for _, f := range baseFiles(p) {
		for _, fn := range f.Funcs {
			before[key{f.Path, fn.DeclName}] = fn.OwnComplexity
		}
	}
	for _, f := range p.Files {
		if f.Test {
			continue
		}
		for _, fn := range f.Funcs {
			now := fn.OwnComplexity
			if now <= c.Func.Complexity {
				continue
			}
			was, found := before[key{f.Path, fn.DeclName}]
			if !found {
				was = -1
			}
			if more, ok := growth(p, now, was); ok {
				p.ReportAbout(fn.Span, limit(c.Func.Complexity), "%s has complexity %d%s (limit %d): give the separate jobs in it their own functions or types",
					fn.DeclName, now, more, c.Func.Complexity)
			}
		}
	}
}

// bigType reports a type over the limit at its declaration, or with -diff at
// its first new method, as Go methods lie outside the type declaration.
func (c Config) bigType(p *vibekill.Pass) {
	methods := vibekill.MethodSets(p.Files)
	before := vibekill.MethodSets(baseFiles(p))
	for _, f := range p.Files {
		for _, t := range f.Types {
			now := len(methods[t.Name])
			if f.Test || now <= c.Type.Methods {
				continue
			}
			was := -1
			if old, found := before[t.Name]; found {
				was = len(old)
			}
			more, ok := growth(p, now, was)
			if !ok {
				continue
			}
			at := t.Span
			if p.Changed != nil {
				if fn := firstNewMethod(p.Files, t.Name, before[t.Name]); fn != nil {
					at = fn.NameSpan
				}
			}
			group := "a group of them"
			if th := themes(methods[t.Name], t.Fields); len(th) > 0 {
				group = "a group such as " + strings.Join(th, " or ")
			}
			p.ReportAbout(at, limit(c.Type.Methods), "%s has %d methods%s (limit %d): move %s to its own type",
				t.Name, now, more, c.Type.Methods, group)
		}
	}
}

const (
	minThemeMethods = 4
	maxThemes       = 3
)

// themes returns words shared by at least minThemeMethods method names and a
// field name, most used first. Verbs such as get name methods but no fields.
func themes(methods map[string]bool, fields []string) []string {
	count := func(names []string) map[string]int {
		n := map[string]int{}
		for _, name := range names {
			for _, w := range slices.Compact(slices.Sorted(slices.Values(vibekill.IdentWords(name)))) {
				if len(w) > 2 {
					n[w]++
				}
			}
		}
		return n
	}
	inMethods, inFields := count(slices.Collect(maps.Keys(methods))), count(fields)
	var words []string
	for w, n := range inMethods {
		if n >= minThemeMethods && inFields[w] > 0 {
			words = append(words, w)
		}
	}
	size := func(w string) int { return inMethods[w] + inFields[w] }
	slices.SortFunc(words, func(a, b string) int { return cmp.Or(size(b)-size(a), strings.Compare(a, b)) })
	var out []string
	for _, w := range words[:min(len(words), maxThemes)] {
		fields := fmt.Sprintf("%d fields", inFields[w])
		if inFields[w] == 1 {
			fields = "1 field"
		}
		out = append(out, fmt.Sprintf("%s (%d methods, %s)", w, inMethods[w], fields))
	}
	return out
}

func firstNewMethod(files []*vibekill.File, typ string, old map[string]bool) *vibekill.Func {
	for _, f := range files {
		for _, fn := range f.Funcs {
			if fn.Receiver == typ && !old[fn.Name] {
				return fn
			}
		}
	}
	return nil
}

// lines counts the lines of f, not counting the empty line after a final newline.
func lines(f *vibekill.File) int {
	if f.Span.End.Column == 1 {
		return f.Span.End.Line - 1
	}
	return f.Span.End.Line
}

// limit refers to the limit a finding is over, so that a judgment of it
// holds while the size changes, until the limit does.
func limit(n int) vibekill.Ref {
	return vibekill.Ref{Name: fmt.Sprint("limit ", n)}
}

// growth reports whether a size of now should be reported: always without
// -diff, and with -diff if it is new (was < 0) or larger than was.
func growth(p *vibekill.Pass, now, was int) (string, bool) {
	switch {
	case p.Changed == nil || was < 0:
		return "", true
	case now > was:
		return fmt.Sprintf(", %d more than before", now-was), true
	}
	return "", false
}

func baseFiles(p *vibekill.Pass) []*vibekill.File {
	var out []*vibekill.File
	dirs := map[string]bool{}
	for _, f := range p.Files {
		if dir := filepath.Dir(f.Path); !dirs[dir] {
			dirs[dir] = true
			out = append(out, p.Base(dir)...)
		}
	}
	return out
}
