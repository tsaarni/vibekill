// The reuse/copied-block check reports runs of lines that repeat in another
// function, with or without renamed names.

package reuse

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/tsaarni/vibekill"
)

// BlockConfig says how long a repeated run must be: at least Tokens tokens
// over at least Lines lines.
type BlockConfig struct {
	Tokens int `yaml:"tokens"`
	Lines  int `yaml:"lines"`
}

type blockAt struct {
	fn int
	// start is the token index where a line starts.
	start int
}

// region is the part of a function, in tokens, from the first to the last
// window that repeats in another function, and the part of the other.
type region struct {
	other              int
	from, to           int
	otherFrom, otherTo int
}

// copiedBlock reports for each function the largest region that repeats in
// another function, up to renaming.
func (c BlockConfig) copiedBlock(p *vibekill.Pass) {
	var fns []*vibekill.Func
	for _, f := range p.Files {
		if !f.Test {
			fns = append(fns, slices.DeleteFunc(slices.Clone(f.Funcs), func(fn *vibekill.Func) bool { return len(fn.Code) < c.Tokens })...)
		}
	}
	// regions holds the regions by function and by the function they repeat in.
	regions := map[int]map[int]*region{}
	for _, at := range c.windows(fns) {
		for _, x := range at {
			for _, y := range at {
				if x.fn == y.fn {
					continue
				}
				if regions[x.fn] == nil {
					regions[x.fn] = map[int]*region{}
				}
				r := regions[x.fn][y.fn]
				if r == nil {
					r = &region{other: y.fn, from: x.start, to: x.start, otherFrom: y.start, otherTo: y.start}
					regions[x.fn][y.fn] = r
				}
				r.from, r.to = min(r.from, x.start), max(r.to, x.start+c.Tokens)
				r.otherFrom, r.otherTo = min(r.otherFrom, y.start), max(r.otherTo, y.start+c.Tokens)
			}
		}
	}
	for i, fn := range fns {
		if len(regions[i]) > 0 {
			report(p, fn, fns, slices.Collect(maps.Values(regions[i])))
		}
	}
}

// windows returns where each run of Tokens tokens that starts a line, spans
// Lines lines and has logic occurs, by the run up to renaming.
func (c BlockConfig) windows(fns []*vibekill.Func) map[string][]blockAt {
	seen := map[string][]blockAt{}
	for i, fn := range fns {
		for s := range len(fn.Code) - c.Tokens + 1 {
			w := fn.Code[s : s+c.Tokens]
			if s > 0 && w[0].Line == fn.Code[s-1].Line || w[len(w)-1].Line-w[0].Line+1 < c.Lines || !logic(w) {
				continue
			}
			k := renamed(w)
			seen[k] = append(seen[k], blockAt{i, s})
		}
	}
	return seen
}

func report(p *vibekill.Pass, fn *vibekill.Func, fns []*vibekill.Func, rs []*region) {
	r := slices.MinFunc(rs, func(x, y *region) int {
		return cmp.Or(cmp.Compare(y.to-y.from, x.to-x.from), cmp.Compare(x.other, y.other))
	})
	other := fns[r.other]
	more := ""
	if n := len(rs) - 1; n > 0 {
		more = fmt.Sprintf(" and %d more", n)
	}
	first, last := fn.Code[r.from], fn.Code[r.to-1]
	span := vibekill.Span{
		Start: vibekill.Pos{File: fn.Span.Start.File, Line: first.Line, Column: 1, Offset: first.Offset},
		End:   vibekill.Pos{File: fn.Span.Start.File, Line: last.Line, Column: 1, Offset: last.Offset + len(last.Text)},
	}
	p.ReportAbout(span, ref(other), "lines %d-%d of %s repeat lines %d-%d of %s at %s%s: move what they share into one function",
		first.Line, last.Line, fn.Name, other.Code[r.otherFrom].Line, other.Code[r.otherTo-1].Line,
		other.Name, shortPath(other.Span.Start.File), more)
}

// flow holds the tokens that branch, loop or return in the languages.
var flow = map[string]bool{"if": true, "else": true, "for": true, "while": true, "switch": true,
	"case": true, "return": true, "catch": true, "=>": true, "&&": true, "||": true, "?": true}

// logic reports whether code branches, loops or returns at least twice,
// unlike markup or data such as a table or style, which repeats by nature.
func logic(code []vibekill.Token) bool {
	n := 0
	for _, t := range code {
		if flow[t.Text] {
			n++
		}
	}
	return n >= 2
}

// renamed joins tokens with each name replaced by the order of its first use,
// so that runs equal up to consistent renaming get the same key.
func renamed(code []vibekill.Token) string {
	names := map[string]string{}
	var b strings.Builder
	for _, t := range code {
		text := t.Text
		if t.Ident {
			if names[text] == "" {
				names[text] = "$" + strconv.Itoa(len(names))
			}
			text = names[text]
		}
		b.WriteString(text)
		b.WriteByte(0)
	}
	return b.String()
}
