// This file records the idioms that all adapters find: silenced linters and
// empty or logging catch clauses.

package treesitter

import (
	"github.com/odvcencio/gotreesitter"

	"github.com/tsaarni/vibekill"
)

// Silenced records the comments that turn off a linter or a type checker, such
// as //nolint, so that a check can report them. silences says whether a
// comment is one, as each language writes them differently.
func Silenced(f *vibekill.File, silences func(vibekill.Comment) bool) {
	for _, cg := range f.Comments {
		for _, c := range cg.List {
			if silences(c) {
				f.AddIdiom(vibekill.SilencedLinter, c.Span)
			}
		}
	}
}

// CatchClause records a catch block that handles an exception badly, so that a
// check can report it. The block is empty, or it logs the exception and also
// throws it again. isLogger says whether an expression writes to a log.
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
