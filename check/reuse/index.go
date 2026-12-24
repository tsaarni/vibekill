// Package reuse finds code that may repeat code the repository already has:
// copied functions, functions that call the same rare external functions as
// another, and direct calls to a function that the repository usually calls
// through a wrapper.
package reuse

import (
	"maps"
	"math"
	"path"
	"slices"
	"strings"

	"github.com/tsaarni/vibekill"
)

const (
	maxShare = 0.05
	maxDF    = 100
	maxRun   = 8
)

// Config holds the settings of the reuse checks, by check name.
type Config struct {
	Block BlockConfig `yaml:"reuse/copied-block"`
}

// Default returns the settings that apply if the project does not change them,
// such as how long repeated code must be before it is reported.
func Default() Config {
	return Config{Block: BlockConfig{Tokens: 60, Lines: 5}}
}

// Checks returns the checks that find code written twice in a repository. They
// share data during a run, so call Checks again for each run that happens at
// the same time as another.
func Checks(cfg Config) []vibekill.Check {
	var ix *index
	var last *vibekill.Pass
	get := func(p *vibekill.Pass) *index {
		if p != last {
			ix, last = newIndex(p), p
		}
		return ix
	}
	return []vibekill.Check{
		{Name: "reuse/similar-func", Doc: "function that looks like one the repository already has", Repo: true, Run: func(p *vibekill.Pass) { similar(p, get(p)) }},
		{Name: "reuse/copied-func", Doc: "function that copies or nearly copies another function in the repository", Repo: true, Replaces: []string{"reuse/similar-func", "pattern/single-use-func", "reuse/copied-block"}, Run: copied},
		{Name: "reuse/copied-block", Doc: "run of lines that repeats in another function, with names renamed or not", Repo: true, Run: cfg.Block.copiedBlock},
		{Name: "reuse/wrapper-bypass", Doc: "direct call to a function that the repository mostly calls through a short wrapper", Repo: true, Run: func(p *vibekill.Pass) { wrapperBypass(p, get(p)) }},
	}
}

type fn struct {
	ir    *vibekill.Func
	pkg   string
	key   string
	calls map[string][]vibekill.Span
	uses  map[string]bool
	parts []part
}

type part struct {
	span vibekill.Span
	uses map[string]bool
}

type index struct {
	fns     []*fn
	df      map[string]int
	weight  map[string]float64
	byUse   map[string][]int
	generic map[string]bool
}

func newIndex(p *vibekill.Pass) *index {
	local := map[string]bool{}
	for _, f := range p.Files {
		for _, k := range f.LocalKeys {
			local[k] = true
		}
	}
	ix := &index{
		df:      map[string]int{},
		weight:  map[string]float64{},
		byUse:   map[string][]int{},
		generic: p.Lang.Caps().GenericPackages,
	}
	for _, f := range p.Files {
		if f.Test {
			continue
		}
		for _, d := range f.Funcs {
			if !d.HasBody {
				continue
			}
			x := &fn{
				ir:    d,
				pkg:   f.ModulePath,
				key:   funcKey(f.ModulePath, d),
				calls: map[string][]vibekill.Span{},
				uses:  map[string]bool{},
			}
			for _, c := range d.Calls {
				if c.CalleeKey == "" {
					continue
				}
				x.calls[c.CalleeKey] = append(x.calls[c.CalleeKey], c.Span)
				if !local[c.CalleeKey] {
					x.uses[c.CalleeKey] = true
				}
			}
			x.parts = buildParts(d.Blocks, len(x.uses), local)
			for k := range x.uses {
				ix.df[k]++
			}
			ix.fns = append(ix.fns, x)
		}
	}
	for k, n := range ix.df {
		ix.weight[k] = -math.Log(float64(n) / float64(len(ix.fns)))
	}
	for i, x := range ix.fns {
		for k := range x.uses {
			if ix.df[k] <= maxDF {
				ix.byUse[k] = append(ix.byUse[k], i)
			}
		}
	}
	return ix
}

func buildParts(blocks []vibekill.Block, all int, local map[string]bool) []part {
	var out []part
	seen := map[string]bool{}
	add := func(s vibekill.Span, u map[string]bool) {
		key := strings.Join(slices.Sorted(maps.Keys(u)), " ")
		if len(u) >= minShared && len(u) < all && !seen[key] {
			seen[key] = true
			out = append(out, part{s, u})
		}
	}
	for _, b := range blocks {
		stmts := make([]map[string]bool, len(b.Stmts))
		blockUses := map[string]bool{}
		for i, st := range b.Stmts {
			u := map[string]bool{}
			for _, k := range st.Uses {
				if k != "" && !local[k] {
					u[k] = true
					blockUses[k] = true
				}
			}
			stmts[i] = u
		}
		for i := range b.Stmts {
			u := map[string]bool{}
			for j := i; j < min(i+maxRun, len(b.Stmts)); j++ {
				maps.Copy(u, stmts[j])
				if j > i {
					span := vibekill.Span{Start: b.Stmts[i].Span.Start, End: b.Stmts[j].Span.End}
					add(span, maps.Clone(u))
				}
			}
		}
		if !b.IsBody {
			add(b.Span, blockUses)
		}
	}
	return out
}

func (ix *index) informative(use string) bool {
	n := ix.df[use]
	return n <= 2 || float64(n) <= maxShare*float64(len(ix.fns))
}

func (ix *index) isGeneric(key string) bool {
	i := strings.LastIndex(key, ".")
	return i > 0 && ix.generic[key[:i]]
}

func funcKey(mod string, d *vibekill.Func) string {
	if d.IsMethod {
		if d.IsStatic && d.Receiver != "" {
			return mod + "." + d.Receiver + "." + d.Name
		}
		return "." + d.Name
	}
	return mod + "." + d.Name
}

func short(key string) string {
	i := strings.LastIndex(key, ".")
	if i <= 0 {
		return key
	}
	return path.Base(key[:i]) + key[i:]
}
