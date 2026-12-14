// The doc check reports complex, long or exported functions and types that lack
// a doc comment that starts with their name.

package comments

import (
	"strings"

	"github.com/tsaarni/vibekill"
)

// doc checks that complex, long, or exported functions and types carry
// appropriate doc comments according to the language's capabilities.
func (c Config) doc(p *vibekill.Pass) {
	caps := p.Lang.Caps()
	for _, f := range p.Files {
		for _, fn := range f.Funcs {
			name := fn.Name
			switch {
			case hasText(fn.Doc):
				if fn.Exported && caps.DocRequiresNamePrefix {
					docName(p, fn.Doc, name)
				}
			case c.complex(f, fn):
				p.Report(fn.SigSpan, "%s has complexity %d and %d lines: add a doc comment that explains what is not obvious", name, fn.Complexity, fn.Lines)
			case c.needsExportedDoc(fn, caps):
				p.Report(fn.SigSpan, "exported %s has no doc comment: say what it does for the caller", name)
			}
		}
		for _, t := range f.Types {
			name := t.Name
			switch {
			case hasText(t.Doc) && t.Exported:
				if caps.DocRequiresNamePrefix {
					docName(p, t.Doc, name)
				}
			case !hasText(t.Doc) && t.Exported && caps.RequireExportedTypeDoc:
				p.Report(t.NameSpan, "exported type %s has no doc comment: say what it is for", name)
			}
		}
	}
}

func docName(p *vibekill.Pass, doc *vibekill.CommentGroup, name string) {
	words := strings.Fields(doc.Text)
	if len(words) > 1 && (words[0] == "A" || words[0] == "An" || words[0] == "The") {
		words = words[1:]
	}
	if len(words) == 0 || strings.TrimRight(words[0], ".,:") != name {
		p.Report(doc.Span, "doc comment of %s should start with %s", name, name)
	}
}

// needsExportedDoc reports whether fn is exported, neither overrides a method
// nor implements an interface method that is documented there, and is long
// enough, or has no body to read instead.
func (c Config) needsExportedDoc(fn *vibekill.Func, caps vibekill.Capabilities) bool {
	if !fn.Exported || fn.SkipExportedDoc || fn.IsMethod && caps.InterfaceMethods[fn.Name] {
		return false
	}
	return !fn.HasBody || fn.Lines >= c.Doc.ExportedLines
}
