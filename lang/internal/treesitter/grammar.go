package treesitter

import (
	"github.com/odvcencio/gotreesitter"

	"github.com/tsaarni/vibekill"
)

// Grammar holds what the shared walks over function bodies need to know about
// one language: its node types and its scoped walk.
type Grammar struct {
	Lang         *gotreesitter.Language
	CommentTypes map[string]bool
	// IsStringComment, if set, tells the strings that are comments, such as
	// Python docstrings.
	IsStringComment func(n *gotreesitter.Node, lang *gotreesitter.Language) bool
	// LabelTypes are the named block children that are not statements, such as
	// case labels.
	LabelTypes map[string]bool
	// FlattenType is the block child whose children are the statements, such
	// as Go statement_list.
	FlattenType string
	// BlockTypes are the statement sequences indexed for reuse.
	BlockTypes map[string]bool
	// BranchTypes are the nodes that add a path to cyclomatic complexity.
	BranchTypes map[string]bool
	// BoolType is the node of a binary operator.
	BoolType string
	// BoolOps are the binary operators that add a path.
	BoolOps map[string]bool
	// IdentTypes are the nodes collected as identifiers.
	IdentTypes map[string]bool
	// OpaqueTypes are the nested functions or classes whose identifiers are
	// skipped.
	OpaqueTypes map[string]bool
	// NestedTypes are the other nested functions or classes, which own
	// complexity leaves out.
	NestedTypes map[string]bool
	// CaseTypes are the switch cases among BranchTypes.
	CaseTypes map[string]bool
	// ReturnTypes are the nodes that return the expression in them, such as a
	// return statement or an arrow function.
	ReturnTypes map[string]bool
	// FlowTokens are the keywords and operators that branch, loop, return or
	// join conditions.
	FlowTokens map[string]bool
	// StmtTypes are the statements described for comment/adds-nothing.
	StmtTypes map[string]bool
	// EmptyTypes are the literals for no value, such as nil or null.
	EmptyTypes map[string]bool
	// CallTypes are the calls, including constructor calls and method
	// references.
	CallTypes map[string]bool
	// SkipBranch, if set, keeps a branch node out of complexity, such as a
	// default case.
	SkipBranch func(n *gotreesitter.Node, lang *gotreesitter.Language, src []byte) bool
	// Walk visits n and its descendants with the scope their names resolve in.
	Walk func(n *gotreesitter.Node, lang *gotreesitter.Language, src []byte, sc *Scope, visit func(*gotreesitter.Node, *Scope))
}

// WithLang returns a copy of the grammar for a variant of the language, such
// as TSX for TypeScript, so that both can share one description.
func (g Grammar) WithLang(lang *gotreesitter.Language) *Grammar {
	g.Lang = lang
	return &g
}

// IsComment reports whether n is a comment and not code.
func (g *Grammar) IsComment(n *gotreesitter.Node) bool {
	return g.CommentTypes[n.Type(g.Lang)] || g.IsStringComment != nil && g.IsStringComment(n, g.Lang)
}

// BlockStmts returns the statements of block without comments and labels.
func (g *Grammar) BlockStmts(block *gotreesitter.Node) []*gotreesitter.Node {
	var out []*gotreesitter.Node
	for i := 0; i < block.ChildCount(); i++ {
		c := block.Child(i)
		t := c.Type(g.Lang)
		if g.FlattenType != "" && t == g.FlattenType {
			out = append(out, g.BlockStmts(c)...)
		} else if c.IsNamed() && !g.IsComment(c) && !g.LabelTypes[t] {
			out = append(out, c)
		}
	}
	return out
}

// Complexity returns the cyclomatic complexity of body.
func (g *Grammar) Complexity(body *gotreesitter.Node, src []byte) int {
	return g.complexity(body, src, false)
}

// OwnComplexity returns the cyclomatic complexity of body without the
// functions and classes nested in it. A switch counts once, because a switch
// with many cases reads as one table.
func (g *Grammar) OwnComplexity(body *gotreesitter.Node, src []byte) int {
	return g.complexity(body, src, true)
}

func (g *Grammar) complexity(body *gotreesitter.Node, src []byte, own bool) int {
	c := 1
	Walk(body, func(n *gotreesitter.Node) bool {
		t := n.Type(g.Lang)
		if own && n != body && (g.OpaqueTypes[t] || g.NestedTypes[t]) {
			return false
		}
		if own && g.CaseTypes[t] {
			return true
		}
		if own && g.hasCase(n) {
			c++
		}
		if g.BranchTypes[t] && (g.SkipBranch == nil || !g.SkipBranch(n, g.Lang, src)) {
			c++
		} else if g.isBool(n, src) {
			c++
		}
		return true
	})
	return c
}

// Conditions returns the boolean expressions under body that join at least
// three terms with BoolOps, counting terms through parentheses. Returned
// expressions are left out: the function already names them.
func (g *Grammar) Conditions(body *gotreesitter.Node, path string, src []byte) []vibekill.Condition {
	var out []vibekill.Condition
	Walk(body, func(n *gotreesitter.Node) bool {
		if !g.isBool(n, src) {
			return true
		}
		if terms := g.terms(n, src); terms >= 3 && !g.returned(n) {
			out = append(out, vibekill.Condition{Span: Span(path, n), Terms: terms})
		}
		return false
	})
	return out
}

func (g *Grammar) returned(n *gotreesitter.Node) bool {
	for p := n.Parent(); p != nil; p = p.Parent() {
		if t := p.Type(g.Lang); t != "parenthesized_expression" && t != "expression_list" {
			return g.ReturnTypes[t]
		}
	}
	return false
}

func (g *Grammar) isBool(n *gotreesitter.Node, src []byte) bool {
	if n.Type(g.Lang) != g.BoolType {
		return false
	}
	op := n.ChildByFieldName("operator", g.Lang)
	return op != nil && g.BoolOps[op.Text(src)]
}

func (g *Grammar) terms(n *gotreesitter.Node, src []byte) int {
	for n.Type(g.Lang) == "parenthesized_expression" && n.NamedChildCount() == 1 {
		n = n.NamedChild(0)
	}
	if !g.isBool(n, src) {
		return 1
	}
	return g.terms(n.ChildByFieldName("left", g.Lang), src) + g.terms(n.ChildByFieldName("right", g.Lang), src)
}

func (g *Grammar) hasCase(n *gotreesitter.Node) bool {
	for i := 0; i < n.ChildCount(); i++ {
		if g.CaseTypes[n.Child(i).Type(g.Lang)] {
			return true
		}
	}
	return false
}

// IdentsIn returns the identifiers under each of nodes, skipping nil ones.
func (g *Grammar) IdentsIn(src []byte, nodes ...*gotreesitter.Node) []string {
	var out []string
	for _, n := range nodes {
		if n != nil {
			out = append(out, g.Idents(n, src)...)
		}
	}
	return out
}

// Idents returns the identifiers under n, outside nested functions and classes.
func (g *Grammar) Idents(n *gotreesitter.Node, src []byte) []string {
	var out []string
	Walk(n, func(c *gotreesitter.Node) bool {
		t := c.Type(g.Lang)
		if g.OpaqueTypes[t] {
			return false
		}
		if g.IdentTypes[t] {
			out = append(out, c.Text(src))
		}
		return true
	})
	return out
}

// Calls returns the calls under root. key returns the callee key of a call,
// or "" for an unknown callee.
func (g *Grammar) Calls(root *gotreesitter.Node, path string, src []byte, sc *Scope, key func(*gotreesitter.Node, *Scope) string) []vibekill.Call {
	var calls []vibekill.Call
	g.Walk(root, g.Lang, src, sc, func(n *gotreesitter.Node, sc *Scope) {
		if k := g.callKey(n, sc, key); k != "" {
			c := vibekill.Call{CalleeKey: k, Span: Span(path, n)}
			for _, a := range g.Named(n.ChildByFieldName("arguments", g.Lang)) {
				c.Args++
				if g.EmptyTypes[a.Type(g.Lang)] {
					c.EmptyArgs++
				}
			}
			calls = append(calls, c)
		}
	})
	return calls
}

func (g *Grammar) callKey(n *gotreesitter.Node, sc *Scope, key func(*gotreesitter.Node, *Scope) string) string {
	if !g.CallTypes[n.Type(g.Lang)] {
		return ""
	}
	return key(n, sc)
}

// Blocks returns each sequence of statements in body with the functions that
// each statement calls. The reuse checks use it to find repeated code.
func (g *Grammar) Blocks(body *gotreesitter.Node, path string, src []byte, base *Scope, key func(*gotreesitter.Node, *Scope) string) []vibekill.Block {
	var blocks []vibekill.Block
	g.Walk(body, g.Lang, src, base, func(n *gotreesitter.Node, sc *Scope) {
		if !g.BlockTypes[n.Type(g.Lang)] {
			return
		}
		stmts := g.BlockStmts(n)
		if len(stmts) == 0 {
			return
		}
		b := vibekill.Block{Span: Span(path, n), IsBody: n == body}
		stmtScope := sc.Push()
		for _, st := range stmts {
			var uses []string
			g.Walk(st, g.Lang, src, stmtScope, func(c *gotreesitter.Node, inner *Scope) {
				if k := g.callKey(c, inner, key); k != "" {
					uses = append(uses, k)
				}
			})
			b.Stmts = append(b.Stmts, vibekill.StmtUses{Span: Span(path, st), Uses: uses})
		}
		blocks = append(blocks, b)
	})
	return blocks
}

// StmtInfos collects the main words of each statement by line number, so that
// a check can find comments that only repeat the statement below them.
func (g *Grammar) StmtInfos(body *gotreesitter.Node, out map[int]vibekill.StmtInfo, info func(*gotreesitter.Node) vibekill.StmtInfo) {
	Walk(body, func(n *gotreesitter.Node) bool {
		if g.StmtTypes[n.Type(g.Lang)] {
			line := int(n.StartPoint().Row) + 1
			if _, exists := out[line]; !exists {
				out[line] = info(n)
			}
		}
		return true
	})
}

// Named returns the named children of n that are not comments, such as the
// arguments of an argument list. n may be nil.
func (g *Grammar) Named(n *gotreesitter.Node) []*gotreesitter.Node {
	if n == nil {
		return nil
	}
	var out []*gotreesitter.Node
	for i := 0; i < n.ChildCount(); i++ {
		if c := n.Child(i); c.IsNamed() && !g.IsComment(c) {
			out = append(out, c)
		}
	}
	return out
}

// PassesParams reports whether call passes exactly params, in order, as its
// arguments. A nil call passes nothing.
func (g *Grammar) PassesParams(call *gotreesitter.Node, params []string, src []byte) bool {
	if call == nil || len(params) == 0 {
		return false
	}
	args := g.Named(call.ChildByFieldName("arguments", g.Lang))
	if len(args) != len(params) {
		return false
	}
	for i, a := range args {
		if a.Type(g.Lang) != "identifier" || a.Text(src) != params[i] {
			return false
		}
	}
	return true
}

// Set returns the items as a map, for quick tests of whether a name is one of
// them.
func Set(items ...string) map[string]bool {
	m := make(map[string]bool, len(items))
	for _, s := range items {
		m[s] = true
	}
	return m
}
