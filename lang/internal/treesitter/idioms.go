// This file reports the idioms that all adapters find: silenced linters and
// empty or logging catch clauses.

package treesitter

import (
	"github.com/odvcencio/gotreesitter"

	"github.com/tsaarni/vibekill"
)

// Silenced adds a nolint finding to f for each comment that turns off a linter
// or typechecker, as silences reports.
func Silenced(f *vibekill.File, silences func(vibekill.Comment) bool) {
	for _, cg := range f.Comments {
		for _, c := range cg.List {
			if silences(c) {
				f.LangFindings = append(f.LangFindings, vibekill.LangFinding{
					Check: "bypass/nolint",
					Span:  c.Span,
					Msg:   "linter is silenced by " + c.Raw + ": fix what it reports",
				})
			}
		}
	}
}

// CatchClause adds a finding to f if clause has an empty body, or if it both
// logs and rethrows. isLogger reports whether an expression logs.
func (g *Grammar) CatchClause(clause *gotreesitter.Node, path string, f *vibekill.File, isLogger func(*gotreesitter.Node) bool) {
	body := clause.ChildByFieldName("body", g.Lang)
	if body == nil {
		return
	}
	stmts := g.BlockStmts(body)
	if len(stmts) == 0 {
		f.LangFindings = append(f.LangFindings, vibekill.LangFinding{
			Check: "error/empty-catch",
			Span:  Span(path, clause),
			Msg:   "catch block swallows error without handling it: handle it or rethrow it",
		})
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
		f.LangFindings = append(f.LangFindings, vibekill.LangFinding{
			Check: "error/log-and-return",
			Span:  Span(path, clause),
			Msg:   "error is both logged and rethrown: rethrow it, and log it only where it is handled",
		})
	}
}
