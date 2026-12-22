// This file prints the dependencies between directories, so that a person or
// an agent can find the structure of a project.

package deps

import (
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"

	"github.com/tsaarni/vibekill"
)

// Intro explains the output of Print. It is meant to be written once, before
// the output of all languages.
const Intro = `Dependencies between directories, from the import statements of non-test files, type-only imports included.
Test files are known by name, such as *_test.go and *.test.ts; other files in test directories count as code.
Paths are relative to the repository root, and . is the root.
Directories are listed by level, highest first. A directory with no dependencies is at level 0,
and any other is one level above the highest one it depends on. Directories in a cycle share a level.
Each dependency shows the number of files that import it and the names they use, the most used first.
Each external library shows how many directories use it, and which.

`

// Print returns a check that writes to w the dependencies between the
// directories of each language, as the dependency checks see them. Paths are
// relative to root. The check reports no findings.
//
// It writes the directories by level, the highest first, each with the
// directories it depends on, the number of files and the names used. Then it
// writes the directories of each cycle, and each external library with the
// directories that use it.
func Print(w io.Writer, root string) vibekill.Check {
	return vibekill.Check{
		Name: "dependency-print",
		Repo: true,
		Run:  func(p *vibekill.Pass) { newGraph(p.Files, root).print(w, p.Lang.Name()) },
	}
}

// print writes the graph of the files of lang to w.
func (g *graph) print(w io.Writer, lang string) {
	dirs := slices.Sorted(maps.Keys(g.files))
	if len(dirs) == 0 {
		return
	}
	groups := g.groups()
	cycles := map[string][]string{}
	number := map[string]int{}
	for i, group := range groups {
		for _, dir := range group {
			cycles[dir] = group
			number[dir] = i + 1
		}
	}
	fmt.Fprintf(w, "[%s] %d directories\n", lang, len(dirs))

	var edges table
	levels := g.levels(cycles)
	for level := slices.Max(slices.Collect(maps.Values(levels))); level >= 0; level-- {
		edges.row(fmt.Sprintf("\nlevel %d", level))
		for _, dir := range dirs {
			if levels[dir] != level {
				continue
			}
			if group := cycles[dir]; group != nil {
				edges.row(fmt.Sprintf("  %s (cycle %d)", dir, number[dir]))
			} else {
				edges.row("  " + dir)
			}
			for _, to := range g.targets(dir) {
				cells := []string{"    -> " + to, files(len(g.sites(dir, to)))}
				if uses := g.uses(dir, to); len(uses) > 0 {
					names := make([]string, len(uses))
					for i, u := range uses {
						names[i] = u.name
					}
					cells = append(cells, list(names, maxUses))
				}
				edges.row(cells...)
			}
		}
	}
	edges.write(w)
	if len(groups) > 0 {
		var loops table
		loops.row("\ncycles, with the directories that depend on each other")
		for i, group := range groups {
			loops.row(fmt.Sprintf("  cycle %d", i+1), strings.Join(group, ", "))
		}
		loops.write(w)
	}

	users := map[string][]string{}
	for _, dir := range dirs {
		for key := range g.external[dir] {
			lib := g.libraries[key]
			if !slices.Contains(users[lib], dir) {
				users[lib] = append(users[lib], dir)
			}
		}
	}
	if len(users) > 0 {
		var libs table
		libs.row("\nexternal libraries, with the directories that use them")
		for _, lib := range slices.Sorted(maps.Keys(users)) {
			libs.row("  "+lib, fmt.Sprintf("%d/%d", len(users[lib]), len(dirs)), who(users[lib], dirs))
		}
		libs.write(w)
	}
	fmt.Fprintln(w)
}

// table holds rows of cells, and writes each column at the width of its
// widest cell. The last cell of a row is not padded, so a row of one cell is
// a line of text.
type table [][]string

func (t *table) row(cells ...string) {
	*t = append(*t, cells)
}

func (t table) write(w io.Writer) {
	var widths []int
	for _, cells := range t {
		for i, c := range cells[:len(cells)-1] {
			if i == len(widths) {
				widths = append(widths, 0)
			}
			widths[i] = max(widths[i], len(c))
		}
	}
	for _, cells := range t {
		var b strings.Builder
		for i, c := range cells[:len(cells)-1] {
			fmt.Fprintf(&b, "%-*s  ", widths[i], c)
		}
		b.WriteString(cells[len(cells)-1])
		fmt.Fprintln(w, b.String())
	}
}

// levels returns the level of each directory: 0 for one that depends on no
// other directory, else one more than the highest level that it depends on.
// The directories of a cycle, as in cycles, share their level.
func (g *graph) levels(cycles map[string][]string) map[string]int {
	// unit maps each directory to the first directory of its cycle, or to
	// itself, so that a cycle counts as one directory.
	unit := func(dir string) string {
		if group := cycles[dir]; group != nil {
			return group[0]
		}
		return dir
	}
	members := map[string][]string{}
	for dir := range g.files {
		members[unit(dir)] = append(members[unit(dir)], dir)
	}
	memo := map[string]int{}
	var level func(u string) int
	level = func(u string) int {
		if l, ok := memo[u]; ok {
			return l
		}
		l := 0
		for _, dir := range members[u] {
			for _, to := range g.targets(dir) {
				if unit(to) != u {
					l = max(l, level(unit(to))+1)
				}
			}
		}
		memo[u] = l
		return l
	}
	out := map[string]int{}
	for dir := range g.files {
		out[dir] = level(unit(dir))
	}
	return out
}

// who formats the users of a library among dirs as the shorter of two full
// lists: the users, or "all but" the others. It is "all" if all use it.
func who(users, dirs []string) string {
	others := slices.DeleteFunc(slices.Clone(dirs), func(d string) bool { return slices.Contains(users, d) })
	switch {
	case len(others) == 0:
		return "all"
	case len(others) < len(users):
		return "all but " + strings.Join(others, ", ")
	}
	return strings.Join(users, ", ")
}
