// This file extracts what every language adapter extracts the same way:
// functions from their span and body, and the comments and identifiers of a
// file.

package treesitter

import (
	"github.com/odvcencio/gotreesitter"

	"github.com/tsaarni/vibekill"
)

// NewFunc creates the record in which the checks look up facts about a
// function. It fills in only the position and the length. body is nil for a
// function without a body, such as an abstract method.
func NewFunc(path string, outer, body *gotreesitter.Node) *vibekill.Func {
	span := Span(path, outer)
	sig := span
	if body != nil {
		sig.End = Span(path, body).Start
	}
	return &vibekill.Func{
		Span:        span,
		SigSpan:     sig,
		HasBody:     body != nil,
		Lines:       span.End.Line - span.Start.Line + 1,
		Complexity:  1,
		CodeLines:   map[int]bool{},
		StmtsByLine: map[int]vibekill.StmtInfo{},
	}
}

// Body is a function body with what the language adapter knows about it.
type Body struct {
	Node *gotreesitter.Node
	// Params is the parameter list, or the one parameter.
	Params *gotreesitter.Node
	Path   string
	Src    []byte
	// Comments holds all comments of the file.
	Comments []*vibekill.CommentGroup
	// Scope holds the names that the parameters bind.
	Scope *Scope
	// Key returns the callee key of a call node, or "".
	Key func(*gotreesitter.Node, *Scope) string
	// Info describes a statement for repeats-code.
	Info func(*gotreesitter.Node) vibekill.StmtInfo
}

// FillBody adds what the checks need to know about the body of a function,
// such as its complexity, comments and calls. It returns the statements of the
// body. A body that is only an expression, as in x => x + 1, counts as one
// statement.
func (g *Grammar) FillBody(fn *vibekill.Func, b Body) []*gotreesitter.Node {
	block := g.BlockTypes[b.Node.Type(g.Lang)]
	stmts := []*gotreesitter.Node{b.Node}
	if block {
		stmts = g.BlockStmts(b.Node)
	}
	fn.StmtCount = len(stmts)
	fn.Complexity = g.Complexity(b.Node, b.Src)
	fn.OwnComplexity = g.OwnComplexity(b.Node, b.Src)
	fn.Tokens = tokens(b.Params, b.Node, g.Lang, b.Src, fn.Params)
	fn.Code = code(b.Node, g.Lang, b.Src)
	fn.Comments = BodyComments(b.Comments, Span(b.Path, b.Node))
	MarkCodeLines(stmts, g.Lang, g.IsComment, fn.CodeLines)
	fn.Calls = g.Calls(b.Node, b.Path, b.Src, b.Scope, b.Key)
	fn.Conditions = g.Conditions(b.Node, b.Path, b.Src)
	if block {
		fn.Blocks = g.Blocks(b.Node, b.Path, b.Src, b.Scope, b.Key)
		g.StmtInfos(b.Node, fn.StmtsByLine, b.Info)
	}
	return stmts
}

// Comments returns the comments under root, grouped, and counts the
// identifiers outside them in idents. isDirective tells tool directives, such
// as //go:build, from comments for people.
func (g *Grammar) Comments(root *gotreesitter.Node, path string, src []byte, isDirective func(string) bool, idents map[string]int) []*vibekill.CommentGroup {
	var comments []vibekill.Comment
	Walk(root, func(n *gotreesitter.Node) bool {
		t := n.Type(g.Lang)
		if g.CommentTypes[t] {
			raw := n.Text(src)
			text, isLine := vibekill.StripCommentText(raw)
			comments = append(comments, vibekill.Comment{Span: Span(path, n), Raw: raw, Text: text, IsLine: isLine, IsDirective: isDirective(raw)})
			return false
		}
		if g.IdentTypes[t] {
			idents[n.Text(src)]++
		}
		return true
	})
	return vibekill.GroupComments(src, comments)
}
