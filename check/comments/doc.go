// The doc check reports complex, long or exported functions and types that lack
// a doc comment that starts with their name, and doc comments that start with
// the name of another declaration.

package comments

import (
	"regexp"
	"slices"
	"strings"

	"github.com/tsaarni/vibekill"
)

// doc checks that complex, long, or exported functions and types carry
// appropriate doc comments according to the language's capabilities.
func (c Config) doc(p *vibekill.Pass) {
	caps := p.Lang.Caps()
	for _, f := range p.Files {
		// A doc can document several functions, such as the TypeScript
		// declaration const a = () => 1, b = () => 2. Only the first one is
		// checked for a stray doc.
		seen := map[*vibekill.CommentGroup]bool{}
		for _, fn := range f.Funcs {
			name := fn.Name
			switch {
			case hasText(fn.Doc):
				if fn.Exported && caps.DocRequiresNamePrefix {
					docName(p, fn.Doc, name)
				} else if !seen[fn.Doc] {
					strayDoc(p, fn.Doc, name, fn.DeclIdents)
				}
				seen[fn.Doc] = true
			case c.complex(f, fn):
				p.Report(fn.SigSpan, "%s has complexity %d and %d lines: add a doc comment that explains what is not obvious", name, fn.Complexity, fn.Lines)
			case c.needsExportedDoc(fn, caps):
				p.Report(fn.SigSpan, "exported %s has no doc comment: say what it does for the caller", name)
			}
		}
		for _, t := range f.Types {
			name := t.Name
			switch {
			case hasText(t.Doc):
				if t.Exported && caps.DocRequiresNamePrefix {
					docName(p, t.Doc, name)
				} else {
					strayDoc(p, t.Doc, name, t.DeclIdents)
				}
			case !hasText(t.Doc) && t.Exported && caps.RequireExportedTypeDoc:
				p.Report(t.NameSpan, "exported type %s has no doc comment: say what it is for", name)
			}
		}
	}
}

func docName(p *vibekill.Pass, doc *vibekill.CommentGroup, name string) {
	if strings.TrimRight(firstWord(doc), ".,:;") != name {
		p.Report(doc.Span, "doc comment of %s should start with %s", name, name)
	}
}

// codeName matches identifiers that no English word looks like: snake_case,
// or lowerCamelCase that starts with two lowercase characters or more and has
// a lowercase letter after its first capital, such as addFunc, base64Encode
// or decGSyscall. It leaves out iPhone, iOS, gRPC and macOS, and also names
// that end in capitals, such as parseURL.
var codeName = regexp.MustCompile(`^[a-z](\w*_\w+|[a-z0-9]+[A-Z]\w*[a-z]\w*)$`)

// strayDoc reports a doc comment of name that starts with an identifier its
// declaration does not have, such as a doc left behind when its function was
// renamed or moved. Labels such as "convertOp:" do not count. A Go linkname
// such as runtime_pprof_readProfile may be documented by its last part, and a
// TypeScript default export, which is named default, by any name.
func strayDoc(p *vibekill.Pass, doc *vibekill.CommentGroup, name string, declIdents []string) {
	w := strings.Trim(firstWord(doc), "`.,;()")
	if name == "default" || !codeName.MatchString(w) || slices.Contains(declIdents, w) || strings.HasSuffix(name, "_"+w) {
		return
	}
	p.Report(doc.Span, "doc comment of %s starts with %s: move it to %s, or rewrite it for %s", name, w, w, name)
}

// firstWord returns the first word of doc after an article, with its
// punctuation, or "" for an empty doc.
func firstWord(doc *vibekill.CommentGroup) string {
	words := strings.Fields(doc.Text)
	if len(words) > 1 && (words[0] == "A" || words[0] == "An" || words[0] == "The") {
		words = words[1:]
	}
	if len(words) == 0 {
		return ""
	}
	return words[0]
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
