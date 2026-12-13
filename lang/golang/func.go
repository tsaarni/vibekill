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
	BoolOps:      ts.Set("&&", "||"),
	IdentTypes:   ts.Set("identifier", "type_identifier", "field_identifier", "package_identifier"),
	OpaqueTypes:  ts.Set("func_literal"),
	StmtTypes: ts.Set("if_statement", "for_statement", "expression_switch_statement", "type_switch_statement",
		"select_statement", "return_statement", "defer_statement", "go_statement",
		"assignment_statement", "short_var_declaration", "inc_statement", "dec_statement",
		"send_statement", "var_declaration", "const_declaration", "labeled_statement",
		"call_expression", "expression_statement"),
	Walk: walkScoped,
}

// extractFunc normalizes a function or method declaration into a Func,
// computing complexity, body comments, code lines, calls, blocks and body shapes.
func extractFunc(d *gotreesitter.Node, lang *gotreesitter.Language, path string, src []byte, f *vibekill.File, importNames map[string]string, doc *vibekill.CommentGroup, public bool) *vibekill.Func {
	nameNode := d.ChildByFieldName("name", lang)
	name := ""
	nameSpan := ts.Span(path, d)
	if nameNode != nil {
		name = nameNode.Text(src)
		nameSpan = ts.Span(path, nameNode)
	}
	isMethod := d.Type(lang) == "method_declaration"
	recv := ""
	if isMethod {
		recv = recvTypeName(d.ChildByFieldName("receiver", lang), lang, src)
	}
	declName := name
	if recv != "" {
		declName = recv + "." + name
	}
	span := ts.Span(path, d)
	body := d.ChildByFieldName("body", lang)
	sigSpan := span
	if body != nil {
		sigSpan.End = ts.Span(path, body).Start
	}

	fn := &vibekill.Func{
		Name:        name,
		DeclName:    declName,
		Receiver:    recv,
		Span:        span,
		NameSpan:    nameSpan,
		SigSpan:     sigSpan,
		Doc:         doc,
		Exported:    public && isExported(name) && (!isMethod || isExported(recv)),
		HasBody:     body != nil,
		IsMethod:    isMethod,
		Lines:       span.End.Line - span.Start.Line + 1,
		Complexity:  1,
		Params:      paramNames(d.ChildByFieldName("parameters", lang), lang, src),
		DeclIdents:  funcSigIdents(d, lang, src),
		CodeLines:   map[int]bool{},
		StmtsByLine: map[int]vibekill.StmtInfo{},
	}
	if body == nil {
		return fn
	}

	stmts := goGrammar.BlockStmts(body)
	fn.StmtCount = len(stmts)
	fn.Complexity = goGrammar.Complexity(body, src)
	fn.Tokens = ts.Tokens(d.ChildByFieldName("parameters", lang), body, lang, src, fn.Params)

	fn.Comments = ts.BodyComments(f.Comments, ts.Span(path, body))
	ts.MarkCodeLines(stmts, lang, goGrammar.IsComment, fn.CodeLines)

	// Build initial lexical scope from receiver and parameters.
	sc := &ts.Scope{}
	addParamsToScope(d, lang, src, sc)

	// Extract calls, blocks for reuse, and statement metadata for restate.
	key := func(n *gotreesitter.Node, sc *ts.Scope) string {
		if n.Type(lang) != "call_expression" {
			return ""
		}
		return calleeKey(n, lang, src, f.ModulePath, importNames, sc)
	}
	fn.Calls = goGrammar.Calls(body, path, src, sc, key)
	fn.Blocks = goGrammar.Blocks(body, path, src, sc, key)
	goGrammar.StmtInfos(body, fn.StmtsByLine, func(n *gotreesitter.Node) vibekill.StmtInfo {
		return vibekill.StmtInfo{HeadIdents: goStmtHeadIdents(n, lang, src), KindWords: goStmtKinds(n, lang)}
	})

	// Body shape summaries for patterns checks.
	if isMethod && len(name) >= 4 && strings.HasPrefix(name, "Get") && isExported(name[3:]) {
		if isSingleReturnSelector(stmts, lang) {
			fn.GetterField = name[3:]
		}
	}
	fn.PassThrough = isPassThrough(stmts, fn.Params, lang, src)
	if !isMethod && strings.HasPrefix(name, "new") && isSingleReturnLiteral(stmts, lang) {
		fn.ReturnsLiteral = true
	}

	return fn
}

func recvTypeName(recv *gotreesitter.Node, lang *gotreesitter.Language, src []byte) string {
	if recv == nil {
		return ""
	}
	var typ *gotreesitter.Node
	ts.Walk(recv, func(n *gotreesitter.Node) bool {
		if n.Type(lang) == "parameter_declaration" {
			typ = n.ChildByFieldName("type", lang)
			return false
		}
		return true
	})
	for typ != nil {
		switch typ.Type(lang) {
		case "pointer_type":
			typ = typ.NamedChild(0)
		case "generic_type":
			typ = typ.ChildByFieldName("type", lang)
		case "type_identifier":
			return typ.Text(src)
		default:
			return ""
		}
	}
	return ""
}

func paramNames(params *gotreesitter.Node, lang *gotreesitter.Language, src []byte) []string {
	if params == nil {
		return nil
	}
	var names []string
	for i := 0; i < params.ChildCount(); i++ {
		c := params.Child(i)
		t := c.Type(lang)
		if t != "parameter_declaration" && t != "variadic_parameter_declaration" {
			continue
		}
		found := 0
		for j := 0; j < c.ChildCount(); j++ {
			if c.FieldNameForChild(j, lang) == "name" {
				names = append(names, c.Child(j).Text(src))
				found++
			}
		}
		if found == 0 {
			names = append(names, "_")
		}
	}
	return names
}

func funcSigIdents(d *gotreesitter.Node, lang *gotreesitter.Language, src []byte) []string {
	var idents []string
	for _, field := range []string{"receiver", "name", "type_parameters", "parameters", "result"} {
		if n := d.ChildByFieldName(field, lang); n != nil {
			idents = append(idents, goGrammar.Idents(n, src)...)
		}
	}
	return idents
}

func addParamsToScope(d *gotreesitter.Node, lang *gotreesitter.Language, src []byte, sc *ts.Scope) {
	for _, field := range []string{"receiver", "parameters", "result"} {
		p := d.ChildByFieldName(field, lang)
		if p == nil {
			continue
		}
		ts.Walk(p, func(n *gotreesitter.Node) bool {
			t := n.Type(lang)
			if t == "parameter_declaration" || t == "variadic_parameter_declaration" {
				for i := 0; i < n.ChildCount(); i++ {
					if n.FieldNameForChild(i, lang) == "name" {
						sc.Add(n.Child(i).Text(src))
					}
				}
				return false
			}
			return true
		})
	}
}

func addLHSIdents(lhs *gotreesitter.Node, lang *gotreesitter.Language, src []byte, sc *ts.Scope) {
	if lhs == nil {
		return
	}
	ts.Walk(lhs, func(n *gotreesitter.Node) bool {
		if n.Type(lang) == "identifier" {
			sc.Add(n.Text(src))
		}
		return true
	})
}

// walkScoped traverses n with lexical scope tracking, visiting RHS expressions
// before binding LHS identifiers.
func walkScoped(n *gotreesitter.Node, lang *gotreesitter.Language, src []byte, sc *ts.Scope, fn func(*gotreesitter.Node, *ts.Scope)) {
	if n == nil {
		return
	}
	t := n.Type(lang)
	switch t {
	case "function_declaration", "method_declaration", "func_literal":
		sc = sc.Push()
		addParamsToScope(n, lang, src, sc)
	case "block", "if_statement", "for_statement", "expression_switch_statement", "type_switch_statement",
		"expression_case", "default_case", "type_case", "communication_case":
		sc = sc.Push()
	case "short_var_declaration":
		fn(n, sc)
		walkScoped(n.ChildByFieldName("right", lang), lang, src, sc, fn)
		addLHSIdents(n.ChildByFieldName("left", lang), lang, src, sc)
		return
	case "var_spec":
		fn(n, sc)
		walkScoped(n.ChildByFieldName("value", lang), lang, src, sc, fn)
		for i := 0; i < n.ChildCount(); i++ {
			if n.FieldNameForChild(i, lang) == "name" {
				sc.Add(n.Child(i).Text(src))
			}
		}
		return
	case "range_clause":
		fn(n, sc)
		walkScoped(n.ChildByFieldName("right", lang), lang, src, sc, fn)
		addLHSIdents(n.ChildByFieldName("left", lang), lang, src, sc)
		return
	}
	fn(n, sc)
	for i := 0; i < n.ChildCount(); i++ {
		walkScoped(n.Child(i), lang, src, sc, fn)
	}
}

func calleeKey(call *gotreesitter.Node, lang *gotreesitter.Language, src []byte, pkg string, imports map[string]string, sc *ts.Scope) string {
	fn := call.ChildByFieldName("function", lang)
	if fn == nil {
		return ""
	}
	switch fn.Type(lang) {
	case "identifier":
		name := fn.Text(src)
		if builtins[name] || sc.Has(name) {
			return ""
		}
		return pkg + "." + name
	case "selector_expression":
		op := fn.ChildByFieldName("operand", lang)
		field := fn.ChildByFieldName("field", lang)
		if field == nil {
			return ""
		}
		if op != nil && op.Type(lang) == "identifier" {
			pkgName := op.Text(src)
			if !sc.Has(pkgName) {
				if p, ok := imports[pkgName]; ok {
					return p + "." + field.Text(src)
				}
			}
		}
		return "." + field.Text(src)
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

func goStmtHeadIdents(n *gotreesitter.Node, lang *gotreesitter.Language, src []byte) []string {
	var idents []string
	add := func(c *gotreesitter.Node) {
		if c != nil {
			idents = append(idents, goGrammar.Idents(c, src)...)
		}
	}
	switch n.Type(lang) {
	case "if_statement":
		add(n.ChildByFieldName("initializer", lang))
		add(n.ChildByFieldName("condition", lang))
	case "for_statement":
		for i := 0; i < n.ChildCount(); i++ {
			c := n.Child(i)
			if c.Type(lang) != "block" {
				add(c)
			}
		}
	case "expression_switch_statement":
		add(n.ChildByFieldName("initializer", lang))
		add(n.ChildByFieldName("value", lang))
	case "type_switch_statement":
		add(n.ChildByFieldName("initializer", lang))
		add(n.ChildByFieldName("alias", lang))
		add(n.ChildByFieldName("value", lang))
	case "select_statement", "labeled_statement":
	default:
		add(n)
	}
	return idents
}

func goStmtKinds(n *gotreesitter.Node, lang *gotreesitter.Language) []string {
	switch n.Type(lang) {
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
		if rhs := n.ChildByFieldName("right", lang); rhs != nil {
			if first := rhs.NamedChild(0); first != nil && first.Type(lang) == "call_expression" {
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

func isSingleReturnSelector(stmts []*gotreesitter.Node, lang *gotreesitter.Language) bool {
	if len(stmts) != 1 || stmts[0].Type(lang) != "return_statement" {
		return false
	}
	exprs := returnExprs(stmts[0], lang)
	return len(exprs) == 1 && exprs[0].Type(lang) == "selector_expression"
}

func isSingleReturnLiteral(stmts []*gotreesitter.Node, lang *gotreesitter.Language) bool {
	if len(stmts) != 1 || stmts[0].Type(lang) != "return_statement" {
		return false
	}
	exprs := returnExprs(stmts[0], lang)
	if len(exprs) != 1 {
		return false
	}
	x := exprs[0]
	if x.Type(lang) == "unary_expression" {
		x = x.ChildByFieldName("operand", lang)
	}
	return x != nil && x.Type(lang) == "composite_literal"
}

func isPassThrough(stmts []*gotreesitter.Node, params []string, lang *gotreesitter.Language, src []byte) bool {
	if len(stmts) != 1 {
		return false
	}
	var call *gotreesitter.Node
	switch stmts[0].Type(lang) {
	case "return_statement":
		exprs := returnExprs(stmts[0], lang)
		if len(exprs) == 1 && exprs[0].Type(lang) == "call_expression" {
			call = exprs[0]
		}
	case "call_expression":
		call = stmts[0]
	case "expression_statement":
		if c := stmts[0].NamedChild(0); c != nil && c.Type(lang) == "call_expression" {
			call = c
		}
	}
	return goGrammar.PassesParams(call, params, src)
}

func returnExprs(ret *gotreesitter.Node, lang *gotreesitter.Language) []*gotreesitter.Node {
	var exprs []*gotreesitter.Node
	for i := 0; i < ret.ChildCount(); i++ {
		c := ret.Child(i)
		if c.Type(lang) == "expression_list" {
			for j := 0; j < c.ChildCount(); j++ {
				ec := c.Child(j)
				if ec.IsNamed() && ec.Type(lang) != "comment" {
					exprs = append(exprs, ec)
				}
			}
		} else if c.IsNamed() && c.Type(lang) != "comment" {
			exprs = append(exprs, c)
		}
	}
	return exprs
}
