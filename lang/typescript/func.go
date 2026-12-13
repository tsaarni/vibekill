package typescript

import (
	"github.com/odvcencio/gotreesitter"

	"github.com/tsaarni/vibekill"
	"github.com/tsaarni/vibekill/lang/internal/ts"
)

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

	isBlock := body.Type(lang) == "statement_block"
	var stmts []*gotreesitter.Node
	if isBlock {
		stmts = blockStmts(body, lang)
		fn.StmtCount = len(stmts)
	} else {
		fn.StmtCount = 1
	}
	fn.Complexity = calcComplexity(body, lang, src)
	paramsNode := d.ChildByFieldName("parameters", lang)
	if paramsNode == nil {
		paramsNode = d.ChildByFieldName("parameter", lang)
	}
	fn.Tokens = ts.Tokens(paramsNode, body, lang, src, params)

	fn.Comments = ts.BodyComments(f.Comments, ts.Span(filePath, body))
	isComment := func(t string) bool { return t == "comment" }
	if isBlock {
		ts.MarkCodeLines(stmts, lang, isComment, fn.CodeLines)
	} else {
		ts.MarkCodeLines([]*gotreesitter.Node{body}, lang, isComment, fn.CodeLines)
	}

	sc := &ts.Scope{}
	addParamsToScope(d, lang, src, sc)

	fn.Calls = collectCalls(body, lang, filePath, src, f.ModulePath, imports, sc)
	if isBlock {
		fn.Blocks = collectBlocks(body, lang, filePath, src, f.ModulePath, imports, sc)
		collectStmts(body, lang, src, fn.StmtsByLine)
	}
	fn.PassThrough = isPassThrough(body, stmts, fn.Params, lang, src)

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
			idents = append(idents, collectIdents(n, lang, src)...)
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

func blockStmts(block *gotreesitter.Node, lang *gotreesitter.Language) []*gotreesitter.Node {
	var out []*gotreesitter.Node
	for i := 0; i < block.ChildCount(); i++ {
		c := block.Child(i)
		if c.IsNamed() && c.Type(lang) != "comment" {
			out = append(out, c)
		}
	}
	return out
}

func calcComplexity(body *gotreesitter.Node, lang *gotreesitter.Language, src []byte) int {
	c := 1
	ts.Walk(body, func(n *gotreesitter.Node) bool {
		switch n.Type(lang) {
		case "if_statement", "for_statement", "for_in_statement", "while_statement", "do_statement",
			"switch_case", "catch_clause", "ternary_expression":
			c++
		case "binary_expression":
			if op := n.ChildByFieldName("operator", lang); op != nil {
				switch op.Text(src) {
				case "&&", "||", "??":
					c++
				}
			}
		}
		return true
	})
	return c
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

func collectCalls(root *gotreesitter.Node, lang *gotreesitter.Language, filePath string, src []byte, mod string, imports *importIndex, base *ts.Scope) []vibekill.Call {
	var calls []vibekill.Call
	walkScoped(root, lang, src, base, func(n *gotreesitter.Node, sc *ts.Scope) {
		if n.Type(lang) == "call_expression" {
			if k := calleeKey(n, lang, src, mod, imports, sc); k != "" {
				calls = append(calls, vibekill.Call{CalleeKey: k, Span: ts.Span(filePath, n)})
			}
		}
	})
	return calls
}

func collectBlocks(body *gotreesitter.Node, lang *gotreesitter.Language, filePath string, src []byte, mod string, imports *importIndex, base *ts.Scope) []vibekill.Block {
	var blocks []vibekill.Block
	walkScoped(body, lang, src, base, func(n *gotreesitter.Node, sc *ts.Scope) {
		switch n.Type(lang) {
		case "statement_block", "switch_case", "switch_default":
			stmts := blockStmts(n, lang)
			if len(stmts) == 0 {
				return
			}
			b := vibekill.Block{Span: ts.Span(filePath, n), IsBody: n == body}
			stmtScope := sc.Push()
			for _, st := range stmts {
				var uses []string
				walkScoped(st, lang, src, stmtScope, func(c *gotreesitter.Node, inner *ts.Scope) {
					if c.Type(lang) == "call_expression" {
						if k := calleeKey(c, lang, src, mod, imports, inner); k != "" {
							uses = append(uses, k)
						}
					}
				})
				b.Stmts = append(b.Stmts, vibekill.StmtUses{Span: ts.Span(filePath, st), Uses: uses})
			}
			blocks = append(blocks, b)
		}
	})
	return blocks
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

func collectStmts(body *gotreesitter.Node, lang *gotreesitter.Language, src []byte, out map[int]vibekill.StmtInfo) {
	ts.Walk(body, func(n *gotreesitter.Node) bool {
		t := n.Type(lang)
		if !isTSStmt(t) {
			return true
		}
		line := int(n.StartPoint().Row) + 1
		if _, exists := out[line]; !exists {
			out[line] = vibekill.StmtInfo{
				HeadIdents: tsStmtHeadIdents(n, lang, src),
				KindWords:  tsStmtKinds(n, lang, src),
			}
		}
		return true
	})
}

func isTSStmt(t string) bool {
	switch t {
	case "if_statement", "for_statement", "for_in_statement", "while_statement", "do_statement",
		"switch_statement", "return_statement", "throw_statement", "lexical_declaration",
		"variable_declaration", "expression_statement":
		return true
	}
	return false
}

func tsStmtHeadIdents(n *gotreesitter.Node, lang *gotreesitter.Language, src []byte) []string {
	var idents []string
	add := func(c *gotreesitter.Node) {
		if c != nil {
			idents = append(idents, collectIdents(c, lang, src)...)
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

// isPassThrough reports whether a function body only calls another function
// with its own parameters in the same order.
func isPassThrough(body *gotreesitter.Node, stmts []*gotreesitter.Node, params []string, lang *gotreesitter.Language, src []byte) bool {
	if len(params) == 0 {
		return false
	}
	var call *gotreesitter.Node
	if body.Type(lang) != "statement_block" {
		if body.Type(lang) == "call_expression" {
			call = body
		}
	} else if len(stmts) == 1 {
		switch stmts[0].Type(lang) {
		case "return_statement":
			if c := stmts[0].NamedChild(0); c != nil && c.Type(lang) == "call_expression" {
				call = c
			}
		case "expression_statement":
			if c := stmts[0].NamedChild(0); c != nil && c.Type(lang) == "call_expression" {
				call = c
			}
		}
	}
	if call == nil {
		return false
	}
	argsNode := call.ChildByFieldName("arguments", lang)
	if argsNode == nil {
		return false
	}
	var args []*gotreesitter.Node
	for i := 0; i < argsNode.ChildCount(); i++ {
		c := argsNode.Child(i)
		if c.IsNamed() && c.Type(lang) != "comment" {
			args = append(args, c)
		}
	}
	if len(args) != len(params) {
		return false
	}
	for i, a := range args {
		if a.Type(lang) != "identifier" || a.Text(src) != params[i] {
			return false
		}
	}
	return true
}
