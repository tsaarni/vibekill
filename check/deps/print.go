// This file prints the dependencies between directories, so that a person or
// an agent can find the layers of a project.

package deps

import (
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"

	"github.com/tsaarni/vibekill"
)

// Print returns a check that writes to w the dependencies between the
// directories of each language, as the dependency checks see them. Paths are
// relative to root. The check reports no findings.
//
// For each directory, it writes the directories that it depends on, with the
// number of files and the names used, and then its external imports.
func Print(w io.Writer, root string) vibekill.Check {
	return vibekill.Check{
		Name: "dependency-print",
		Repo: true,
		Run:  func(p *vibekill.Pass) { newGraph(p.Files, root).print(w, p.Lang.Name()) },
	}
}

// print writes the graph of the files of lang to w.
func (g *graph) print(w io.Writer, lang string) {
	fmt.Fprintf(w, "[%s]\n", lang)
	for _, dir := range slices.Sorted(maps.Keys(g.files)) {
		fmt.Fprintln(w, dir)
		for _, to := range g.targets(dir) {
			line := fmt.Sprintf("\t-> %s (%s)", to, files(len(g.sites(dir, to))))
			if uses := g.uses(dir, to); len(uses) > 0 {
				names := make([]string, len(uses))
				for i, u := range uses {
					names[i] = u.name
				}
				line += ": " + list(names, maxUses)
			}
			fmt.Fprintln(w, line)
		}
		var external []string
		for key := range g.external[dir] {
			external = append(external, g.names[key])
		}
		if len(external) > 0 {
			slices.Sort(external)
			fmt.Fprintf(w, "\texternal: %s\n", strings.Join(external, ", "))
		}
	}
	fmt.Fprintln(w)
}
