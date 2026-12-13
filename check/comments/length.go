// The comment-length check: long comments inside function bodies, reported when
// they recur.

package comments

import (
	"strings"

	"github.com/tsaarni/vibekill"
)

// minLong is how many long comments make a habit. One long comment may be
// needed; long comments in most places are written by habit.
const minLong = 3

// length reports long comments in function bodies when they recur: at least minLong of
// them, and at least half of the comments under review. With -diff the
// comments under review are the changed ones, otherwise all of the file.
// Docs are left alone: long docs are common in human code.
func (c Config) length(p *vibekill.Pass) {
	for _, f := range p.Files {
		type long struct {
			cg *vibekill.CommentGroup
			n  int
		}
		var longs []long
		reviewed := 0
		for _, cg := range bodyComments(f) {
			if !changed(p, cg.Span) {
				continue
			}
			reviewed++
			if n := proseWords(cg.Text); n > c.Length.Words {
				longs = append(longs, long{cg, n})
			}
		}
		if len(longs) < minLong || 2*len(longs) < reviewed {
			continue
		}
		where := "file"
		if p.Changed != nil {
			where = "change"
		}
		for _, l := range longs {
			p.Report(l.cg.Span, "comment has %d words, max %d; %d of %d code comments in this %s are long: shorten them",
				l.n, c.Length.Words, len(longs), reviewed, where)
		}
	}
}

// bodyComments returns the comments inside function bodies, without the
// docs of functions declared there.
func bodyComments(f *vibekill.File) []*vibekill.CommentGroup {
	docs := map[*vibekill.CommentGroup]bool{}
	for _, fn := range f.Funcs {
		docs[fn.Doc] = true
	}
	for _, t := range f.Types {
		docs[t.Doc] = true
	}
	seen := map[*vibekill.CommentGroup]bool{}
	var out []*vibekill.CommentGroup
	for _, fn := range f.Funcs {
		for _, cg := range fn.Comments {
			if !docs[cg] && !seen[cg] {
				seen[cg] = true
				out = append(out, cg)
			}
		}
	}
	return out
}

func changed(p *vibekill.Pass, s vibekill.Span) bool {
	if p.Changed == nil {
		return true
	}
	for line := s.Start.Line; line <= s.End.Line; line++ {
		if p.Changed.Has(s.Start.File, line) {
			return true
		}
	}
	return false
}

// proseWords counts words before any Javadoc/JSDoc block tag section
// (@param, @return, @throws, etc.) so structured parameter documentation does
// not inflate prose length limits.
func proseWords(text string) int {
	n := 0
	for _, line := range strings.Split(text, "\n") {
		t := strings.TrimSpace(line)
		if isBlockTag(t) {
			break
		}
		n += len(strings.Fields(t))
	}
	return n
}

// isBlockTag reports whether line starts a doc block tag such as @param.
func isBlockTag(line string) bool {
	return len(line) > 1 && line[0] == '@' && isLetter(line[1])
}

func isLetter(b byte) bool {
	return 'a' <= b && b <= 'z' || 'A' <= b && b <= 'Z'
}
