package comments

import (
	"strings"

	"github.com/tsaarni/vibekill"
)

// licenseMarkers are lowercase phrases that identify a license or copyright
// notice. Plain "license" is too weak: a package can be about licenses.
var licenseMarkers = []string{
	"copyright",
	"©",
	"spdx-license-identifier",
	"licensed under",
	"all rights reserved",
	"permission is hereby granted",
	"general public license",
	"this source code form is subject to",
}

// isLicenseHeader reports whether cg is a license notice above the first
// import, declaration or declaration doc of f.
func isLicenseHeader(f *vibekill.File, cg *vibekill.CommentGroup) bool {
	if cg.Span.End.Line >= firstCodeLine(f) {
		return false
	}
	text := strings.ToLower(cg.Text)
	for _, m := range licenseMarkers {
		if strings.Contains(text, m) {
			return true
		}
	}
	return false
}

func firstCodeLine(f *vibekill.File) int {
	first := int(^uint(0) >> 1)
	for _, imp := range f.Imports {
		first = min(first, imp.Span.Start.Line)
	}
	for _, d := range f.Decls {
		first = min(first, d.Span.Start.Line)
	}
	for _, fn := range f.Funcs {
		if fn.Doc != nil {
			first = min(first, fn.Doc.Span.Start.Line)
		}
	}
	for _, t := range f.Types {
		if t.Doc != nil {
			first = min(first, t.Doc.Span.Start.Line)
		}
	}
	return first
}
