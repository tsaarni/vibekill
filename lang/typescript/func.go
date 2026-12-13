package typescript

import (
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
	BoolOps: ts.Set("&&", "||", "??"),
	IdentTypes: ts.Set("identifier", "type_identifier", "property_identifier", "shorthand_property_identifier",
		"true", "false", "null", "undefined"),
	OpaqueTypes: ts.Set("arrow_function", "function_expression"),
	StmtTypes: ts.Set("if_statement", "for_statement", "for_in_statement", "while_statement", "do_statement",
		"switch_statement", "return_statement", "throw_statement", "lexical_declaration",
		"variable_declaration", "expression_statement"),
	Walk: walkScoped,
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
func extractFuncNode(d, outer *gotreesitter.Node, name, receiver string, nameSpan vibekill.Span, lang *gotreesitter.Language, filePath string, src []byte, f *vibekill.File, imports *importIndex, doc *vibekill.CommentGroup, exported bool) *vibekill.Func {
	isMethod := receiver != ""
	declName := name
	if isMethod {
		declName = receiver + "." + name
	}
	span := ts.Span(filePath, outer)
	body := d.ChildByFieldName("body", lang)
	sigSpan := span
	if body != nil {
		sigSpan.End = ts.Span(filePath, body).Start
	}

	params := paramNames(d.ChildByFieldName("parameters", lang), lang, src)
	if len(params) == 0 {
		if single := d.ChildByFieldName("parameter", lang); single != nil && single.Type(lang) == "identifier" {
			params = []string{single.Text(src)}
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
		DeclIdents:  funcSigIdents(d, name, receiver, lang, src),
		CodeLines:   map[int]bool{},
		StmtsByLine: map[int]vibekill.StmtInfo{},
	}
	if body == nil {
		return fn
	}

	g := grammar(lang)
	isBlock := body.Type(lang) == "statement_block"
	var stmts []*gotreesitter.Node
	if isBlock {
		stmts = g.BlockStmts(body)
		fn.StmtCount = len(stmts)
	} else {
		fn.StmtCount = 1
	}
	fn.Complexity = g.Complexity(body, src)
	paramsNode := d.ChildByFieldName("parameters", lang)
	if paramsNode == nil {
		paramsNode = d.ChildByFieldName("parameter", lang)
	}
	fn.Tokens = ts.Tokens(paramsNode, body, lang, src, params)

	fn.Comments = ts.BodyComments(f.Comments, ts.Span(filePath, body))
	if isBlock {
		ts.MarkCodeLines(stmts, lang, g.IsComment, fn.CodeLines)
	} else {
		ts.MarkCodeLines([]*gotreesitter.Node{body}, lang, g.IsComment, fn.CodeLines)
	}

	sc := &ts.Scope{}
	addParamsToScope(d, lang, src, sc)

	key := func(n *gotreesitter.Node, sc *ts.Scope) string {
		if n.Type(lang) != "call_expression" {
			return ""
		}
		return calleeKey(n, lang, src, f.ModulePath, imports, sc)
	}
	fn.Calls = g.Calls(body, filePath, src, sc, key)
	if isBlock {
		fn.Blocks = g.Blocks(body, filePath, src, sc, key)
		g.StmtInfos(body, fn.StmtsByLine, func(n *gotreesitter.Node) vibekill.StmtInfo {
			return vibekill.StmtInfo{HeadIdents: tsStmtHeadIdents(n, lang, src), KindWords: tsStmtKinds(n, lang, src)}
		})
	}
	fn.PassThrough = g.PassesParams(passThroughCall(body, stmts, lang), fn.Params, src)

	return fn
}

func paramNames(params *gotreesitter.Node, lang *gotreesitter.Language, src []byte) []string {
	if params == nil {
		return nil
	}
	var names []string
	for i := 0; i < params.ChildCount(); i++ {
		c := params.Child(i)
		switch c.Type(lang) {
		case "required_parameter", "optional_parameter":
			pat := c.ChildByFieldName("pattern", lang)
			if pat != nil && pat.Type(lang) == "identifier" {
				names = append(names, pat.Text(src))
			} else {
				names = append(names, "_")
			}
		case "rest_pattern":
			if id := ts.FindChild(c, lang, "identifier"); id != nil {
				names = append(names, id.Text(src))
			} else {
				names = append(names, "_")
			}
		case "identifier":
			names = append(names, c.Text(src))
		}
	}
	return names
}

func funcSigIdents(d *gotreesitter.Node, name, receiver string, lang *gotreesitter.Language, src []byte) []string {
	var idents []string
	if receiver != "" {
		idents = append(idents, receiver)
	}
	if name != "" {
		idents = append(idents, name)
	}
	for _, field := range []string{"type_parameters", "parameters", "parameter", "return_type"} {
		if n := d.ChildByFieldName(field, lang); n != nil {
			idents = append(idents, grammar(lang).Idents(n, src)...)
		}
	}
	return idents
}

func addParamsToScope(d *gotreesitter.Node, lang *gotreesitter.Language, src []byte, sc *ts.Scope) {
	if single := d.ChildByFieldName("parameter", lang); single != nil && single.Type(lang) == "identifier" {
		sc.Add(single.Text(src))
	}
	p := d.ChildByFieldName("parameters", lang)
	if p == nil {
		return
	}
	for i := 0; i < p.ChildCount(); i++ {
		c := p.Child(i)
		switch c.Type(lang) {
		case "required_parameter", "optional_parameter":
			addPatternIdents(c.ChildByFieldName("pattern", lang), lang, src, sc)
		case "identifier":
			sc.Add(c.Text(src))
		}
	}
}

func addPatternIdents(pat *gotreesitter.Node, lang *gotreesitter.Language, src []byte, sc *ts.Scope) {
	if pat == nil {
		return
	}
	ts.Walk(pat, func(n *gotreesitter.Node) bool {
		switch n.Type(lang) {
		case "identifier", "shorthand_property_identifier_pattern":
			sc.Add(n.Text(src))
		}
		return true
	})
}

// walkScoped traverses n with lexical scope tracking, visiting initializer
// expressions before binding declared identifiers.
func walkScoped(n *gotreesitter.Node, lang *gotreesitter.Language, src []byte, sc *ts.Scope, fn func(*gotreesitter.Node, *ts.Scope)) {
	if n == nil {
		return
	}
	switch n.Type(lang) {
	case "function_declaration", "method_definition", "arrow_function", "function_expression":
		sc = sc.Push()
		addParamsToScope(n, lang, src, sc)
	case "statement_block", "if_statement", "for_statement", "for_in_statement", "switch_case", "switch_default":
		sc = sc.Push()
	case "catch_clause":
		sc = sc.Push()
		if p := n.ChildByFieldName("parameter", lang); p != nil {
			addPatternIdents(p, lang, src, sc)
		}
	case "variable_declarator":
		fn(n, sc)
		walkScoped(n.ChildByFieldName("value", lang), lang, src, sc, fn)
		addPatternIdents(n.ChildByFieldName("name", lang), lang, src, sc)
		return
	}
	fn(n, sc)
	for i := 0; i < n.ChildCount(); i++ {
		walkScoped(n.Child(i), lang, src, sc, fn)
	}
}

func calleeKey(call *gotreesitter.Node, lang *gotreesitter.Language, src []byte, mod string, imports *importIndex, sc *ts.Scope) string {
	fn := call.ChildByFieldName("function", lang)
	if fn == nil {
		return ""
	}
	switch fn.Type(lang) {
	case "identifier":
		name := fn.Text(src)
		if tsBuiltins[name] || sc.Has(name) {
			return ""
		}
		if sym, ok := imports.named[name]; ok {
			return sym.mod + "." + sym.name
		}
		return mod + "." + name
	case "member_expression":
		obj := fn.ChildByFieldName("object", lang)
		prop := fn.ChildByFieldName("property", lang)
		if prop == nil {
			return ""
		}
		if obj != nil && obj.Type(lang) == "identifier" {
			objName := obj.Text(src)
			if tsBuiltins[objName] {
				return ""
			}
			if !sc.Has(objName) {
				if nsMod, ok := imports.namespace[objName]; ok {
					return nsMod + "." + prop.Text(src)
				}
			}
		}
		return "." + prop.Text(src)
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

func tsStmtHeadIdents(n *gotreesitter.Node, lang *gotreesitter.Language, src []byte) []string {
	var idents []string
	add := func(c *gotreesitter.Node) {
		if c != nil {
			idents = append(idents, grammar(lang).Idents(c, src)...)
		}
	}
	switch n.Type(lang) {
	case "if_statement", "while_statement":
		add(n.ChildByFieldName("condition", lang))
	case "for_statement":
		add(n.ChildByFieldName("initializer", lang))
		add(n.ChildByFieldName("condition", lang))
		add(n.ChildByFieldName("increment", lang))
	case "for_in_statement":
		add(n.ChildByFieldName("left", lang))
		add(n.ChildByFieldName("right", lang))
	case "switch_statement":
		add(n.ChildByFieldName("value", lang))
	default:
		add(n)
	}
	return idents
}

func tsStmtKinds(n *gotreesitter.Node, lang *gotreesitter.Language, src []byte) []string {
	switch n.Type(lang) {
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
			if c.Type(lang) == "call_expression" {
				kinds = append(kinds, "call")
				return false
			}
			if c.Type(lang) == "await_expression" {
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
		switch inner.Type(lang) {
		case "assignment_expression":
			return []string{"assign"}
		case "update_expression":
			if op := inner.ChildByFieldName("operator", lang); op != nil && op.Text(src) == "--" {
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
func passThroughCall(body *gotreesitter.Node, stmts []*gotreesitter.Node, lang *gotreesitter.Language) *gotreesitter.Node {
	if body.Type(lang) != "statement_block" {
		if body.Type(lang) == "call_expression" {
			return body
		}
		return nil
	}
	if len(stmts) != 1 {
		return nil
	}
	switch stmts[0].Type(lang) {
	case "return_statement", "expression_statement":
		if c := stmts[0].NamedChild(0); c != nil && c.Type(lang) == "call_expression" {
			return c
		}
	}
	return nil
}
