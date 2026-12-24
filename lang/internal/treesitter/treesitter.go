// Package treesitter provides shared Tree-sitter traversal, span, comment attachment,
// and lexical scope helpers for language adapters under lang/.
package treesitter

import (
	"fmt"
	"sort"
	"strings"

	"github.com/odvcencio/gotreesitter"

	"github.com/tsaarni/vibekill"
)

// Parser returns a cached gotreesitter.Parser stored in ctx under key, or
// creates a new one for lang.
func Parser(ctx *vibekill.ParseContext, key string, lang *gotreesitter.Language) *gotreesitter.Parser {
	return Cached(ctx, key, func() *gotreesitter.Parser { return gotreesitter.NewParser(lang) })
}

// Cached returns the value stored in ctx under key, or stores and returns
// what mk makes. Without ctx, nothing is stored.
func Cached[T any](ctx *vibekill.ParseContext, key string, mk func() T) T {
	if ctx == nil {
		return mk()
	}
	if v, ok := ctx.Data[key].(T); ok {
		return v
	}
	v := mk()
	if ctx.Data == nil {
		ctx.Data = map[string]any{}
	}
	ctx.Data[key] = v
	return v
}

// Parse parses src with lang using a cached parser and returns a syntax error
// with file:line:col if the resulting tree contains any parse errors.
func Parse(filePath string, src []byte, ctx *vibekill.ParseContext, key string, lang *gotreesitter.Language) (*gotreesitter.Tree, error) {
	tree, err := Parser(ctx, key, lang).Parse(src)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", filePath, err)
	}
	root := tree.RootNode()
	if root.HasError() {
		defer tree.Release()
		if errNode := FirstError(root); errNode != nil {
			p := Span(filePath, errNode).Start
			return nil, fmt.Errorf("%s: syntax error", p)
		}
		return nil, fmt.Errorf("%s: syntax error", filePath)
	}
	return tree, nil
}

// Span converts a Tree-sitter node's 0-based coordinates to a 1-based vibekill.Span.
func Span(filePath string, n *gotreesitter.Node) vibekill.Span {
	sp := n.StartPoint()
	ep := n.EndPoint()
	return vibekill.Span{
		Start: vibekill.Pos{File: filePath, Line: int(sp.Row) + 1, Column: int(sp.Column) + 1, Offset: int(n.StartByte())},
		End:   vibekill.Pos{File: filePath, Line: int(ep.Row) + 1, Column: int(ep.Column) + 1, Offset: int(n.EndByte())},
	}
}

// FirstError returns the first error or missing node in n's subtree.
func FirstError(n *gotreesitter.Node) *gotreesitter.Node {
	if n.IsError() || n.IsMissing() {
		return n
	}
	for i := 0; i < n.ChildCount(); i++ {
		c := n.Child(i)
		if c.HasError() || c.IsError() || c.IsMissing() {
			if found := FirstError(c); found != nil {
				return found
			}
		}
	}
	return nil
}

// Walk traverses n depth-first, descending into children only when fn returns true.
func Walk(n *gotreesitter.Node, fn func(*gotreesitter.Node) bool) {
	if n == nil || !fn(n) {
		return
	}
	for i := 0; i < n.ChildCount(); i++ {
		Walk(n.Child(i), fn)
	}
}

// FindChild returns the first direct child of n with node type typ.
func FindChild(n *gotreesitter.Node, lang *gotreesitter.Language, typ string) *gotreesitter.Node {
	for i := 0; i < n.ChildCount(); i++ {
		c := n.Child(i)
		if c.Type(lang) == typ {
			return c
		}
	}
	return nil
}

// DocIndex indexes standalone comment groups by their ending line and returns
// a lookup function for the doc comment immediately preceding a node.
func DocIndex(src []byte, comments []*vibekill.CommentGroup) func(*gotreesitter.Node) *vibekill.CommentGroup {
	byEndLine := map[int]*vibekill.CommentGroup{}
	for _, cg := range comments {
		if vibekill.IsStandaloneComment(src, cg) {
			byEndLine[cg.Span.End.Line] = cg
		}
	}
	return func(n *gotreesitter.Node) *vibekill.CommentGroup {
		return byEndLine[int(n.StartPoint().Row)]
	}
}

// BodyComments returns the comment groups strictly inside bodySpan.
func BodyComments(all []*vibekill.CommentGroup, bodySpan vibekill.Span) []*vibekill.CommentGroup {
	var out []*vibekill.CommentGroup
	i := sort.Search(len(all), func(i int) bool { return all[i].Span.Start.Offset > bodySpan.Start.Offset })
	for ; i < len(all) && all[i].Span.End.Offset < bodySpan.End.Offset; i++ {
		out = append(out, all[i])
	}
	return out
}

// MarkCodeLines records 1-based start and end lines of all non-comment AST
// nodes inside nodes into lines.
func MarkCodeLines(nodes []*gotreesitter.Node, lang *gotreesitter.Language, isComment func(string) bool, lines map[int]bool) {
	for _, root := range nodes {
		Walk(root, func(n *gotreesitter.Node) bool {
			if isComment(n.Type(lang)) {
				return false
			}
			lines[int(n.StartPoint().Row)+1] = true
			lines[int(n.EndPoint().Row)+1] = true
			return true
		})
	}
}

// Scope tracks lexical variable bindings across nested blocks so adapters can
// distinguish shadowed locals from imported or package-level symbols.
type Scope struct {
	parent *Scope
	vars   map[string]bool
}

// Push returns a nested child scope.
func (s *Scope) Push() *Scope {
	return &Scope{parent: s, vars: map[string]bool{}}
}

// Add records name in the current scope, ignoring empty names and "_".
func (s *Scope) Add(name string) {
	if name == "" || name == "_" {
		return
	}
	if s.vars == nil {
		s.vars = map[string]bool{}
	}
	s.vars[name] = true
}

// Has reports whether name is bound in s or any enclosing scope.
func (s *Scope) Has(name string) bool {
	for cur := s; cur != nil; cur = cur.parent {
		if cur.vars[name] {
			return true
		}
	}
	return false
}

// tokens returns the leaf tokens of params and body without comments. Each
// name in paramNames becomes $0, $1, ... so renamed copies stay equal.
func tokens(params, body *gotreesitter.Node, lang *gotreesitter.Language, src []byte, paramNames []string) []string {
	pos := map[string]string{}
	for i, name := range paramNames {
		pos[name] = fmt.Sprintf("$%d", i)
	}
	var out []string
	visit := func(n *gotreesitter.Node) bool {
		if strings.Contains(n.Type(lang), "comment") {
			return false
		}
		if n.ChildCount() > 0 {
			return true
		}
		text := n.Text(src)
		if p, ok := pos[text]; ok {
			text = p
		}
		if text != "" {
			out = append(out, text)
		}
		return false
	}
	Walk(params, visit)
	Walk(body, visit)
	return out
}

// code returns the tokens of body without comments.
func code(body *gotreesitter.Node, lang *gotreesitter.Language, src []byte) []vibekill.Token {
	var out []vibekill.Token
	Walk(body, func(n *gotreesitter.Node) bool {
		typ := n.Type(lang)
		switch {
		case strings.Contains(typ, "comment"):
			return false
		case strings.Contains(typ, "string") && n.IsNamed():
			out = append(out, vibekill.Token{Text: "$str", Line: int(n.StartPoint().Row) + 1, Offset: int(n.StartByte())})
			return false
		case n.ChildCount() > 0:
			return true
		}
		if text := n.Text(src); text != "" {
			out = append(out, vibekill.Token{Text: text, Line: int(n.StartPoint().Row) + 1, Offset: int(n.StartByte()), Ident: strings.Contains(typ, "identifier")})
		}
		return false
	})
	return out
}
