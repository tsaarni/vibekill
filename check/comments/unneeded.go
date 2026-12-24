// The comment/unneeded check reports comments above simple functions that are
// not exported.

package comments

import "github.com/tsaarni/vibekill"

func (c Config) unneeded(p *vibekill.Pass) {
	for _, f := range p.Files {
		if f.Test {
			continue
		}
		// One comment can be above several functions, such as the TypeScript
		// declaration const a = () => 1, b = () => 2. It stays if one of them
		// is exported or not simple.
		done := map[*vibekill.CommentGroup]bool{}
		for _, fn := range f.Funcs {
			if fn.Exported || !c.simple(f, fn) {
				done[fn.Doc] = true
			}
		}
		for _, fn := range f.Funcs {
			if hasText(fn.Doc) && !done[fn.Doc] {
				done[fn.Doc] = true
				p.Report(fn.Doc.Span, "%s is simple and not exported: delete this comment, unless it says what the name and the code cannot", fn.Name)
			}
		}
	}
}

func (c Config) simple(f *vibekill.File, fn *vibekill.Func) bool {
	// The last term keeps this check from contradicting comment/missing.
	return fn.HasBody && fn.Lines < c.Unneeded.Lines && fn.Complexity < c.Unneeded.Complexity && !c.complex(f, fn)
}
