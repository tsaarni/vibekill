// This file finds banner and divider comments that mark sections, for the
// comment/adds-nothing check.

package comments

import (
	"strings"

	"github.com/tsaarni/vibekill"
)

func divider(p *vibekill.Pass) {
	for _, f := range p.Files {
		for _, cg := range f.Comments {
			for _, line := range commentLines(cg) {
				if isDivider(line) {
					p.Report(cg.Span, "comment draws a separator line: let the code structure show the sections")
					break
				}
			}
		}
	}
}

func commentLines(cg *vibekill.CommentGroup) []string {
	var lines []string
	for _, c := range cg.List {
		// In documentation, a line of symbols underlines a heading.
		if c.IsDoc {
			continue
		}
		for _, line := range strings.Split(c.Text, "\n") {
			// Indented text is an example, such as a table.
			if !strings.HasPrefix(line, " ") && !strings.HasPrefix(line, "\t") {
				lines = append(lines, line)
			}
		}
	}
	return lines
}

func isDivider(line string) bool {
	line = strings.TrimSpace(line)
	if line == "" || strings.IndexByte("-=*#~_+/", line[0]) < 0 {
		return false
	}
	c := line[:1]
	title := strings.TrimRight(strings.TrimLeft(line, c), c)
	left := len(line) - len(strings.TrimLeft(line, c))
	right := len(line) - len(strings.TrimRight(line, c))
	if title == "" {
		return left >= 3
	}
	if pemBoundary(c, title, left, right) {
		return false
	}
	return left >= 3 && right >= 3 && !strings.Contains(title, c) && strings.IndexFunc(title, isAlnum) >= 0
}

func pemBoundary(c, title string, left, right int) bool {
	return c == "-" && left == 5 && right == 5 && (strings.HasPrefix(title, "BEGIN ") || strings.HasPrefix(title, "END "))
}

func isAlnum(r rune) bool {
	return r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9'
}
