// The pattern/empty-args check reports calls that leave several arguments of a
// long parameter list empty.

package patterns

import (
	"strings"

	"github.com/tsaarni/vibekill"
)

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
				p.ReportAbout(call.Span, vibekill.Ref{Name: calleeName(call.CalleeKey)}, "%s gets %d of %d arguments empty: put the optional ones in one parameter, or split it",
					calleeName(call.CalleeKey), call.EmptyArgs, call.Args)
			}
		}
	}
}

func calleeName(key string) string {
	key = strings.TrimSuffix(key, ".new")
	return key[strings.LastIndex(key, ".")+1:]
}
