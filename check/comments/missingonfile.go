// The comment/missing-on-file check reports files that do not start with a comment
// that says what the file is about.

package comments

import (
	"regexp"
	"strings"

	"github.com/tsaarni/vibekill"
)

// license matches header comments that say nothing about the file.
var license = regexp.MustCompile(`(?i)copyright|spdx-license|licensed under`)

func missingOnFile(p *vibekill.Pass) {
	for _, f := range p.Files {
		if f.Test || f.Span.Start == f.Span.End || hasFileDoc(f) {
			continue
		}
		p.Report(f.Span, "file has no comment that says what it is about: add one at the top, with a blank line below it")
	}
}

func hasFileDoc(f *vibekill.File) bool {
	code := f.Span.End.Line + 1
	for _, im := range f.Imports {
		code = min(code, im.Span.Start.Line)
	}
	for _, d := range f.Decls {
		code = min(code, d.Span.Start.Line)
	}
	for _, cg := range f.Comments {
		if cg.Span.Start.Line < code && about(cg) && !docOfDecl(f, cg) {
			return true
		}
	}
	if top := topTypes(f); len(top) == 1 && top[0].Doc != nil {
		return about(top[0].Doc)
	}
	return false
}

func about(cg *vibekill.CommentGroup) bool {
	return !license.MatchString(cg.Text) && len(strings.Fields(cg.Text)) >= 3
}

func docOfDecl(f *vibekill.File, cg *vibekill.CommentGroup) bool {
	for _, fn := range f.Funcs {
		if fn.Doc == cg {
			return true
		}
	}
	for _, t := range f.Types {
		if t.Doc == cg {
			return true
		}
	}
	return false
}

func topTypes(f *vibekill.File) []*vibekill.Type {
	var top []*vibekill.Type
	for _, t := range f.Types {
		nested := false
		for _, o := range f.Types {
			nested = nested || (o != t && o.Span.Contains(t.Span) && o.Span != t.Span)
		}
		if !nested {
			top = append(top, t)
		}
	}
	return top
}
