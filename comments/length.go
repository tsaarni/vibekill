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
			max, ok := limit[cg]
			if !ok {
				max = c.Length.Doc
			}
			if n := len(strings.Fields(cg.Text)); n > max {
				p.Report(cg.Span, "comment has %d words, max %d", n, max)
			}
		}
	}
}
