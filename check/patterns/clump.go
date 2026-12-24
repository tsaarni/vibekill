// The pattern/param-clump check reports parameter types that several functions
// take together.

package patterns

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"github.com/tsaarni/vibekill"
)

// maxClumpParams skips functions with more distinct parameter types, to bound
// the number of type groups tried per function.
const maxClumpParams = 12

type clump struct {
	types   []string
	members []int
}

// better orders clumps by more types, then more members, then by types and
// members, so that ties do not depend on map order.
func (a clump) better(b clump) bool {
	return cmp.Or(
		cmp.Compare(len(b.types), len(a.types)),
		cmp.Compare(len(b.members), len(a.members)),
		slices.Compare(a.types, b.types),
		slices.Compare(a.members, b.members),
	) < 0
}

// paramClump reports free functions that share at least Params parameter
// types with at least Funcs-1 other functions. Methods are left out: their
// parameters are often set by the interface they implement.
func (c ClumpConfig) paramClump(p *vibekill.Pass) {
	type member struct {
		fn    *vibekill.Func
		types []string
	}
	var fns []member
	groups := map[string][]int{}
	for _, f := range p.Files {
		if f.Test {
			continue
		}
		for _, fn := range f.Funcs {
			if fn.IsMethod && !fn.IsStatic {
				continue
			}
			types := paramTypes(fn)
			if len(types) < c.Params || len(types) > maxClumpParams {
				continue
			}
			i := len(fns)
			fns = append(fns, member{fn, types})
			combinations(types, c.Params, func(group []string) {
				k := strings.Join(group, "\x00")
				groups[k] = append(groups[k], i)
			})
		}
	}
	best := make([]clump, len(fns))
	for _, members := range groups {
		if len(members) < c.Funcs {
			continue
		}
		shared := fns[members[0]].types
		for _, i := range members[1:] {
			shared = slices.DeleteFunc(slices.Clone(shared), func(t string) bool { return !slices.Contains(fns[i].types, t) })
		}
		cl := clump{shared, members}
		for _, i := range members {
			if cl.better(best[i]) {
				best[i] = cl
			}
		}
	}
	for i, cl := range best {
		if cl.members == nil {
			continue
		}
		var others []string
		for _, j := range cl.members {
			if j != i {
				others = append(others, fns[j].fn.DeclName)
			}
		}
		slices.Sort(others)
		like := strings.Join(others, " and ")
		if len(others) > 2 {
			like = fmt.Sprintf("%s, %s and %d more", others[0], others[1], len(others)-2)
		}
		p.ReportAbout(fns[i].fn.NameSpan, vibekill.Ref{Name: strings.Join(cl.types, ", ")}, "%s takes %s like %s: pass them as one struct",
			fns[i].fn.DeclName, strings.Join(cl.types, ", "), like)
	}
}

// paramTypes returns the distinct parameter types of fn, sorted, with the
// name standing in for a type not written.
func paramTypes(fn *vibekill.Func) []string {
	var types []string
	for i, name := range fn.Params {
		t := name
		if i < len(fn.ParamTypes) && fn.ParamTypes[i] != "" {
			t = fn.ParamTypes[i]
		}
		types = append(types, t)
	}
	slices.Sort(types)
	return slices.Compact(types)
}

// combinations calls fn with each k-element subset of xs, in order.
func combinations(xs []string, k int, fn func([]string)) {
	group := make([]string, 0, k)
	var rec func(start int)
	rec = func(start int) {
		if len(group) == k {
			fn(group)
			return
		}
		for i := start; i <= len(xs)-(k-len(group)); i++ {
			group = append(group, xs[i])
			rec(i + 1)
			group = group[:len(group)-1]
		}
	}
	rec(0)
}
