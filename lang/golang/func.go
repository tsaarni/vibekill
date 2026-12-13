package golang

import (
	"strings"

	"github.com/odvcencio/gotreesitter"

	"github.com/tsaarni/vibekill"
	"github.com/tsaarni/vibekill/lang/internal/ts"
)

var goGrammar = &ts.Grammar{
	Lang:         goLang,
	CommentTypes: ts.Set("comment"),
	FlattenType:  "statement_list",
	BlockTypes:   ts.Set("block", "expression_case", "default_case", "type_case", "communication_case"),
	BranchTypes:  ts.Set("if_statement", "for_statement", "expression_case", "type_case", "communication_case"),
	CaseTypes:    ts.Set("expression_case", "type_case", "communication_case"),
	BoolOps:      ts.Set("&&", "||"),
	IdentTypes:   ts.Set("identifier", "type_identifier", "field_identifier", "package_identifier"),
	OpaqueTypes:  ts.Set("func_literal"),
	EmptyTypes:   ts.Set("nil"),
	StmtTypes: ts.Set("if_statement", "for_statement", "expression_switch_statement", "type_switch_statement",
		"select_statement", "return_statement", "defer_statement", "go_statement",
		"assignment_statement", "short_var_declaration", "inc_statement", "dec_statement",
		"send_statement", "var_declaration", "const_declaration", "labeled_statement",
		"call_expression", "expression_statement"),
	Walk: func(n *gotreesitter.Node, lang *gotreesitter.Language, src []byte, sc *ts.Scope, visit func(*gotreesitter.Node, *ts.Scope)) {
		(&parser{lang: lang, src: src}).walkScoped(n, sc, visit)
	},
}

// extractFunc normalizes a function or method declaration into a Func,
// computing complexity, body comments, code lines, calls, blocks and body shapes.
func (p *parser) extractFunc(d *gotreesitter.Node) *vibekill.Func {
	nameNode := d.ChildByFieldName("name", p.lang)
	name := ""
	nameSpan := ts.Span(p.path, d)
	if nameNode != nil {
		name = nameNode.Text(p.src)
		nameSpan = ts.Span(p.path, nameNode)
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
	span := ts.Span(p.path, d)
	body := d.ChildByFieldName("body", p.lang)
	sigSpan := span
	if body != nil {
		sigSpan.End = ts.Span(p.path, body).Start
	}

	fn := &vibekill.Func{
		Name:        name,
		DeclName:    declName,
		Receiver:    recv,
		Span:        span,
		NameSpan:    nameSpan,
		SigSpan:     sigSpan,
		Doc:         p.docFor(d),
		Exported:    p.public && isExported(name) && (!isMethod || isExported(recv)),
		HasBody:     body != nil,
		IsMethod:    isMethod,
		Lines:       span.End.Line - span.Start.Line + 1,
		Complexity:  1,
		DeclIdents:  p.funcSigIdents(d),
		CodeLines:   map[int]bool{},
		StmtsByLine: map[int]vibekill.StmtInfo{},
	}
	fn.Params, fn.ParamTypes = p.paramsOf(d.ChildByFieldName("parameters", p.lang))
	if body == nil {
		return fn
	}

	stmts := goGrammar.BlockStmts(body)
	fn.StmtCount = len(stmts)
	fn.Complexity = goGrammar.Complexity(body, p.src)
	fn.OwnComplexity = goGrammar.OwnComplexity(body, p.src)
	fn.Tokens = ts.Tokens(d.ChildByFieldName("parameters", p.lang), body, p.lang, p.src, fn.Params)

	fn.Comments = ts.BodyComments(p.f.Comments, ts.Span(p.path, body))
	ts.MarkCodeLines(stmts, p.lang, goGrammar.IsComment, fn.CodeLines)

	// Build initial lexical scope from receiver and parameters.
	sc := &ts.Scope{}
	p.addParamsToScope(d, sc)

	// Extract calls, blocks for reuse, and statement metadata for restate.
	key := func(n *gotreesitter.Node, sc *ts.Scope) string {
		if n.Type(p.lang) != "call_expression" {
			return ""
		}
		return p.calleeKey(n, sc)
	}
	fn.Calls = goGrammar.Calls(body, p.path, p.src, sc, key)
	fn.Blocks = goGrammar.Blocks(body, p.path, p.src, sc, key)
	goGrammar.StmtInfos(body, fn.StmtsByLine, func(n *gotreesitter.Node) vibekill.StmtInfo {
		return vibekill.StmtInfo{HeadIdents: p.stmtHeadIdents(n), KindWords: p.stmtKinds(n)}
	})

	// Body shape summaries for patterns checks.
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
	ts.Walk(recv, func(n *gotreesitter.Node) bool {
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

func (p *parser) addParamsToScope(d *gotreesitter.Node, sc *ts.Scope) {
	for _, field := range []string{"receiver", "parameters", "result"} {
		params := d.ChildByFieldName(field, p.lang)
		if params == nil {
			continue
		}
		ts.Walk(params, func(n *gotreesitter.Node) bool {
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

func (p *parser) addLHSIdents(lhs *gotreesitter.Node, sc *ts.Scope) {
	if lhs == nil {
		return
	}
	ts.Walk(lhs, func(n *gotreesitter.Node) bool {
		if n.Type(p.lang) == "identifier" {
			sc.Add(n.Text(p.src))
		}
		return true
	})
}

// walkScoped traverses n with lexical scope tracking, visiting RHS expressions
// before binding LHS identifiers.
func (p *parser) walkScoped(n *gotreesitter.Node, sc *ts.Scope, fn func(*gotreesitter.Node, *ts.Scope)) {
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

func (p *parser) calleeKey(call *gotreesitter.Node, sc *ts.Scope) string {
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
	var idents []string
	add := func(c *gotreesitter.Node) {
		if c != nil {
			idents = append(idents, goGrammar.Idents(c, p.src)...)
		}
	}
	switch n.Type(p.lang) {
	case "if_statement":
		add(n.ChildByFieldName("initializer", p.lang))
		add(n.ChildByFieldName("condition", p.lang))
	case "for_statement":
		for i := 0; i < n.ChildCount(); i++ {
			c := n.Child(i)
			if c.Type(p.lang) != "block" {
				add(c)
			}
		}
	case "expression_switch_statement":
		add(n.ChildByFieldName("initializer", p.lang))
		add(n.ChildByFieldName("value", p.lang))
	case "type_switch_statement":
		add(n.ChildByFieldName("initializer", p.lang))
		add(n.ChildByFieldName("alias", p.lang))
		add(n.ChildByFieldName("value", p.lang))
	case "select_statement", "labeled_statement":
	default:
		add(n)
	}
	return idents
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
	for i := 0; i < ret.ChildCount(); i++ {
		c := ret.Child(i)
		if c.Type(p.lang) == "expression_list" {
			for j := 0; j < c.ChildCount(); j++ {
				ec := c.Child(j)
				if ec.IsNamed() && ec.Type(p.lang) != "comment" {
					exprs = append(exprs, ec)
				}
			}
		} else if c.IsNamed() && c.Type(p.lang) != "comment" {
			exprs = append(exprs, c)
		}
	}
	return exprs
}
