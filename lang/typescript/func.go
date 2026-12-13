package typescript

import (
	"strings"

	"github.com/odvcencio/gotreesitter"

	"github.com/tsaarni/vibekill"
	"github.com/tsaarni/vibekill/lang/internal/ts"
)

// tsGrammar describes TypeScript; TSX has the same node types.
var tsGrammar = &ts.Grammar{
	Lang:         tsLang,
	CommentTypes: ts.Set("comment"),
	BlockTypes:   ts.Set("statement_block", "switch_case", "switch_default"),
	BranchTypes: ts.Set("if_statement", "for_statement", "for_in_statement", "while_statement", "do_statement",
		"switch_case", "catch_clause", "ternary_expression"),
	CaseTypes: ts.Set("switch_case"),
	BoolOps:   ts.Set("&&", "||", "??"),
	IdentTypes: ts.Set("identifier", "type_identifier", "property_identifier", "shorthand_property_identifier",
		"true", "false", "null", "undefined"),
	OpaqueTypes: ts.Set("arrow_function", "function_expression"),
	NestedTypes: ts.Set("function_declaration", "generator_function_declaration", "class_declaration", "class"),
	EmptyTypes:  ts.Set("undefined", "null"),
	StmtTypes: ts.Set("if_statement", "for_statement", "for_in_statement", "while_statement", "do_statement",
		"switch_statement", "return_statement", "throw_statement", "lexical_declaration",
		"variable_declaration", "expression_statement"),
	Walk: func(n *gotreesitter.Node, lang *gotreesitter.Language, src []byte, sc *ts.Scope, visit func(*gotreesitter.Node, *ts.Scope)) {
		(&parser{lang: lang, src: src}).walkScoped(n, sc, visit)
	},
}

var tsxGrammar = tsGrammar.WithLang(tsxLang)

// grammar returns the Grammar of lang, TypeScript or TSX.
func grammar(lang *gotreesitter.Language) *ts.Grammar {
	if lang == tsxLang {
		return tsxGrammar
	}
	return tsGrammar
}

// extractFuncNode normalizes a function declaration, method definition, arrow
// function, or function expression into a vibekill.Func.
func (p *parser) extractFuncNode(d, outer *gotreesitter.Node, name, receiver string, nameSpan vibekill.Span, doc *vibekill.CommentGroup, exported bool) *vibekill.Func {
	isMethod := receiver != ""
	declName := name
	if isMethod {
		declName = receiver + "." + name
	}
	span := ts.Span(p.path, outer)
	body := d.ChildByFieldName("body", p.lang)
	sigSpan := span
	if body != nil {
		sigSpan.End = ts.Span(p.path, body).Start
	}

	params, types := p.paramsOf(d.ChildByFieldName("parameters", p.lang))
	if len(params) == 0 {
		if single := d.ChildByFieldName("parameter", p.lang); single != nil && single.Type(p.lang) == "identifier" {
			params, types = []string{single.Text(p.src)}, []string{""}
		}
	}

	fn := &vibekill.Func{
		Name:        name,
		DeclName:    declName,
		Receiver:    receiver,
		Span:        span,
		NameSpan:    nameSpan,
		SigSpan:     sigSpan,
		Doc:         doc,
		Exported:    exported,
		HasBody:     body != nil,
		IsMethod:    isMethod,
		Lines:       span.End.Line - span.Start.Line + 1,
		Complexity:  1,
		Params:      params,
		ParamTypes:  types,
		DeclIdents:  p.funcSigIdents(d, name, receiver),
		CodeLines:   map[int]bool{},
		StmtsByLine: map[int]vibekill.StmtInfo{},
	}
	if body == nil {
		return fn
	}

	isBlock := body.Type(p.lang) == "statement_block"
	var stmts []*gotreesitter.Node
	if isBlock {
		stmts = p.g.BlockStmts(body)
		fn.StmtCount = len(stmts)
	} else {
		fn.StmtCount = 1
	}
	fn.Complexity = p.g.Complexity(body, p.src)
	fn.OwnComplexity = p.g.OwnComplexity(body, p.src)
	paramsNode := d.ChildByFieldName("parameters", p.lang)
	if paramsNode == nil {
		paramsNode = d.ChildByFieldName("parameter", p.lang)
	}
	fn.Tokens = ts.Tokens(paramsNode, body, p.lang, p.src, params)

	fn.Comments = ts.BodyComments(p.f.Comments, ts.Span(p.path, body))
	if isBlock {
		ts.MarkCodeLines(stmts, p.lang, p.g.IsComment, fn.CodeLines)
	} else {
		ts.MarkCodeLines([]*gotreesitter.Node{body}, p.lang, p.g.IsComment, fn.CodeLines)
	}

	sc := &ts.Scope{}
	p.addParamsToScope(d, sc)

	key := func(n *gotreesitter.Node, sc *ts.Scope) string {
		if n.Type(p.lang) != "call_expression" {
			return ""
		}
		return p.calleeKey(n, sc)
	}
	fn.Calls = p.g.Calls(body, p.path, p.src, sc, key)
	if isBlock {
		fn.Blocks = p.g.Blocks(body, p.path, p.src, sc, key)
		p.g.StmtInfos(body, fn.StmtsByLine, func(n *gotreesitter.Node) vibekill.StmtInfo {
			return vibekill.StmtInfo{HeadIdents: p.tsStmtHeadIdents(n), KindWords: p.tsStmtKinds(n)}
		})
	}
	fn.PassThrough = p.g.PassesParams(p.passThroughCall(body, stmts), fn.Params, p.src)

	return fn
}

// paramsOf returns the names and types of params, "_" for a destructured
// one and "" for a type not written.
func (p *parser) paramsOf(params *gotreesitter.Node) (names, types []string) {
	if params == nil {
		return nil, nil
	}
	for i := 0; i < params.ChildCount(); i++ {
		c := params.Child(i)
		name := "_"
		switch c.Type(p.lang) {
		case "required_parameter", "optional_parameter":
			if pat := c.ChildByFieldName("pattern", p.lang); pat != nil && pat.Type(p.lang) == "identifier" {
				name = pat.Text(p.src)
			}
		case "rest_pattern":
			if id := ts.FindChild(c, p.lang, "identifier"); id != nil {
				name = id.Text(p.src)
			}
		case "identifier":
			name = c.Text(p.src)
		default:
			continue
		}
		typ := ""
		if t := c.ChildByFieldName("type", p.lang); t != nil {
			typ = strings.TrimSpace(strings.TrimPrefix(t.Text(p.src), ":"))
		}
		names, types = append(names, name), append(types, typ)
	}
	return names, types
}

func (p *parser) funcSigIdents(d *gotreesitter.Node, name, receiver string) []string {
	var idents []string
	if receiver != "" {
		idents = append(idents, receiver)
	}
	if name != "" {
		idents = append(idents, name)
	}
	for _, field := range []string{"type_parameters", "parameters", "parameter", "return_type"} {
		if n := d.ChildByFieldName(field, p.lang); n != nil {
			idents = append(idents, p.g.Idents(n, p.src)...)
		}
	}
	return idents
}

func (p *parser) addParamsToScope(d *gotreesitter.Node, sc *ts.Scope) {
	if single := d.ChildByFieldName("parameter", p.lang); single != nil && single.Type(p.lang) == "identifier" {
		sc.Add(single.Text(p.src))
	}
	params := d.ChildByFieldName("parameters", p.lang)
	if params == nil {
		return
	}
	for i := 0; i < params.ChildCount(); i++ {
		c := params.Child(i)
		switch c.Type(p.lang) {
		case "required_parameter", "optional_parameter":
			p.addPatternIdents(c.ChildByFieldName("pattern", p.lang), sc)
		case "identifier":
			sc.Add(c.Text(p.src))
		}
	}
}

func (p *parser) addPatternIdents(pat *gotreesitter.Node, sc *ts.Scope) {
	if pat == nil {
		return
	}
	ts.Walk(pat, func(n *gotreesitter.Node) bool {
		switch n.Type(p.lang) {
		case "identifier", "shorthand_property_identifier_pattern":
			sc.Add(n.Text(p.src))
		}
		return true
	})
}

// walkScoped traverses n with lexical scope tracking, visiting initializer
// expressions before binding declared identifiers.
func (p *parser) walkScoped(n *gotreesitter.Node, sc *ts.Scope, fn func(*gotreesitter.Node, *ts.Scope)) {
	if n == nil {
		return
	}
	switch n.Type(p.lang) {
	case "function_declaration", "method_definition", "arrow_function", "function_expression":
		sc = sc.Push()
		p.addParamsToScope(n, sc)
	case "statement_block", "if_statement", "for_statement", "for_in_statement", "switch_case", "switch_default":
		sc = sc.Push()
	case "catch_clause":
		sc = sc.Push()
		if param := n.ChildByFieldName("parameter", p.lang); param != nil {
			p.addPatternIdents(param, sc)
		}
	case "variable_declarator":
		fn(n, sc)
		p.walkScoped(n.ChildByFieldName("value", p.lang), sc, fn)
		p.addPatternIdents(n.ChildByFieldName("name", p.lang), sc)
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
		if tsBuiltins[name] || sc.Has(name) {
			return ""
		}
		if sym, ok := p.imports.named[name]; ok {
			return sym.mod + "." + sym.name
		}
		return p.f.ModulePath + "." + name
	case "member_expression":
		obj := fn.ChildByFieldName("object", p.lang)
		prop := fn.ChildByFieldName("property", p.lang)
		if prop == nil {
			return ""
		}
		if obj != nil && obj.Type(p.lang) == "identifier" {
			objName := obj.Text(p.src)
			if tsBuiltins[objName] {
				return ""
			}
			if !sc.Has(objName) {
				if nsMod, ok := p.imports.namespace[objName]; ok {
					return nsMod + "." + prop.Text(p.src)
				}
			}
		}
		return "." + prop.Text(p.src)
	}
	return ""
}

var tsBuiltins = map[string]bool{
	"Array": true, "BigInt": true, "Boolean": true, "Buffer": true, "Date": true,
	"Error": true, "JSON": true, "Map": true, "Math": true, "Number": true,
	"Object": true, "Promise": true, "RegExp": true, "Set": true, "String": true,
	"Symbol": true, "URL": true, "WeakMap": true, "WeakSet": true,
	"atob": true, "btoa": true, "clearInterval": true, "clearTimeout": true,
	"console": true, "decodeURI": true, "decodeURIComponent": true,
	"encodeURI": true, "encodeURIComponent": true, "fetch": true,
	"isFinite": true, "isNaN": true, "parseFloat": true, "parseInt": true,
	"process": true, "require": true, "setInterval": true, "setTimeout": true,
	"structuredClone": true,
}

func (p *parser) tsStmtHeadIdents(n *gotreesitter.Node) []string {
	var idents []string
	add := func(c *gotreesitter.Node) {
		if c != nil {
			idents = append(idents, p.g.Idents(c, p.src)...)
		}
	}
	switch n.Type(p.lang) {
	case "if_statement", "while_statement":
		add(n.ChildByFieldName("condition", p.lang))
	case "for_statement":
		add(n.ChildByFieldName("initializer", p.lang))
		add(n.ChildByFieldName("condition", p.lang))
		add(n.ChildByFieldName("increment", p.lang))
	case "for_in_statement":
		add(n.ChildByFieldName("left", p.lang))
		add(n.ChildByFieldName("right", p.lang))
	case "switch_statement":
		add(n.ChildByFieldName("value", p.lang))
	default:
		add(n)
	}
	return idents
}

func (p *parser) tsStmtKinds(n *gotreesitter.Node) []string {
	switch n.Type(p.lang) {
	case "return_statement":
		return []string{"return"}
	case "throw_statement":
		return []string{"throw"}
	case "for_statement", "for_in_statement", "while_statement", "do_statement":
		return []string{"loop"}
	case "if_statement":
		return []string{"if"}
	case "lexical_declaration", "variable_declaration":
		kinds := []string{"assign"}
		ts.Walk(n, func(c *gotreesitter.Node) bool {
			if c.Type(p.lang) == "call_expression" {
				kinds = append(kinds, "call")
				return false
			}
			if c.Type(p.lang) == "await_expression" {
				kinds = append(kinds, "await")
			}
			return true
		})
		return kinds
	case "expression_statement":
		inner := n.NamedChild(0)
		if inner == nil {
			return nil
		}
		switch inner.Type(p.lang) {
		case "assignment_expression":
			return []string{"assign"}
		case "update_expression":
			if op := inner.ChildByFieldName("operator", p.lang); op != nil && op.Text(p.src) == "--" {
				return []string{"dec"}
			}
			return []string{"inc"}
		case "await_expression":
			return []string{"await", "call"}
		case "call_expression":
			return []string{"call"}
		}
	}
	return nil
}

// passThroughCall returns the call that a body made of one call or one
// return of a call makes, or nil.
func (p *parser) passThroughCall(body *gotreesitter.Node, stmts []*gotreesitter.Node) *gotreesitter.Node {
	if body.Type(p.lang) != "statement_block" {
		if body.Type(p.lang) == "call_expression" {
			return body
		}
		return nil
	}
	if len(stmts) != 1 {
		return nil
	}
	switch stmts[0].Type(p.lang) {
	case "return_statement", "expression_statement":
		if c := stmts[0].NamedChild(0); c != nil && c.Type(p.lang) == "call_expression" {
			return c
		}
	}
	return nil
}
