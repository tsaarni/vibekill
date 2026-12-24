// The pattern/empty-args check reports calls that leave several arguments of a
// long parameter list empty.

package patterns

import (
	"strings"

	"github.com/tsaarni/vibekill"
)

// emptyArgs reports calls that pass at least Empty nil, null or undefined
// arguments among at least Args, to a function of the repository. Callers
// that fill positions with nothing show that the parameter list outgrew them.
func (c EmptyArgsConfig) emptyArgs(p *vibekill.Pass) {
	local := map[string]bool{}
	for _, f := range p.Files {
		for _, k := range f.LocalKeys {
			local[k] = true
		}
	}
	seen := map[vibekill.Span]bool{}
	for _, f := range p.Files {
		if f.Test {
			continue
		}
		for _, fn := range f.Funcs {
			for _, call := range fn.Calls {
				if call.Args < c.Args || call.EmptyArgs < c.Empty || !local[call.CalleeKey] || seen[call.Span] {
					continue
				}
				seen[call.Span] = true
				p.ReportAbout(call.Span, vibekill.Ref{Name: calleeName(call.CalleeKey)}, "%s gets %d of %d arguments empty: give it an options struct, or split it",
					calleeName(call.CalleeKey), call.EmptyArgs, call.Args)
			}
		}
	}
}

// calleeName returns the function name in a callee key, or the class name of
// a constructor.
func calleeName(key string) string {
	key = strings.TrimSuffix(key, ".new")
	return key[strings.LastIndex(key, ".")+1:]
}
