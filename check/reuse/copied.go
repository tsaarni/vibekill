// The reuse/copied-func check reports functions that copy or nearly copy
// another one token by token.

package reuse

import (
	"fmt"
	"strings"

	"github.com/tsaarni/vibekill"
)

const (
	minCopyTokens = 15
	maxNearTokens = 400
	minNear       = 0.82
)

// copied reports functions whose tokens equal another function's, and
// functions whose tokens nearly match another function with the same name.
// Unlike reuse/similar-func it needs no shared calls, so it finds the small helpers
// that agents write again in each file that needs them. Same-name methods
// often implement one interface, so methods count only as exact copies.
func copied(p *vibekill.Pass) {
	var fns []*vibekill.Func
	for _, f := range p.Files {
		if f.Test {
			continue
		}
		for _, fn := range f.Funcs {
			if fn.HasBody && len(fn.Tokens) >= minCopyTokens {
				fns = append(fns, fn)
			}
		}
	}

	exact := map[int]bool{}
	byTokens := map[string][]int{}
	var keys []string
	for i, fn := range fns {
		k := strings.Join(fn.Tokens, "\x00")
		if byTokens[k] == nil {
			keys = append(keys, k)
		}
		byTokens[k] = append(byTokens[k], i)
	}
	for _, k := range keys {
		group := byTokens[k]
		if len(group) < 2 {
			continue
		}
		for _, i := range group {
			exact[i] = true
			other := group[0]
			if other == i {
				other = group[1]
			}
			more := ""
			if n := len(group) - 2; n > 0 {
				more = fmt.Sprintf(" and %d more", n)
			}
			y := fns[other]
			p.ReportAbout(fns[i].Span, ref(y), "%s is a copy of %s at %s:%d%s: keep one and call it",
				fns[i].Name, y.Name, shortPath(y.Span.Start.File), y.Span.Start.Line, more)
		}
	}

	byName := map[string][]int{}
	var free []int
	for i, fn := range fns {
		if !fn.IsMethod && !exact[i] && len(fn.Tokens) <= maxNearTokens {
			byName[fn.Name] = append(byName[fn.Name], i)
			free = append(free, i)
		}
	}
	for _, i := range free {
		x := fns[i]
		best, score := -1, 0.0
		for _, j := range byName[x.Name] {
			if j == i {
				continue
			}
			if s := tokenSimilarity(x.Tokens, fns[j].Tokens); s >= minNear && s > score {
				best, score = j, s
			}
		}
		if best >= 0 {
			y := fns[best]
			p.ReportAbout(x.Span, ref(y), "%s nearly copies %s at %s:%d (%.2f): keep one, or name what differs",
				x.Name, y.Name, shortPath(y.Span.Start.File), y.Span.Start.Line, score)
		}
	}
}

// tokenSimilarity is 2*LCS/(len(a)+len(b)) over token sequences.
func tokenSimilarity(a, b []string) float64 {
	if len(a) == 0 || len(b) == 0 {
		return 0
	}
	shorter, longer := min(len(a), len(b)), max(len(a), len(b))
	if 2*float64(shorter)/float64(shorter+longer) < minNear {
		return 0
	}
	prev := make([]int, len(b)+1)
	cur := make([]int, len(b)+1)
	for i := range a {
		for j := range b {
			if a[i] == b[j] {
				cur[j+1] = prev[j] + 1
			} else {
				cur[j+1] = max(prev[j+1], cur[j])
			}
		}
		prev, cur = cur, prev
	}
	return 2 * float64(prev[len(b)]) / float64(len(a)+len(b))
}
