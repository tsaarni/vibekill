package reuse

import (
	"cmp"
	"maps"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/tsaarni/vibekill"
	"github.com/tsaarni/vibekill/lang/golang"
	"github.com/tsaarni/vibekill/lang/java"
	"github.com/tsaarni/vibekill/lang/typescript"
)

// BenchmarkRecall copies each helper's callees into its callers and logs how
// often reuse/similar-func detects the copy. VIBEKILL_CORPUS holds the
// directories to measure, separated by colons. One iteration is enough:
//
//	VIBEKILL_CORPUS=dir go test ./check/reuse -run '^$' -bench Recall -benchtime 1x
func BenchmarkRecall(b *testing.B) {
	corpus := os.Getenv("VIBEKILL_CORPUS")
	if corpus == "" {
		b.Skip("VIBEKILL_CORPUS is not set")
	}
	byLang := map[string]*index{}
	capture := vibekill.Check{
		Name: "capture",
		Repo: true,
		Run:  func(p *vibekill.Pass) { byLang[p.Lang.Name()] = newIndex(p) },
	}
	langs := []vibekill.Language{golang.New(), typescript.New(), java.New()}
	if _, err := vibekill.Run(strings.Split(corpus, ":"), langs, []vibekill.Check{capture}, nil); err != nil {
		b.Fatal(err)
	}
	for _, langName := range slices.Sorted(maps.Keys(byLang)) {
		ix := byLang[langName]
		reported := 0
		for i, x := range ix.fns {
			if _, _, m := ix.bestPart(x, i); m.fn >= 0 && m.score >= minScore {
				reported++
			}
		}
		b.Logf("[%s] %d functions, unchanged ones reported %.1f per 100", langName, len(ix.fns), pct(reported, len(ix.fns)))
		// Real copies come with error handling and logging, so each gets the
		// two most common calls of the corpus too.
		ranked := slices.SortedFunc(maps.Keys(ix.df), func(a, b string) int {
			return cmp.Or(ix.df[b]-ix.df[a], strings.Compare(a, b))
		})
		common := ranked[:min(2, len(ranked))]
		// A partial copy leaves out every third callee. A copy is a part if it
		// is in a block or at most maxRun statements long.
		for _, v := range []struct{ partial, inBlock bool }{{false, false}, {true, false}, {false, true}, {true, true}} {
			cases, found := 0, 0
			for w, wf := range ix.fns {
				if (wf.ir.IsMethod && !wf.ir.IsStatic) || ix.informativeUses(wf) < minShared {
					continue
				}
				for f, ff := range ix.fns {
					if f == w || ff.calls[wf.key] == nil {
						continue
					}
					copied := map[string]bool{}
					for _, c := range common {
						copied[c] = true
					}
					for i, k := range slices.Sorted(maps.Keys(wf.uses)) {
						if !v.partial || i%3 != 2 {
							copied[k] = true
						}
					}
					x := &fn{ir: ff.ir, pkg: ff.pkg, key: ff.key, calls: maps.Clone(ff.calls), uses: maps.Clone(ff.uses), parts: ff.parts}
					delete(x.calls, wf.key)
					maps.Copy(x.uses, copied)
					if v.inBlock || wf.ir.StmtCount <= maxRun {
						x.parts = append(slices.Clip(x.parts), part{vibekill.Span{}, copied})
					}
					cases++
					if _, _, m := ix.bestPart(x, f); m.fn == w && m.score >= minScore {
						found++
					}
				}
			}
			b.Logf("  [%s] partial=%-5v inBlock=%-5v copies %d: reported %.0f%%", langName, v.partial, v.inBlock, cases, pct(found, cases))
		}
	}
}

func (ix *index) informativeUses(x *fn) int {
	n := 0
	for k := range x.uses {
		if ix.informative(k) {
			n++
		}
	}
	return n
}

func pct(a, b int) float64 {
	return 100 * float64(a) / float64(max(b, 1))
}
