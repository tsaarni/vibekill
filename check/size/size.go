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

// Config holds the settings of the size/too-big check. A limit of 0 is off.
type Config struct {
	// FileLines is the most lines that a file may have.
	FileLines int `yaml:"file-lines"`
	// TypeMethods is the most methods that a struct or class may have.
	TypeMethods int `yaml:"type-methods"`
	// FuncComplexity is the highest cyclomatic complexity of a function. Nested
	// functions do not count, and a switch counts once.
	FuncComplexity int `yaml:"func-complexity"`
}

// Checks returns the check that finds files, types and functions that are too
// large and still growing. cfg holds their limits.
func Checks(cfg Config) []vibekill.Check {
	return []vibekill.Check{
		{Name: "size/too-big", Doc: "file, type or function over a size limit that grows", Ratchet: true, Run: cfg.tooBig},
	}
}

func (c Config) tooBig(p *vibekill.Pass) {
	if c.FileLines > 0 {
		c.bigFile(p)
	}
	if c.TypeMethods > 0 {
		c.bigType(p)
	}
	if c.FuncComplexity > 0 {
		c.bigFunc(p)
	}
}

func (c Config) bigFile(p *vibekill.Pass) {
	base := map[string]*vibekill.File{}
	for _, f := range p.BaseFiles() {
		base[f.Path] = f
	}
	for _, f := range p.Files {
		now := lines(f)
		if f.Test || now <= c.FileLines {
			continue
		}
		was := -1
		if b := base[f.Path]; b != nil {
			was = lines(b)
		}
		if more, ok := growth(p, now, was); ok {
			p.ReportAbout(f.Span, limit(c.FileLines), "%s has %d lines%s (limit %d): move a part that belongs together, such as a type and its functions, to its own file",
				filepath.Base(f.Path), now, more, c.FileLines)
		}
	}
}

func (c Config) bigFunc(p *vibekill.Pass) {
	type key struct{ path, name string }
	before := map[key]int{}
	for _, f := range p.BaseFiles() {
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
			if now <= c.FuncComplexity {
				continue
			}
			was, found := before[key{f.Path, fn.DeclName}]
			if !found {
				was = -1
			}
			if more, ok := growth(p, now, was); ok {
				p.ReportAbout(fn.Span, limit(c.FuncComplexity), "%s has complexity %d%s (limit %d): give the separate jobs in it their own functions or types",
					fn.DeclName, now, more, c.FuncComplexity)
			}
		}
	}
}

func (c Config) bigType(p *vibekill.Pass) {
	methods := vibekill.MethodSets(p.Files)
	before := vibekill.MethodSets(p.BaseFiles())
	for _, f := range p.Files {
		for _, t := range f.Types {
			now := len(methods[t.Name])
			if f.Test || now <= c.TypeMethods {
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
			p.ReportAbout(at, limit(c.TypeMethods), "%s has %d methods%s (limit %d): move %s to its own type",
				t.Name, now, more, c.TypeMethods, group)
		}
	}
}

const (
	minThemeMethods = 4
	maxThemes       = 3
)

func themes(methods map[string]bool, fields []vibekill.Field) []string {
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
	var names []string
	for _, f := range fields {
		names = append(names, f.Name)
	}
	inMethods, inFields := count(slices.Collect(maps.Keys(methods))), count(names)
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

func lines(f *vibekill.File) int {
	if f.Span.End.Column == 1 {
		return f.Span.End.Line - 1
	}
	return f.Span.End.Line
}

func limit(n int) vibekill.Ref {
	return vibekill.Ref{Name: fmt.Sprint("limit ", n)}
}

func growth(p *vibekill.Pass, now, was int) (string, bool) {
	switch {
	case p.Changed == nil || was < 0:
		return "", true
	case now > was:
		return fmt.Sprintf(", %d more than before", now-was), true
	}
	return "", false
}
