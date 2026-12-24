// The comment/wrong-name check reports doc comments that start with the name of
// another declaration, or do not start with their own name where the language
// asks for it.

package comments

import (
	"regexp"
	"slices"
	"strings"

	"github.com/tsaarni/vibekill"
)

func wrongName(p *vibekill.Pass) {
	prefix := p.Lang.Caps().DocRequiresNamePrefix
	for _, f := range p.Files {
		// A doc can document several functions, such as the TypeScript
		// declaration const a = () => 1, b = () => 2. Only the first one is
		// checked for a stray doc.
		seen := map[*vibekill.CommentGroup]bool{}
		for _, fn := range f.Funcs {
			if !hasText(fn.Doc) {
				continue
			}
			if fn.Exported && prefix {
				docName(p, fn.Doc, fn.Name)
			} else if !seen[fn.Doc] {
				strayDoc(p, fn.Doc, fn.Name, fn.DeclIdents)
			}
			seen[fn.Doc] = true
		}
		for _, t := range f.Types {
			if !hasText(t.Doc) {
				continue
			}
			if t.Exported && prefix {
				docName(p, t.Doc, t.Name)
			} else {
				strayDoc(p, t.Doc, t.Name, t.DeclIdents)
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
