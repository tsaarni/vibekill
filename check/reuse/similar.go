// The reuse/similar-func check reports functions that call the same things as
// a function the repository already has.

package reuse

import (
	"cmp"
	"maps"
	"math"
	"path/filepath"
	"slices"
	"strings"

	"github.com/tsaarni/vibekill"
)

const (
	minScore  = 0.7
	minShared = 3
)

func similar(p *vibekill.Pass, ix *index) {
	for i, x := range ix.fns {
		span, uses, m := ix.bestPart(x, i)
		if m.fn < 0 || m.score < minScore {
			continue
		}
		y := ix.fns[m.fn]
		what := x.ir.Name
		if span != x.ir.Span {
			what = "code in " + what
		}
		p.ReportAbout(span, ref(y.ir), "%s looks like %s at %s:%d (%.2f, both call %s): reuse it if it does the same",
			what, y.ir.Name, shortPath(y.ir.Span.Start.File), y.ir.Span.Start.Line, m.score, ix.shared(uses, y.uses, 4))
	}
}

type match struct {
	fn    int
	score float64
}

func (ix *index) bestPart(x *fn, skip int) (vibekill.Span, map[string]bool, match) {
	span, uses, m := x.ir.Span, x.uses, ix.best(x.uses, x.calls, skip)
	for _, b := range x.parts {
		if bm := ix.best(b.uses, x.calls, skip); bm.score > m.score {
			span, uses, m = b.span, b.uses, bm
		}
	}
	return span, uses, m
}

func (ix *index) best(uses map[string]bool, calls map[string][]vibekill.Span, skip int) match {
	shared := map[int]float64{}
	common := map[int]int{}
	specific := map[int]bool{}
	// A fixed order keeps float sums, and so ties, stable.
	for _, k := range slices.Sorted(maps.Keys(uses)) {
		for _, j := range ix.byUse[k] {
			if j != skip && calls[ix.fns[j].key] == nil {
				shared[j] += ix.weight[k]
				if ix.informative(k) {
					common[j]++
					specific[j] = specific[j] || !ix.isGeneric(k)
				}
			}
		}
	}
	m := match{-1, 0}
	for _, j := range slices.Sorted(maps.Keys(shared)) {
		if common[j] < minShared || !specific[j] {
			continue
		}
		if s := shared[j] / math.Sqrt(ix.total(ix.fns[j].uses)*ix.total(uses)); s > m.score {
			m = match{j, s}
		}
	}
	return m
}

func (ix *index) total(uses map[string]bool) float64 {
	var sum float64
	for _, k := range slices.Sorted(maps.Keys(uses)) {
		sum += ix.weight[k]
	}
	return sum
}

func (ix *index) shared(a, b map[string]bool, n int) string {
	var keys []string
	for k := range b {
		if a[k] {
			keys = append(keys, k)
		}
	}
	slices.SortFunc(keys, func(x, y string) int {
		return cmp.Or(cmp.Compare(ix.weight[y], ix.weight[x]), cmp.Compare(x, y))
	})
	names := make([]string, min(n, len(keys)))
	for i := range names {
		names[i] = short(keys[i])
	}
	return strings.Join(names, ", ")
}

// ref refers to fn, by its declaration name.
func ref(fn *vibekill.Func) vibekill.Ref {
	return vibekill.Ref{File: fn.Span.Start.File, Name: cmp.Or(fn.DeclName, fn.Name)}
}

func shortPath(p string) string {
	return filepath.Join(filepath.Base(filepath.Dir(p)), filepath.Base(p))
}
