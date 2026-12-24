// Package deps checks the dependencies that the imports of files make between
// their directories, and reports directories that depend on each other or
// break the import rules of the config file.
package deps

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"github.com/tsaarni/vibekill"
)

// Checks returns the dependency checks. They compare directories across the
// whole run, so they have no settings by directory. Paths in findings and
// rules are relative to root, the repository root.
func Checks(rules Rules, root string) []vibekill.Check {
	return []vibekill.Check{
		{Name: "dependency/cycle", Doc: "directories that depend on each other, directly or through other directories", Repo: true, Ratchet: true,
			Run: func(p *vibekill.Pass) { cycles(p, root) }},
		{Name: "dependency/rule", Doc: "imports that the import rules in the config file do not allow", Repo: true,
			Run: func(p *vibekill.Pass) { rules.check(p, root) }},
		{Name: "dependency/unlisted-dir", Doc: "directories that a section of the import rules does not list", Repo: true, Ratchet: true,
			Run: func(p *vibekill.Pass) { rules.unlisted(p, root) }},
	}
}

const (
	// maxUses is the number of used names that a finding lists.
	maxUses = 5
	// maxMoved is the number of used names up to which the fix is to move them.
	maxMoved = 3
	// maxGroup is the number of directories of a group that a finding lists.
	maxGroup = 10
)

// dependency is the dependency of one directory on another, with the import
// to report it at.
type dependency struct {
	from, to string
	at       site
	// added reports whether the change touched the import at.
	added bool
	files int
	uses  []use
}

// cycles reports each group of directories that depend on each other once, at
// the dependency that cut picks. With -diff, it reports only a group that is
// new or has more directories than before.
func cycles(p *vibekill.Pass, root string) {
	g := newGraph(p.Files, root)
	var before map[string]int
	if p.Changed != nil {
		before = groupOf(newGraph(p.BaseFiles(), root).groups())
	}
	for _, group := range g.groups() {
		if p.Changed != nil && !grew(group, before) {
			continue
		}
		d := g.cut(group, p.Changed)
		p.ReportDetail(d.at.imp.Span, vibekill.Ref{Name: "cycle " + strings.Join(group, " ")}, g.explain(d, group),
			"%s depends on %s, which depends back on it: break the cycle at this dependency", d.from, d.to)
	}
}

// cut returns the dependency of group to break. It prefers one that the change
// added, then one that the fewest files have, then one that uses the fewest
// known names, as that is the least code to move.
func (g *graph) cut(group []string, changed *vibekill.Changed) dependency {
	var candidates []dependency
	for _, from := range group {
		for _, to := range g.targets(from) {
			if !slices.Contains(group, to) {
				continue
			}
			sites := g.imports[from][to]
			d := dependency{from: from, to: to, at: sites[0], files: len(sites), uses: g.uses(from, to)}
			if changed != nil {
				if i := slices.IndexFunc(sites, func(s site) bool { return changed.Touches(s.imp.Span) }); i >= 0 {
					d.at, d.added = sites[i], true
				}
			}
			candidates = append(candidates, d)
		}
	}
	return slices.MinFunc(candidates, func(x, y dependency) int {
		return cmp.Or(
			trueFirst(x.added, y.added),
			cmp.Compare(x.files, y.files),
			trueFirst(len(x.uses) > 0, len(y.uses) > 0),
			cmp.Compare(len(x.uses), len(y.uses)),
			cmp.Compare(x.from, y.from),
			cmp.Compare(x.to, y.to),
		)
	})
}

// explain returns the detail lines of the finding about d: the cycle, the
// group if it has more directories with what is left of it without d, the
// names used and the fix.
func (g *graph) explain(d dependency, group []string) []string {
	back := g.path(d.to, d.from, group)
	lines := []string{"cycle: " + g.chain(append([]string{d.from}, back...))}
	if len(group) > len(back) {
		lines = append(lines, fmt.Sprintf("group: %d directories depend on each other: %s", len(group), list(group, maxGroup)))
		left := "no group is left"
		if n := g.largestWithout(group, d); n > 0 {
			left = fmt.Sprintf("the largest group left has %d of the %d directories", n, len(group))
		}
		lines = append(lines, "without it: "+left)
	}
	if len(d.uses) > 0 {
		lines = append(lines, "uses: "+list(d.uses, maxUses))
	}
	return append(lines, "fix: "+fix(d, "a directory that depends on none of the cycle"))
}

// chain formats directories with the number of files of each dependency
// between them, such as "a -> b (1 file) -> a (3 files)".
func (g *graph) chain(dirs []string) string {
	var b strings.Builder
	b.WriteString(dirs[0])
	for i := 1; i < len(dirs); i++ {
		fmt.Fprintf(&b, " -> %s (%s)", dirs[i], files(len(g.sites(dirs[i-1], dirs[i]))))
	}
	return b.String()
}

// files formats a number of files, such as "1 file" or "3 files".
func files(n int) string {
	if n == 1 {
		return "1 file"
	}
	return fmt.Sprintf("%d files", n)
}

// fix says how to remove d: move the few names it uses to dest, or invert it
// with an interface.
func fix(d dependency, dest string) string {
	if n := len(d.uses); n > 0 && n <= maxMoved {
		names := make([]string, n)
		for i, u := range d.uses {
			names[i] = u.name
		}
		them := "it"
		if n > 1 {
			them = "them"
		}
		return fmt.Sprintf("move %s from %s to %s, or let the caller pass %s in",
			strings.Join(names, ", "), d.to, dest, them)
	}
	return fmt.Sprintf("move what %s uses from %s to %s, or define an interface in %s that %s implements",
		d.from, d.to, dest, d.from, d.to)
}

// groupOf maps each directory of groups to the index of its group.
func groupOf(groups [][]string) map[string]int {
	index := map[string]int{}
	for i, group := range groups {
		for _, dir := range group {
			index[dir] = i
		}
	}
	return index
}

// grew reports whether the directories of group were not all in one group
// before.
func grew(group []string, before map[string]int) bool {
	first, ok := before[group[0]]
	return !ok || slices.ContainsFunc(group, func(dir string) bool {
		i, ok := before[dir]
		return !ok || i != first
	})
}

// trueFirst compares two booleans so that true sorts before false.
func trueFirst(x, y bool) int {
	switch {
	case x == y:
		return 0
	case x:
		return -1
	}
	return 1
}

// list joins the first n items, and says how many more there are.
func list[T any](items []T, n int) string {
	var b strings.Builder
	for i, item := range items[:min(n, len(items))] {
		if i > 0 {
			b.WriteString(", ")
		}
		fmt.Fprint(&b, item)
	}
	if len(items) > n {
		fmt.Fprintf(&b, " and %d more", len(items)-n)
	}
	return b.String()
}
