// This file finds functions that are passed to calls outside any function, such
// as the handlers of routes.

package typescript

import (
	"github.com/odvcencio/gotreesitter"

	"github.com/tsaarni/vibekill"
	"github.com/tsaarni/vibekill/lang/internal/treesitter"
)

type handlerFinder struct{ *parser }

// ownTypes holds the syntax of functions and classes, whose calls are not outside
// a function, and of the decorators of a class.
var ownTypes = treesitter.Set("function_declaration", "generator_function_declaration", "arrow_function", "function_expression",
	"generator_function", "method_definition", "class_declaration", "abstract_class_declaration", "class", "decorator")

func (p handlerFinder) collect(root *gotreesitter.Node) {
	for _, stmt := range p.g.Named(root) {
		call := p.callWithFunc(stmt)
		if call == nil {
			continue
		}
		p.f.Handlers = append(p.f.Handlers, vibekill.Handler{
			Name:     p.handlerName(call),
			Span:     treesitter.Span(p.path, stmt),
			Doc:      p.docFor(stmt),
			Exported: stmt.Type(p.lang) == "export_statement",
		})
	}
}

func (p handlerFinder) callWithFunc(stmt *gotreesitter.Node) *gotreesitter.Node {
	var found *gotreesitter.Node
	treesitter.Walk(stmt, func(n *gotreesitter.Node) bool {
		if t := n.Type(p.lang); t == "call_expression" || t == "new_expression" {
			// A template such as styled.div`...` is a call in the syntax tree.
			args := n.ChildByFieldName("arguments", p.lang)
			template := args != nil && args.Type(p.lang) == "template_string"
			if found == nil && !template && p.hasFunc(n) {
				found = n
			}
			return false
		}
		return found == nil && !ownTypes[n.Type(p.lang)]
	})
	return found
}

func (p handlerFinder) hasFunc(call *gotreesitter.Node) bool {
	has := false
	treesitter.Walk(call, func(n *gotreesitter.Node) bool {
		switch n.Type(p.lang) {
		case "arrow_function", "function_expression", "generator_function", "method_definition":
			has = true
		}
		return !has
	})
	return has
}

func (p handlerFinder) handlerName(call *gotreesitter.Node) string {
	for n := call.Parent(); n != nil; n = n.Parent() {
		if n.Type(p.lang) == "variable_declarator" {
			if name := n.ChildByFieldName("name", p.lang); name.Type(p.lang) == "identifier" {
				return name.Text(p.src)
			}
		}
	}
	name := p.calleeName(call)
	if args := p.g.Named(call.ChildByFieldName("arguments", p.lang)); len(args) > 0 && args[0].Type(p.lang) == "string" {
		name += "(" + args[0].Text(p.src) + ")"
	}
	return name
}

func (p handlerFinder) calleeName(n *gotreesitter.Node) string {
	switch n.Type(p.lang) {
	case "identifier", "this", "import":
		return n.Text(p.src)
	case "member_expression":
		return p.calleeName(n.ChildByFieldName("object", p.lang)) + "." + n.ChildByFieldName("property", p.lang).Text(p.src)
	case "call_expression":
		return p.calleeName(n.ChildByFieldName("function", p.lang))
	case "new_expression":
		return "new " + p.calleeName(n.ChildByFieldName("constructor", p.lang))
	}
	return "function"
}
