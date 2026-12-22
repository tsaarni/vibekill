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
// module with files in the other. Directories are paths relative to the
// repository root with slashes.
type graph struct {
	// files holds the non-test files of each directory.
	files map[string][]*vibekill.File
	// imports maps each directory to the directories it depends on, and each
	// of those to one import of each file that depends on it, sorted by file.
	imports map[string]map[string][]site
	// external is imports for the modules with no files in the run, by
	// import path with slashes, such as java/sql for the Java package
	// java.sql.
	external map[string]map[string][]site
	// names holds each import path of external as the code writes it.
	names map[string]string
	// libraries holds the library of each import path of external, or the
	// import path for one without a library.
	libraries map[string]string
	// dirs holds the directories of the files of each module.
	dirs map[string][]string
	// defs holds where each module defines each name that it exports, by the
	// directory of the file that defines it.
	defs map[export]map[string]vibekill.Pos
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

// newGraph returns the graph of files, with directories relative to root.
func newGraph(files []*vibekill.File, root string) *graph {
	g := &graph{
		files:     map[string][]*vibekill.File{},
		imports:   map[string]map[string][]site{},
		external:  map[string]map[string][]site{},
		names:     map[string]string{},
		libraries: map[string]string{},
		dirs:      map[string][]string{},
		defs:      map[export]map[string]vibekill.Pos{},
	}
	root = realPath(root)
	dirOf := map[string]string{}
	for _, f := range files {
		if f.Test {
			continue
		}
		dir, ok := dirOf[filepath.Dir(f.Path)]
		if !ok {
			dir = repoDir(root, filepath.Dir(f.Path))
			dirOf[filepath.Dir(f.Path)] = dir
		}
		g.files[dir] = append(g.files[dir], f)
		if !slices.Contains(g.dirs[f.ModulePath], dir) {
			g.dirs[f.ModulePath] = append(g.dirs[f.ModulePath], dir)
		}
		for _, ex := range f.Exports {
			key := export{f.ModulePath, ex.Name}
			if g.defs[key] == nil {
				g.defs[key] = map[string]vibekill.Pos{}
			}
			if _, ok := g.defs[key][dir]; !ok {
				g.defs[key][dir] = vibekill.Pos{File: filepath.ToSlash(ex.Span.Start.File), Line: ex.Span.Start.Line}
			}
		}
	}
	for dir, files := range g.files {
		for _, f := range files {
			g.addImports(dir, f)
		}
	}
	for _, deps := range []map[string]map[string][]site{g.imports, g.external} {
		for _, targets := range deps {
			for _, sites := range targets {
				slices.SortFunc(sites, func(a, b site) int { return cmp.Compare(a.file.Path, b.file.Path) })
			}
		}
	}
	return g
}

// realPath returns the absolute path of name with symlinks resolved, or name
// if that fails.
func realPath(name string) string {
	abs, err := filepath.Abs(name)
	if err != nil {
		return name
	}
	if real, err := filepath.EvalSymlinks(abs); err == nil {
		return real
	}
	return abs
}

// repoDir returns dir relative to root with slashes, or dir with slashes if
// it is not inside root.
func repoDir(root, dir string) string {
	rel, err := filepath.Rel(root, realPath(dir))
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return filepath.ToSlash(dir)
	}
	return filepath.ToSlash(rel)
}

// addImports adds the first import of f from each other directory and each
// external module. It skips the imports of files that the run does not
// parse, such as CSS files.
func (g *graph) addImports(dir string, f *vibekill.File) {
	seen := map[string]bool{}
	for _, im := range f.Imports {
		targets, deps := g.resolve(f, im.ModulePath, im.ImportedName), g.imports
		external := len(g.dirs[im.ModulePath]) == 0
		if external && im.Library == "" {
			continue
		}
		if external {
			key := importKey(f, im.ModulePath)
			targets, deps = []string{key}, g.external
			g.names[key] = im.ModulePath
			g.libraries[key] = cmp.Or(im.Library, im.ModulePath)
		}
		for _, to := range targets {
			if to == dir || seen[to] {
				continue
			}
			seen[to] = true
			if deps[dir] == nil {
				deps[dir] = map[string][]site{}
			}
			deps[dir][to] = append(deps[dir][to], site{f, im})
		}
	}
}

// resolve returns the directories that f depends on when it imports name from
// module. An empty name or "*" imports all names. The files of a Java package
// can be in several directories, such as in different Maven modules. Then only
// the directories that define name count, or for all names, those that define
// a name that f contains. A name that no file defines, such as a generated
// class, gives no directory, because any choice would be a guess.
func (g *graph) resolve(f *vibekill.File, module, name string) []string {
	dirs := g.dirs[module]
	if len(dirs) < 2 {
		return dirs
	}
	var out []string
	for _, dir := range dirs {
		_, defines := g.defs[export{module, name}][dir]
		if name == "" || name == "*" {
			defines = slices.ContainsFunc(g.files[dir], func(d *vibekill.File) bool {
				return d.ModulePath == module && slices.ContainsFunc(d.Exports, func(ex vibekill.Export) bool { return f.Idents[ex.Name] > 0 })
			})
		}
		if defines {
			out = append(out, dir)
		}
	}
	return out
}

// importKey returns the import path of module in f with slashes. Java writes
// packages with dots, and paths in the settings have only slashes.
func importKey(f *vibekill.File, module string) string {
	if f.Lang == "java" {
		return strings.ReplaceAll(module, ".", "/")
	}
	return module
}

// sites returns the imports of the files of from that depend on to, a
// directory or an external import path.
func (g *graph) sites(from, to string) []site {
	if sites, ok := g.imports[from][to]; ok {
		return sites
	}
	return g.external[from][to]
}

// targets returns the directories that dir depends on, sorted.
func (g *graph) targets(dir string) []string {
	return slices.Sorted(maps.Keys(g.imports[dir]))
}

// groups returns the groups of two or more directories that depend on each
// other, directly or through other directories. Each group is sorted, and the
// groups are sorted by their first directory.
func (g *graph) groups() [][]string {
	return components(slices.Sorted(maps.Keys(g.files)), g.targets)
}

// largestWithout returns the number of directories in the largest group that
// is left of group without the dependency d, or 0 if none is left.
func (g *graph) largestWithout(group []string, d dependency) int {
	largest := 0
	for _, left := range components(group, func(dir string) []string {
		return slices.DeleteFunc(g.targets(dir), func(to string) bool {
			return !slices.Contains(group, to) || dir == d.from && to == d.to
		})
	}) {
		largest = max(largest, len(left))
	}
	return largest
}

// components returns the strongly connected components of two or more of
// the nodes and the edges that targets returns, found with Tarjan's
// algorithm. Each component is sorted, and the components are sorted by
// their first node.
func components(nodes []string, targets func(string) []string) [][]string {
	index, low := map[string]int{}, map[string]int{}
	onStack := map[string]bool{}
	var stack []string
	var out [][]string
	var visit func(v string)
	visit = func(v string) {
		index[v], low[v] = len(index), len(index)
		stack = append(stack, v)
		onStack[v] = true
		for _, w := range targets(v) {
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
	for _, v := range nodes {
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
	return trace(g.search(from, func(dir string) bool { return slices.Contains(group, dir) }), to)
}

// search follows the dependencies from from breadth first. It returns the
// directory before each directory it reaches on a shortest chain, with "" for
// from. It follows the dependencies of a reached directory only if through
// reports true for it.
func (g *graph) search(from string, through func(dir string) bool) map[string]string {
	prev := map[string]string{from: ""}
	queue := []string{from}
	for len(queue) > 0 {
		v := queue[0]
		queue = queue[1:]
		for _, w := range g.targets(v) {
			if _, seen := prev[w]; seen {
				continue
			}
			prev[w] = v
			if through(w) {
				queue = append(queue, w)
			}
		}
	}
	return prev
}

// trace returns the chain from the start of a search to dir, both included,
// from prev that search returned.
func trace(prev map[string]string, dir string) []string {
	var out []string
	for v := dir; v != ""; v = prev[v] {
		out = append(out, v)
	}
	slices.Reverse(out)
	return out
}

// uses returns the names that the files of from use from the modules of to,
// a directory or an external import path. The names that the most files use
// come first, and names that the same number of files use are sorted. Names
// imported all at once, such as with a Java wildcard import, are not known
// and not listed.
func (g *graph) uses(from, to string) []use {
	files := map[string]int{}
	var out []use
	for _, s := range g.sites(from, to) {
		inFile := map[string]bool{}
		for _, ref := range s.file.UsedExports {
			if ref.Name == "*" || inFile[ref.Name] || !g.in(s.file, ref, to) {
				continue
			}
			inFile[ref.Name] = true
			if files[ref.Name] == 0 {
				out = append(out, use{ref.Name, g.defs[export{ref.ModulePath, ref.Name}][to]})
			}
			files[ref.Name]++
		}
	}
	slices.SortFunc(out, func(a, b use) int {
		return cmp.Or(cmp.Compare(files[b.name], files[a.name]), strings.Compare(a.name, b.name))
	})
	return out
}

// in reports whether ref, a name that f imports, is from to, a directory or
// an external import path.
func (g *graph) in(f *vibekill.File, ref vibekill.ExportRef, to string) bool {
	if len(g.dirs[ref.ModulePath]) == 0 {
		return importKey(f, ref.ModulePath) == to
	}
	return slices.Contains(g.resolve(f, ref.ModulePath, ref.Name), to)
}
