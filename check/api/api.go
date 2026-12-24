// Package api checks how a change alters the exported API of packages or
// modules, reporting names exported without need.
package api

import (
	"maps"
	"path/filepath"
	"slices"

	"github.com/tsaarni/vibekill"
)

// Checks returns the checks that find names exported without need. They compare
// the code with an earlier version, so they report nothing without -diff.
func Checks() []vibekill.Check {
	return []vibekill.Check{
		{Name: "api/new", Doc: "new exported name that no other package or module uses", Repo: true, Run: apiNew},
	}
}

func apiNew(p *vibekill.Pass) {
	if p.Changed == nil {
		return
	}
	imported := map[string]bool{}
	used := map[string]bool{}
	byDir := map[string][]*vibekill.File{}
	for _, f := range p.Files {
		dir := filepath.Dir(f.Path)
		byDir[dir] = append(byDir[dir], f)
		for _, im := range f.Imports {
			imported[im.ModulePath] = imported[im.ModulePath] || !f.Test
		}
		for _, ref := range f.UsedExports {
			used[ref.ModulePath+"."+ref.Name] = true
		}
	}
	for _, dir := range slices.Sorted(maps.Keys(byDir)) {
		files := byDir[dir]
		oldByMod := map[string]map[string]bool{}
		for _, f := range p.Base(dir) {
			if oldByMod[f.ModulePath] == nil {
				oldByMod[f.ModulePath] = map[string]bool{}
			}
			for _, ex := range f.Exports {
				oldByMod[f.ModulePath][ex.Name] = true
			}
		}
		for _, f := range files {
			if !imported[f.ModulePath] {
				continue
			}
			old := oldByMod[f.ModulePath]
			for _, ex := range f.Exports {
				if !old[ex.Name] && !used[f.ModulePath+"."+ex.Name] && !used[f.ModulePath+".*"] {
					p.Report(ex.Span, "%s is new API that no other package uses: unexport it unless it is meant as API", ex.Name)
				}
			}
		}
	}
}
