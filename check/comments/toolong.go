// The comment/too-long check reports long comments inside function bodies when
// they recur.

package comments

import (
	"strings"

	"github.com/tsaarni/vibekill"
)

// minLong is how many long comments make a habit. One long comment may be
// needed; long comments in most places are written by habit.
const minLong = 3

func (c Config) tooLong(p *vibekill.Pass) {
	for _, f := range p.Files {
		type long struct {
			cg *vibekill.CommentGroup
			n  int
		}
		var longs []long
		reviewed := 0
		for _, cg := range bodyComments(f) {
			if p.Changed != nil && !p.Changed.Touches(cg.Span) {
				continue
			}
			reviewed++
			if n := proseWords(cg); n > c.TooLong.Words {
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
				l.n, c.TooLong.Words, len(longs), reviewed, where)
		}
	}
}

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

func proseWords(cg *vibekill.CommentGroup) int {
	n := 0
	for _, c := range cg.List {
		if !c.IsDirective {
			n += len(strings.Fields(strings.TrimSuffix(c.Text, c.Tags)))
		}
	}
	return n
}
