// The comment/in-function check reports every comment inside a function, for
// projects that want the names and the code to explain themselves.

package comments

import (
	"strings"

	"github.com/tsaarni/vibekill"
)

func inFunction(p *vibekill.Pass) {
	for _, f := range p.Files {
		if f.Test {
			continue
		}
		for _, cg := range bodyComments(f) {
			if hasText(cg) {
				p.ReportAbout(cg.Span, vibekill.Ref{Name: firstWords(cg)}, "comment inside a function: %s, and let the names and the code say it", remove(cg))
			}
		}
	}
}

func firstWords(cg *vibekill.CommentGroup) string {
	words := strings.Fields(cg.Text)
	return strings.Join(words[:min(len(words), 6)], " ")
}
