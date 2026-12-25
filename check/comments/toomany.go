// The comment/too-many check reports functions and files with too many comment
// lines per code line.

package comments

import (
	"slices"
	"strings"

	"github.com/tsaarni/vibekill"
)

func (c Config) tooMany(p *vibekill.Pass) {
	for _, f := range p.Files {
		var fileComments, fileCode int
		for _, fn := range f.Funcs {
			code := len(fn.CodeLines)
			comments := 0
			for _, cg := range fn.Comments {
				comments += textLines(cg)
			}
			fileComments += comments
			fileCode += code
			limit := max(c.TooMany.FreeLines, maxComments(code, c.TooMany.Func))
			if comments > limit {
				first := fn.Comments[slices.IndexFunc(fn.Comments, hasText)]
				p.Report(vibekill.Span{Start: first.Span.Start, End: fn.Span.End}, "%s has %d comment lines for %d code lines, max %d: comment only what the code cannot say",
					fn.Name, comments, code, limit)
			}
		}
		limit := maxComments(fileCode, c.TooMany.File)
		if fileCode >= c.TooMany.FileMinLines && fileComments > limit {
			p.Report(f.Span, "functions have %d comment lines for %d code lines, max %d: comment only what the code cannot say",
				fileComments, fileCode, limit)
		}
	}
}

func textLines(cg *vibekill.CommentGroup) int {
	text := strings.TrimSpace(cg.Text)
	if text == "" {
		return 0
	}
	return strings.Count(text, "\n") + 1
}

func maxComments(code int, ratio float64) int {
	// The small addition keeps 0.29 * 100 from rounding down to 28.
	return int(float64(code)*ratio + 1e-9)
}
