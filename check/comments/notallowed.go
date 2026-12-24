// The comment/not-allowed check reports comments on code that is not exported, where
// the project has decided to allow none.

package comments

import (
	"slices"

	"github.com/tsaarni/vibekill"
)

func (c Config) notAllowed(p *vibekill.Pass) {
	for _, f := range p.Files {
		if f.Test {
			continue
		}
		if c.bans(Func) {
			notAllowedOnFuncs(p, f)
		}
		if c.bans(Field) {
			notAllowedOnFields(p, f)
		}
	}
}

func notAllowedOnFuncs(p *vibekill.Pass, f *vibekill.File) {
	// A comment above several functions, such as const a = () => 1, b = () => 2,
	// stays if one of them is exported.
	done := map[*vibekill.CommentGroup]bool{}
	for _, fn := range f.Funcs {
		if fn.Exported {
			done[fn.Doc] = true
		}
	}
	for _, fn := range f.Funcs {
		if hasText(fn.Doc) && !done[fn.Doc] {
			done[fn.Doc] = true
			p.Report(fn.Doc.Span, "comment on %s, which is not exported: %s, and let the name and the code say it", fn.Name, remove(fn.Doc))
		}
	}
}

func notAllowedOnFields(p *vibekill.Pass, f *vibekill.File) {
	for _, t := range f.Types {
		// Fields declared together, such as a, b int, share a comment.
		done := map[*vibekill.CommentGroup]bool{}
		for _, field := range t.Fields {
			for _, cg := range field.Comments {
				done[cg] = done[cg] || field.Exported
			}
		}
		for _, field := range t.Fields {
			for _, cg := range field.Comments {
				if hasText(cg) && !done[cg] {
					done[cg] = true
					// The Ref keeps a dismissal to one field of the type.
					p.ReportAbout(cg.Span, vibekill.Ref{Name: "field " + field.Name}, "comment on field %s, which is not exported: %s, and let the name or the type say it", field.Name, remove(cg))
				}
			}
		}
	}
}

func remove(cg *vibekill.CommentGroup) string {
	if slices.ContainsFunc(cg.List, func(c vibekill.Comment) bool { return c.IsDirective }) {
		return "delete the text but keep the directive"
	}
	return "delete it"
}
