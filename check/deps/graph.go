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
	filesIn         map[string][]*vibekill.File
	internalImports map[string]map[string][]site
	externalImports map[string]map[string][]site
	libraryOf       map[string]string
	dirsOf          map[string][]string
	definedIn       map[export]map[string]vibekill.Pos
}

// site is the import that makes a file depend on a directory, where a
// finding about the dependency is reported.
type site struct {
	file *vibekill.File
	imp  vibekill.Import
}

// export identifies a definition in definedIn by its module and name.
type export struct {
	module, name string
}

// use is a name that the files of one directory use from another, and the
// place that defines it, with an empty File if no file exports it.
type use struct {
	name string
	def  vibekill.Pos
}

func (u use) String() string {
	if u.def.File == "" {
		return u.name
	}
	return fmt.Sprintf("%s (%s)", u.name, u.def)
}

func newGraph(files []*vibekill.File, root string) *graph {
	g := &graph{
		filesIn:         map[string][]*vibekill.File{},
		internalImports: map[string]map[string][]site{},
		externalImports: map[string]map[string][]site{},
		libraryOf:       map[string]string{},
		dirsOf:          map[string][]string{},
		definedIn:       map[export]map[string]vibekill.Pos{},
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
		g.filesIn[dir] = append(g.filesIn[dir], f)
		if !slices.Contains(g.dirsOf[f.ModulePath], dir) {
			g.dirsOf[f.ModulePath] = append(g.dirsOf[f.ModulePath], dir)
		}
		for _, ex := range f.Exports {
			key := export{f.ModulePath, ex.Name}
			if g.definedIn[key] == nil {
				g.definedIn[key] = map[string]vibekill.Pos{}
			}
			if _, ok := g.definedIn[key][dir]; !ok {
				g.definedIn[key][dir] = vibekill.Pos{File: filepath.ToSlash(ex.Span.Start.File), Line: ex.Span.Start.Line}
			}
		}
	}
	for dir, files := range g.filesIn {
		for _, f := range files {
			g.addImports(dir, f)
		}
	}
	for _, deps := range []map[string]map[string][]site{g.internalImports, g.externalImports} {
		for _, targets := range deps {
			for _, sites := range targets {
				slices.SortFunc(sites, func(a, b site) int { return cmp.Compare(a.file.Path, b.file.Path) })
			}
		}
	}
	return g
}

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

func repoDir(root, dir string) string {
	rel, err := filepath.Rel(root, realPath(dir))
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return filepath.ToSlash(dir)
	}
	return filepath.ToSlash(rel)
}

func (g *graph) addImports(dir string, f *vibekill.File) {
	seen := map[string]bool{}
	for _, im := range f.Imports {
		targets, deps := g.resolve(f, im.ModulePath, im.ImportedName), g.internalImports
		external := len(g.dirsOf[im.ModulePath]) == 0
		if external && im.Library == "" {
			continue
		}
		if external {
			key := slashPath(f, im.ModulePath)
			targets, deps = []string{key}, g.externalImports
			g.libraryOf[key] = cmp.Or(im.Library, im.ModulePath)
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

func (g *graph) resolve(f *vibekill.File, module, name string) []string {
	dirs := g.dirsOf[module]
	if len(dirs) < 2 {
		return dirs
	}
	var out []string
	for _, dir := range dirs {
		_, defines := g.definedIn[export{module, name}][dir]
		if name == "" || name == "*" {
			defines = slices.ContainsFunc(g.filesIn[dir], func(d *vibekill.File) bool {
				return d.ModulePath == module && slices.ContainsFunc(d.Exports, func(ex vibekill.Export) bool { return f.Idents[ex.Name] > 0 })
			})
		}
		if defines {
			out = append(out, dir)
		}
	}
	return out
}

func slashPath(f *vibekill.File, module string) string {
	if f.Lang == "java" {
		return strings.ReplaceAll(module, ".", "/")
	}
	return module
}

func (g *graph) sites(from, to string) []site {
	if sites, ok := g.internalImports[from][to]; ok {
		return sites
	}
	return g.externalImports[from][to]
}

func (g *graph) targets(dir string) []string {
	return slices.Sorted(maps.Keys(g.internalImports[dir]))
}

func (g *graph) groups() [][]string {
	return components(slices.Sorted(maps.Keys(g.filesIn)), g.targets)
}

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

func (g *graph) path(from, to string, group []string) []string {
	return trace(g.search(from, func(dir string) bool { return slices.Contains(group, dir) }), to)
}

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

func trace(prev map[string]string, dir string) []string {
	var out []string
	for v := dir; v != ""; v = prev[v] {
		out = append(out, v)
	}
	slices.Reverse(out)
	return out
}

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
				out = append(out, use{ref.Name, g.definedIn[export{ref.ModulePath, ref.Name}][to]})
			}
			files[ref.Name]++
		}
	}
	slices.SortFunc(out, func(a, b use) int {
		return cmp.Or(cmp.Compare(files[b.name], files[a.name]), strings.Compare(a.name, b.name))
	})
	return out
}

func (g *graph) in(f *vibekill.File, ref vibekill.ExportRef, to string) bool {
	if len(g.dirsOf[ref.ModulePath]) == 0 {
		return slashPath(f, ref.ModulePath) == to
	}
	return slices.Contains(g.resolve(f, ref.ModulePath, ref.Name), to)
}
