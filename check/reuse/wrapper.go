// The reuse/wrapper-bypass check reports direct calls to a function that the
// repository mostly calls through a wrapper.

package reuse

import (
	"strings"

	"github.com/tsaarni/vibekill"
)

const (
	maxWrapperStmts = 5
	minWrapperUses  = 5
	minWrapperRatio = 5
)

// wrapperBypass flags direct calls to a callee that the repository usually
// invokes through a short helper function or static method.
func wrapperBypass(p *vibekill.Pass, ix *index) {
	callCounts := map[string]int{}
	for _, x := range ix.fns {
		for k, sites := range x.calls {
			callCounts[k] += len(sites)
		}
	}
	for _, w := range ix.fns {
		if !isWrapper(w, callCounts[w.key]) {
			continue
		}
		for c := range w.calls {
			if strings.HasPrefix(c, ".") || c == w.key {
				continue
			}
			direct := callCounts[c] - len(w.calls[c])
			if direct == 0 || callCounts[w.key] < minWrapperRatio*direct {
				continue
			}
			for _, x := range ix.fns {
				if x == w || x.pkg != w.pkg && !w.ir.Exported {
					continue
				}
				name := w.ir.Name
				if w.ir.IsStatic && w.ir.DeclName != "" {
					name = w.ir.DeclName
				}
				if x.pkg != w.pkg {
					name = short(w.key)
				}
				for _, span := range x.calls[c] {
					p.ReportAbout(span, vibekill.Ref{Name: name}, "direct call to %s, which the repository calls through %s (%d against %d direct): use %s unless this case differs",
						short(c), name, callCounts[w.key], direct, name)
				}
			}
		}
	}
}

// wrapsOne reports whether w calls one function besides itself, not counting
// method calls such as err.Error(). A function that prints and exits wraps
// neither call.
func wrapsOne(w *fn) bool {
	n := 0
	for c := range w.calls {
		if c != w.key && !strings.HasPrefix(c, ".") {
			n++
		}
	}
	return n == 1
}

// isWrapper reports whether w is a free function or static method of a few
// statements that wraps one call and is itself called often.
func isWrapper(w *fn, calls int) bool {
	if w.ir.IsMethod && !w.ir.IsStatic || w.ir.StmtCount > maxWrapperStmts {
		return false
	}
	return calls >= minWrapperUses && wrapsOne(w)
}
