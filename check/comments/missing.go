// The comment/missing check reports complex, long or exported functions and types
// that have no doc comment.

package comments

import "github.com/tsaarni/vibekill"

// missing reports functions that need a doc comment because they are complex,
// long or exported, and exported types where the language asks for one.
func (c Config) missing(p *vibekill.Pass) {
	caps := p.Lang.Caps()
	for _, f := range p.Files {
		for _, fn := range f.Funcs {
			switch {
			case hasText(fn.Doc):
			case c.complex(f, fn):
				p.Report(fn.SigSpan, "%s has complexity %d and %d lines: add a doc comment that explains what is not obvious", fn.Name, fn.Complexity, fn.Lines)
			case c.needsExportedDoc(fn, caps):
				p.Report(fn.SigSpan, "exported %s has no doc comment: say what it does for the caller", fn.Name)
			}
		}
		for _, t := range f.Types {
			if !hasText(t.Doc) && t.Exported && caps.RequireExportedTypeDoc {
				p.Report(t.NameSpan, "exported type %s has no doc comment: say what it is for", t.Name)
			}
		}
	}
}

// needsExportedDoc reports whether fn is exported, neither overrides a method
// nor implements an interface method that is documented there, and is long
// enough, or has no body to read instead.
func (c Config) needsExportedDoc(fn *vibekill.Func, caps vibekill.Capabilities) bool {
	if !fn.Exported || fn.SkipExportedDoc || fn.IsMethod && caps.InterfaceMethods[fn.Name] {
		return false
	}
	return !fn.HasBody || fn.Lines >= c.Missing.ExportedLines
}
