// The comment/missing-on-file check reports files that do not start with a comment
// that says what the file is about.

package comments

import (
	"regexp"
	"strings"

	"github.com/tsaarni/vibekill"
)

// notAbout matches header comments that do not say what a file is about:
// licenses and tool directives.
var notAbout = regexp.MustCompile(`(?i)copyright|spdx-license|licensed under|^\s*(go:|\+build|@ts-|eslint|prettier|nolint|<reference|@jsx|jshint)`)

func missingOnFile(p *vibekill.Pass) {
	for _, f := range p.Files {
		if f.Test || hasFileDoc(f) {
			continue
		}
		msg := "file has no comment at the top that says what it is about"
		if p.Lang.Caps().HasPackageDoc && f.Doc == nil {
			msg += ": add one above the package clause, with a blank line between them"
		} else {
			msg += ": add one at the top of the file"
		}
		p.Report(f.Span, "%s", msg)
	}
}

// hasFileDoc reports whether f has a comment before its first import or
// declaration that says what the file is about, or a doc on its only
// top-level type, which says the same when the file holds one type.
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
	return !notAbout.MatchString(cg.Text) && len(strings.Fields(cg.Text)) >= 3
}

// docOfDecl reports whether cg documents a function or type rather than the file.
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
