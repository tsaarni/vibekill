// This file builds the graph of dependencies between directories from the
// imports of the files, and finds the cycles in it.

package deps

import (
	"cmp"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"

	"github.com/tsaarni/vibekill"
)

// graph holds the dependencies between the directories of the non-test files
// of a run. A directory depends on another if one of its files imports a
// module with files in the other. Directories are paths with slashes.
type graph struct {
	// files holds the non-test files of each directory.
	files map[string][]*vibekill.File
	// imports maps each directory to the directories it depends on, and each
	// of those to one import of each file that depends on it, sorted by file.
	imports map[string]map[string][]site
	// dirs holds the directories of the files of each module.
	dirs map[string][]string
	// defs holds where each module defines each name that it exports.
	defs map[export]vibekill.Pos
}

// site is the import that makes a file depend on a directory, where a
// finding about the dependency is reported.
type site struct {
	file *vibekill.File
	imp  vibekill.Import
}

// export identifies a definition in defs by its module and name.
type export struct {
	module, name string
}

// use is a name that the files of one directory use from another, and the
// place that defines it, with an empty File if no file exports it.
type use struct {
	name string
	def  vibekill.Pos
}

// String formats u as the name with the file and line that define it.
func (u use) String() string {
	if u.def.File == "" {
		return u.name
	}
	return fmt.Sprintf("%s (%s)", u.name, u.def)
}

func newGraph(files []*vibekill.File) *graph {
	g := &graph{
		files:   map[string][]*vibekill.File{},
		imports: map[string]map[string][]site{},
		dirs:    map[string][]string{},
		defs:    map[export]vibekill.Pos{},
	}
	for _, f := range files {
		if f.Test {
			continue
		}
		dir := filepath.ToSlash(filepath.Dir(f.Path))
		g.files[dir] = append(g.files[dir], f)
		if !slices.Contains(g.dirs[f.ModulePath], dir) {
			g.dirs[f.ModulePath] = append(g.dirs[f.ModulePath], dir)
		}
		for _, ex := range f.Exports {
			key := export{f.ModulePath, ex.Name}
			if _, ok := g.defs[key]; !ok {
				g.defs[key] = vibekill.Pos{File: filepath.ToSlash(ex.Span.Start.File), Line: ex.Span.Start.Line}
			}
		}
	}
	for dir, files := range g.files {
		for _, f := range files {
			g.addImports(dir, f)
		}
	}
	for _, deps := range g.imports {
		for _, sites := range deps {
			slices.SortFunc(sites, func(a, b site) int { return cmp.Compare(a.file.Path, b.file.Path) })
		}
	}
	return g
}

// addImports adds the first import of f from each other directory.
func (g *graph) addImports(dir string, f *vibekill.File) {
	seen := map[string]bool{}
	for _, im := range f.Imports {
		for _, to := range g.dirs[im.ModulePath] {
			if to == dir || seen[to] {
				continue
			}
			seen[to] = true
			if g.imports[dir] == nil {
				g.imports[dir] = map[string][]site{}
			}
			g.imports[dir][to] = append(g.imports[dir][to], site{f, im})
		}
	}
}

// targets returns the directories that dir depends on, sorted.
func (g *graph) targets(dir string) []string {
	return slices.Sorted(maps.Keys(g.imports[dir]))
}

// groups returns the groups of two or more directories that depend on each
// other, directly or through other directories. These are the strongly
// connected components of the graph, found with Tarjan's algorithm. Each
// group is sorted, and the groups are sorted by their first directory.
func (g *graph) groups() [][]string {
	index, low := map[string]int{}, map[string]int{}
	onStack := map[string]bool{}
	var stack []string
	var out [][]string
	var visit func(v string)
	visit = func(v string) {
		index[v], low[v] = len(index), len(index)
		stack = append(stack, v)
		onStack[v] = true
		for _, w := range g.targets(v) {
			if _, seen := index[w]; !seen {
				visit(w)
				low[v] = min(low[v], low[w])
			} else if onStack[w] {
				low[v] = min(low[v], index[w])
			}
		}
		if low[v] != index[v] {
			return
		}
		var group []string
		for {
			w := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			onStack[w] = false
			group = append(group, w)
			if w == v {
				break
			}
		}
		if len(group) > 1 {
			slices.Sort(group)
			out = append(out, group)
		}
	}
	for _, v := range slices.Sorted(maps.Keys(g.files)) {
		if _, seen := index[v]; !seen {
			visit(v)
		}
	}
	slices.SortFunc(out, func(a, b []string) int { return cmp.Compare(a[0], b[0]) })
	return out
}

// path returns the shortest chain of dependencies from one directory to
// another in group, both included. The end must be reachable in group, as
// it is between two directories of a group from groups.
func (g *graph) path(from, to string, group []string) []string {
	prev := map[string]string{from: from}
	queue := []string{from}
	for queue[0] != to {
		v := queue[0]
		queue = queue[1:]
		for _, w := range g.targets(v) {
			if _, seen := prev[w]; !seen && slices.Contains(group, w) {
				prev[w] = v
				queue = append(queue, w)
			}
		}
	}
	out := []string{to}
	for v := to; v != from; v = prev[v] {
		out = append(out, prev[v])
	}
	slices.Reverse(out)
	return out
}

// uses returns the names that the files of from use from the modules of to,
// sorted. Names imported all at once, such as with a Java wildcard import,
// are not known and not listed.
func (g *graph) uses(from, to string) []use {
	seen := map[string]bool{}
	var out []use
	for _, s := range g.imports[from][to] {
		for _, ref := range s.file.UsedExports {
			if ref.Name == "*" || seen[ref.Name] || !slices.Contains(g.dirs[ref.ModulePath], to) {
				continue
			}
			seen[ref.Name] = true
			out = append(out, use{ref.Name, g.defs[export{ref.ModulePath, ref.Name}]})
		}
	}
	slices.SortFunc(out, func(a, b use) int { return strings.Compare(a.name, b.name) })
	return out
}
