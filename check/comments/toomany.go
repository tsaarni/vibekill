// The comment/too-many check reports functions and files with too many comment
// lines per code line.

package comments

import (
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
			if comments > c.TooMany.FreeLines && ratio(comments, code) > c.TooMany.Func {
				p.Report(fn.Span, "%s has %d comment lines for %d code lines (%.2f), max %.2f: comment only what the code cannot say",
					fn.Name, comments, code, ratio(comments, code), c.TooMany.Func)
			}
		}
		if fileCode >= c.TooMany.FileMinLines && ratio(fileComments, fileCode) > c.TooMany.File {
			p.Report(f.Span, "functions have %d comment lines for %d code lines (%.2f), max %.2f: comment only what the code cannot say",
				fileComments, fileCode, ratio(fileComments, fileCode), c.TooMany.File)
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

func ratio(a, b int) float64 {
	return float64(a) / float64(b)
}
