package comments

import (
	"strings"

	"github.com/tsaarni/vibekill"
)

func (c Config) length(p *vibekill.Pass) {
	for _, f := range p.Files {
		limit := map[*vibekill.CommentGroup]int{}
		if f.Doc != nil {
			limit[f.Doc] = c.Length.PackageDoc
		}
		for _, fn := range f.Funcs {
			if fn.Doc != nil && c.complex(f, fn) {
				limit[fn.Doc] = c.Length.ComplexDoc
			}
			for _, cg := range fn.Comments {
				limit[cg] = c.Length.Body
			}
		}
		for _, cg := range f.Comments {
			if isLicenseHeader(f, cg) {
				continue
			}
			max, ok := limit[cg]
			if !ok {
				max = c.Length.Doc
			}
			if n := proseWords(cg.Text); n > max {
				p.Report(cg.Span, "comment has %d words, max %d", n, max)
			}
		}
	}
}

// proseWords counts words before any Javadoc/JSDoc block tag section
// (@param, @return, @throws, etc.) so structured parameter documentation does
// not inflate prose length limits.
func proseWords(text string) int {
	n := 0
	for _, line := range strings.Split(text, "\n") {
		t := strings.TrimSpace(line)
		if len(t) > 1 && t[0] == '@' && (t[1] >= 'a' && t[1] <= 'z' || t[1] >= 'A' && t[1] <= 'Z') {
			break
		}
		n += len(strings.Fields(t))
	}
	return n
}
