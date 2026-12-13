package ts

import (
	"github.com/odvcencio/gotreesitter"

	"github.com/tsaarni/vibekill"
)

// Grammar holds what the shared walks over function bodies need to know about
// one language: its node types and its scoped walk.
type Grammar struct {
	Lang         *gotreesitter.Language
	CommentTypes map[string]bool
	LabelTypes   map[string]bool // named block children that are not statements, such as case labels
	FlattenType  string          // block child whose children are the statements, such as Go statement_list
	BlockTypes   map[string]bool // statement sequences indexed for reuse
	BranchTypes  map[string]bool // nodes that add a path to cyclomatic complexity
	BoolOps      map[string]bool // binary operators that add a path
	IdentTypes   map[string]bool // nodes collected as identifiers
	OpaqueTypes  map[string]bool // nested functions or classes whose identifiers are skipped
	NestedTypes  map[string]bool // other nested functions or classes, left out of own complexity
	CaseTypes    map[string]bool // switch cases among BranchTypes
	StmtTypes    map[string]bool // statements described for restate
	EmptyTypes   map[string]bool // literals for no value, such as nil or null
	// SkipBranch, if set, keeps a branch node out of complexity, such as a
	// default case.
	SkipBranch func(n *gotreesitter.Node, lang *gotreesitter.Language, src []byte) bool
	// Walk visits n and its descendants with the scope their names resolve in.
	Walk func(n *gotreesitter.Node, lang *gotreesitter.Language, src []byte, sc *Scope, visit func(*gotreesitter.Node, *Scope))
}

// WithLang returns a copy of g for lang, a dialect with the same node types.
func (g Grammar) WithLang(lang *gotreesitter.Language) *Grammar {
	g.Lang = lang
	return &g
}

// IsComment reports whether t is a comment node type.
func (g *Grammar) IsComment(t string) bool {
	return g.CommentTypes[t]
}

// BlockStmts returns the statements of block without comments and labels.
func (g *Grammar) BlockStmts(block *gotreesitter.Node) []*gotreesitter.Node {
	var out []*gotreesitter.Node
	for i := 0; i < block.ChildCount(); i++ {
		c := block.Child(i)
		t := c.Type(g.Lang)
		if g.FlattenType != "" && t == g.FlattenType {
			out = append(out, g.BlockStmts(c)...)
		} else if c.IsNamed() && !g.CommentTypes[t] && !g.LabelTypes[t] {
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
// functions and classes nested in it, and with a switch counting once: a
// switch with many cases is a table, not many decisions.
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
		} else if t == "binary_expression" {
			if op := n.ChildByFieldName("operator", g.Lang); op != nil && g.BoolOps[op.Text(src)] {
				c++
			}
		}
		return true
	})
	return c
}

func (g *Grammar) hasCase(n *gotreesitter.Node) bool {
	for i := 0; i < n.ChildCount(); i++ {
		if g.CaseTypes[n.Child(i).Type(g.Lang)] {
			return true
		}
	}
	return false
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

// Calls returns the calls under root. key returns the callee key of a node
// that is a call, or "" for other nodes and unknown callees.
func (g *Grammar) Calls(root *gotreesitter.Node, path string, src []byte, sc *Scope, key func(*gotreesitter.Node, *Scope) string) []vibekill.Call {
	var calls []vibekill.Call
	g.Walk(root, g.Lang, src, sc, func(n *gotreesitter.Node, sc *Scope) {
		if k := key(n, sc); k != "" {
			c := vibekill.Call{CalleeKey: k, Span: Span(path, n)}
			if args := n.ChildByFieldName("arguments", g.Lang); args != nil {
				for i := 0; i < args.NamedChildCount(); i++ {
					t := args.NamedChild(i).Type(g.Lang)
					if !g.CommentTypes[t] {
						c.Args++
						if g.EmptyTypes[t] {
							c.EmptyArgs++
						}
					}
				}
			}
			calls = append(calls, c)
		}
	})
	return calls
}

// Blocks returns the statement sequences under body with the callees each
// statement uses, for reuse matching. key is as for Calls.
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
				if k := key(c, inner); k != "" {
					uses = append(uses, k)
				}
			})
			b.Stmts = append(b.Stmts, vibekill.StmtUses{Span: Span(path, st), Uses: uses})
		}
		blocks = append(blocks, b)
	})
	return blocks
}

// StmtInfos records info for the first statement on each line under body.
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

// PassesParams reports whether call passes exactly params, in order, as its
// arguments. A nil call passes nothing.
func (g *Grammar) PassesParams(call *gotreesitter.Node, params []string, src []byte) bool {
	if call == nil || len(params) == 0 {
		return false
	}
	argsNode := call.ChildByFieldName("arguments", g.Lang)
	if argsNode == nil {
		return false
	}
	var args []*gotreesitter.Node
	for i := 0; i < argsNode.ChildCount(); i++ {
		c := argsNode.Child(i)
		if c.IsNamed() && !g.CommentTypes[c.Type(g.Lang)] {
			args = append(args, c)
		}
	}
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

// Set builds a lookup table of node types or operators for a Grammar.
func Set(items ...string) map[string]bool {
	m := make(map[string]bool, len(items))
	for _, s := range items {
		m[s] = true
	}
	return m
}
