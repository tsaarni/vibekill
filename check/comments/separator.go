// The comment/separator check reports banner and divider comments that mark
// sections.

package comments

import (
	"strings"

	"github.com/tsaarni/vibekill"
)

func separator(p *vibekill.Pass) {
	for _, f := range p.Files {
		for _, cg := range f.Comments {
			for _, line := range commentLines(cg) {
				if isSeparator(line) {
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
		if text, ok := strings.CutPrefix(c.Raw, "//"); ok {
			if !strings.HasPrefix(text, "\t") && !strings.HasPrefix(text, "  ") {
				lines = append(lines, text)
			}
			continue
		}
		if len(c.Raw) >= 4 && strings.HasPrefix(c.Raw, "/*") && strings.HasSuffix(c.Raw, "*/") {
			text := c.Raw[2 : len(c.Raw)-2]
			lines = append(lines, strings.Split(text, "\n")...)
		}
	}
	return lines
}

func isSeparator(line string) bool {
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

// pemBoundary reports whether a line of c, left and right around title, is a
// PEM boundary such as -----BEGIN CERTIFICATE-----.
func pemBoundary(c, title string, left, right int) bool {
	return c == "-" && left == 5 && right == 5 && (strings.HasPrefix(title, "BEGIN ") || strings.HasPrefix(title, "END "))
}

func isAlnum(r rune) bool {
	return r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9'
}
