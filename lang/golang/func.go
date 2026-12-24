// This file extracts the signatures and parameters of Go functions, and the
// calls and identifiers in their bodies.

package golang

import (
	"strings"

	"github.com/odvcencio/gotreesitter"

	"github.com/tsaarni/vibekill"
	"github.com/tsaarni/vibekill/lang/internal/treesitter"
)

var goGrammar = &treesitter.Grammar{
	Lang:         goLang,
	CommentTypes: treesitter.Set("comment"),
	FlattenType:  "statement_list",
	BlockTypes:   treesitter.Set("block", "expression_case", "default_case", "type_case", "communication_case"),
	BranchTypes:  treesitter.Set("if_statement", "for_statement", "expression_case", "type_case", "communication_case"),
	CaseTypes:    treesitter.Set("expression_case", "type_case", "communication_case"),
	BoolOps:      treesitter.Set("&&", "||"),
	IdentTypes:   treesitter.Set("identifier", "type_identifier", "field_identifier", "package_identifier"),
	OpaqueTypes:  treesitter.Set("func_literal"),
	CallTypes:    treesitter.Set("call_expression"),
	EmptyTypes:   treesitter.Set("nil"),
	StmtTypes: treesitter.Set("if_statement", "for_statement", "expression_switch_statement", "type_switch_statement",
		"select_statement", "return_statement", "defer_statement", "go_statement",
		"assignment_statement", "short_var_declaration", "inc_statement", "dec_statement",
		"send_statement", "var_declaration", "const_declaration", "labeled_statement",
		"call_expression", "expression_statement"),
	Walk: func(n *gotreesitter.Node, lang *gotreesitter.Language, src []byte, sc *treesitter.Scope, visit func(*gotreesitter.Node, *treesitter.Scope)) {
		(&parser{lang: lang, src: src}).walkScoped(n, sc, visit)
	},
}

// extractFunc normalizes a function or method declaration into a Func,
// computing complexity, body comments, code lines, calls, blocks and body patterns.
func (p *parser) extractFunc(d *gotreesitter.Node) *vibekill.Func {
	nameNode := d.ChildByFieldName("name", p.lang)
	name := ""
	nameSpan := treesitter.Span(p.path, d)
	if nameNode != nil {
		name = nameNode.Text(p.src)
		nameSpan = treesitter.Span(p.path, nameNode)
	}
	isMethod := d.Type(p.lang) == "method_declaration"
	recv := ""
	if isMethod {
		recv = p.recvTypeName(d.ChildByFieldName("receiver", p.lang))
	}
	declName := name
	if recv != "" {
		declName = recv + "." + name
	}
	body := d.ChildByFieldName("body", p.lang)
	fn := treesitter.NewFunc(p.path, d, body)
	fn.Name, fn.DeclName, fn.Receiver, fn.NameSpan = name, declName, recv, nameSpan
	fn.Doc = p.docFor(d)
	fn.Exported = p.public && isExported(name) && (!isMethod || isExported(recv))
	fn.IsMethod = isMethod
	fn.DeclIdents = p.funcSigIdents(d)
	params := d.ChildByFieldName("parameters", p.lang)
	fn.Params, fn.ParamTypes = p.paramsOf(params)
	if body == nil {
		return fn
	}

	sc := &treesitter.Scope{}
	p.addParamsToScope(d, sc)
	stmts := goGrammar.FillBody(fn, treesitter.Body{
		Node: body, Params: params, Path: p.path, Src: p.src, Comments: p.f.Comments, Scope: sc,
		Key: p.calleeKey,
		Info: func(n *gotreesitter.Node) vibekill.StmtInfo {
			return vibekill.StmtInfo{HeadIdents: p.stmtHeadIdents(n), KindWords: p.stmtKinds(n)}
		},
	})

	// The patterns checks use these facts about what the body does.
	if isMethod && len(name) >= 4 && strings.HasPrefix(name, "Get") && isExported(name[3:]) {
		if p.isSingleReturnSelector(stmts) {
			fn.GetterField = name[3:]
		}
	}
	fn.PassThrough = p.isPassThrough(stmts, fn.Params)
	if !isMethod && strings.HasPrefix(name, "new") && p.isSingleReturnLiteral(stmts) {
		fn.ReturnsLiteral = true
	}

	return fn
}

func (p *parser) recvTypeName(recv *gotreesitter.Node) string {
	if recv == nil {
		return ""
	}
	var typ *gotreesitter.Node
	treesitter.Walk(recv, func(n *gotreesitter.Node) bool {
		if n.Type(p.lang) == "parameter_declaration" {
			typ = n.ChildByFieldName("type", p.lang)
			return false
		}
		return true
	})
	for typ != nil {
		switch typ.Type(p.lang) {
		case "pointer_type":
			typ = typ.NamedChild(0)
		case "generic_type":
			typ = typ.ChildByFieldName("type", p.lang)
		case "type_identifier":
			return typ.Text(p.src)
		default:
			return ""
		}
	}
	return ""
}

// paramsOf returns the names and types of params, "_" for an unnamed one.
func (p *parser) paramsOf(params *gotreesitter.Node) (names, types []string) {
	if params == nil {
		return nil, nil
	}
	for i := 0; i < params.ChildCount(); i++ {
		c := params.Child(i)
		t := c.Type(p.lang)
		if t != "parameter_declaration" && t != "variadic_parameter_declaration" {
			continue
		}
		typ := ""
		if n := c.ChildByFieldName("type", p.lang); n != nil {
			typ = n.Text(p.src)
		}
		found := 0
		for j := 0; j < c.ChildCount(); j++ {
			if c.FieldNameForChild(j, p.lang) == "name" {
				names, types = append(names, c.Child(j).Text(p.src)), append(types, typ)
				found++
			}
		}
		if found == 0 {
			names, types = append(names, "_"), append(types, typ)
		}
	}
	return names, types
}

func (p *parser) funcSigIdents(d *gotreesitter.Node) []string {
	var idents []string
	for _, field := range []string{"receiver", "name", "type_parameters", "parameters", "result"} {
		if n := d.ChildByFieldName(field, p.lang); n != nil {
			idents = append(idents, goGrammar.Idents(n, p.src)...)
		}
	}
	return idents
}

func (p *parser) addParamsToScope(d *gotreesitter.Node, sc *treesitter.Scope) {
	for _, field := range []string{"receiver", "parameters", "result"} {
		params := d.ChildByFieldName(field, p.lang)
		if params == nil {
			continue
		}
		treesitter.Walk(params, func(n *gotreesitter.Node) bool {
			t := n.Type(p.lang)
			if t == "parameter_declaration" || t == "variadic_parameter_declaration" {
				for i := 0; i < n.ChildCount(); i++ {
					if n.FieldNameForChild(i, p.lang) == "name" {
						sc.Add(n.Child(i).Text(p.src))
					}
				}
				return false
			}
			return true
		})
	}
}

func (p *parser) addLHSIdents(lhs *gotreesitter.Node, sc *treesitter.Scope) {
	if lhs == nil {
		return
	}
	treesitter.Walk(lhs, func(n *gotreesitter.Node) bool {
		if n.Type(p.lang) == "identifier" {
			sc.Add(n.Text(p.src))
		}
		return true
	})
}

// walkScoped traverses n with lexical scope tracking, visiting RHS expressions
// before binding LHS identifiers.
func (p *parser) walkScoped(n *gotreesitter.Node, sc *treesitter.Scope, fn func(*gotreesitter.Node, *treesitter.Scope)) {
	if n == nil {
		return
	}
	switch n.Type(p.lang) {
	case "function_declaration", "method_declaration", "func_literal":
		sc = sc.Push()
		p.addParamsToScope(n, sc)
	case "block", "if_statement", "for_statement", "expression_switch_statement", "type_switch_statement",
		"expression_case", "default_case", "type_case", "communication_case":
		sc = sc.Push()
	case "short_var_declaration", "range_clause":
		fn(n, sc)
		p.walkScoped(n.ChildByFieldName("right", p.lang), sc, fn)
		p.addLHSIdents(n.ChildByFieldName("left", p.lang), sc)
		return
	case "var_spec":
		fn(n, sc)
		p.walkScoped(n.ChildByFieldName("value", p.lang), sc, fn)
		for i := 0; i < n.ChildCount(); i++ {
			if n.FieldNameForChild(i, p.lang) == "name" {
				sc.Add(n.Child(i).Text(p.src))
			}
		}
		return
	}
	fn(n, sc)
	for i := 0; i < n.ChildCount(); i++ {
		p.walkScoped(n.Child(i), sc, fn)
	}
}

func (p *parser) calleeKey(call *gotreesitter.Node, sc *treesitter.Scope) string {
	fn := call.ChildByFieldName("function", p.lang)
	if fn == nil {
		return ""
	}
	switch fn.Type(p.lang) {
	case "identifier":
		name := fn.Text(p.src)
		if builtins[name] || sc.Has(name) {
			return ""
		}
		return p.f.ModulePath + "." + name
	case "selector_expression":
		op := fn.ChildByFieldName("operand", p.lang)
		field := fn.ChildByFieldName("field", p.lang)
		if field == nil {
			return ""
		}
		if op != nil && op.Type(p.lang) == "identifier" {
			pkgName := op.Text(p.src)
			if !sc.Has(pkgName) {
				if imp, ok := p.imports[pkgName]; ok {
					return imp + "." + field.Text(p.src)
				}
			}
		}
		return "." + field.Text(p.src)
	}
	return ""
}

var builtins = map[string]bool{
	"append": true, "cap": true, "clear": true, "close": true, "complex": true, "copy": true,
	"delete": true, "imag": true, "len": true, "make": true, "max": true, "min": true, "new": true,
	"panic": true, "print": true, "println": true, "real": true, "recover": true,
	"bool": true, "byte": true, "error": true, "float32": true, "float64": true, "int": true,
	"int8": true, "int16": true, "int32": true, "int64": true, "rune": true, "string": true,
	"uint": true, "uint8": true, "uint16": true, "uint32": true, "uint64": true, "uintptr": true,
	"any": true,
}

func (p *parser) stmtHeadIdents(n *gotreesitter.Node) []string {
	field := func(name string) *gotreesitter.Node { return n.ChildByFieldName(name, p.lang) }
	switch n.Type(p.lang) {
	case "if_statement":
		return goGrammar.IdentsIn(p.src, field("initializer"), field("condition"))
	case "for_statement":
		var head []*gotreesitter.Node
		for i := 0; i < n.ChildCount(); i++ {
			if c := n.Child(i); c.Type(p.lang) != "block" {
				head = append(head, c)
			}
		}
		return goGrammar.IdentsIn(p.src, head...)
	case "expression_switch_statement":
		return goGrammar.IdentsIn(p.src, field("initializer"), field("value"))
	case "type_switch_statement":
		return goGrammar.IdentsIn(p.src, field("initializer"), field("alias"), field("value"))
	case "select_statement", "labeled_statement":
		return nil
	}
	return goGrammar.IdentsIn(p.src, n)
}

func (p *parser) stmtKinds(n *gotreesitter.Node) []string {
	switch n.Type(p.lang) {
	case "return_statement":
		return []string{"return"}
	case "defer_statement":
		return []string{"defer", "call"}
	case "go_statement":
		return []string{"go", "call"}
	case "for_statement":
		return []string{"loop"}
	case "if_statement":
		return []string{"if"}
	case "assignment_statement", "short_var_declaration":
		kinds := []string{"assign"}
		if rhs := n.ChildByFieldName("right", p.lang); rhs != nil {
			if first := rhs.NamedChild(0); first != nil && first.Type(p.lang) == "call_expression" {
				kinds = append(kinds, "call")
			}
		}
		return kinds
	case "inc_statement":
		return []string{"inc"}
	case "dec_statement":
		return []string{"dec"}
	case "call_expression", "expression_statement":
		return []string{"call"}
	}
	return nil
}

func (p *parser) isSingleReturnSelector(stmts []*gotreesitter.Node) bool {
	if len(stmts) != 1 || stmts[0].Type(p.lang) != "return_statement" {
		return false
	}
	exprs := p.returnExprs(stmts[0])
	return len(exprs) == 1 && exprs[0].Type(p.lang) == "selector_expression"
}

func (p *parser) isSingleReturnLiteral(stmts []*gotreesitter.Node) bool {
	if len(stmts) != 1 || stmts[0].Type(p.lang) != "return_statement" {
		return false
	}
	exprs := p.returnExprs(stmts[0])
	if len(exprs) != 1 {
		return false
	}
	x := exprs[0]
	if x.Type(p.lang) == "unary_expression" {
		x = x.ChildByFieldName("operand", p.lang)
	}
	return x != nil && x.Type(p.lang) == "composite_literal"
}

func (p *parser) isPassThrough(stmts []*gotreesitter.Node, params []string) bool {
	if len(stmts) != 1 {
		return false
	}
	var call *gotreesitter.Node
	switch stmts[0].Type(p.lang) {
	case "return_statement":
		exprs := p.returnExprs(stmts[0])
		if len(exprs) == 1 && exprs[0].Type(p.lang) == "call_expression" {
			call = exprs[0]
		}
	case "call_expression":
		call = stmts[0]
	case "expression_statement":
		if c := stmts[0].NamedChild(0); c != nil && c.Type(p.lang) == "call_expression" {
			call = c
		}
	}
	return goGrammar.PassesParams(call, params, p.src)
}

func (p *parser) returnExprs(ret *gotreesitter.Node) []*gotreesitter.Node {
	var exprs []*gotreesitter.Node
	for _, c := range goGrammar.Named(ret) {
		exprs = append(exprs, p.exprList(c)...)
	}
	return exprs
}
