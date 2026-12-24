// This file records the idioms that all adapters find: silenced linters and
// empty or logging catch clauses.

package treesitter

import (
	"github.com/odvcencio/gotreesitter"

	"github.com/tsaarni/vibekill"
)

// Silenced records an idiom in f for each comment that turns off a linter
// or typechecker, as silences reports.
func Silenced(f *vibekill.File, silences func(vibekill.Comment) bool) {
	for _, cg := range f.Comments {
		for _, c := range cg.List {
			if silences(c) {
				f.AddIdiom(vibekill.SilencedLinter, c.Span)
			}
		}
	}
}

// CatchClause records an idiom in f if clause has an empty body, or if it both
// logs and rethrows. isLogger reports whether an expression logs.
func (g *Grammar) CatchClause(clause *gotreesitter.Node, path string, f *vibekill.File, isLogger func(*gotreesitter.Node) bool) {
	body := clause.ChildByFieldName("body", g.Lang)
	if body == nil {
		return
	}
	stmts := g.BlockStmts(body)
	if len(stmts) == 0 {
		f.AddIdiom(vibekill.EmptyCatch, Span(path, clause))
		return
	}
	logged, rethrown := false, false
	for _, st := range stmts {
		switch st.Type(g.Lang) {
		case "expression_statement":
			if c := st.NamedChild(0); c != nil && isLogger(c) {
				logged = true
			}
		case "throw_statement":
			rethrown = true
		}
	}
	if logged && rethrown {
		f.AddIdiom(vibekill.LoggedAndPassedOn, Span(path, clause))
	}
}
