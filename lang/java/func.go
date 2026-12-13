package java

import (
	"strings"

	"github.com/odvcencio/gotreesitter"

	"github.com/tsaarni/vibekill"
	"github.com/tsaarni/vibekill/lang/internal/ts"
)

var javaGrammar = &ts.Grammar{
	Lang:         javaLang,
	CommentTypes: ts.Set("line_comment", "block_comment"),
	LabelTypes:   ts.Set("switch_label"),
	BlockTypes:   ts.Set("block", "switch_block_statement_group", "switch_rule"),
	BranchTypes: ts.Set("if_statement", "for_statement", "enhanced_for_statement", "while_statement",
		"do_statement", "catch_clause", "ternary_expression", "switch_block_statement_group", "switch_rule"),
	CaseTypes: ts.Set("switch_block_statement_group", "switch_rule"),
	BoolOps:   ts.Set("&&", "||"),
	SkipBranch: func(n *gotreesitter.Node, lang *gotreesitter.Language, src []byte) bool {
		return (&parser{lang: lang, src: src}).isDefaultSwitchBranch(n)
	},
	IdentTypes:  ts.Set("identifier", "type_identifier", "true", "false", "null_literal"),
	OpaqueTypes: ts.Set("lambda_expression", "class_body"),
	EmptyTypes:  ts.Set("null_literal"),
	StmtTypes: ts.Set("if_statement", "for_statement", "enhanced_for_statement", "while_statement",
		"do_statement", "switch_expression", "return_statement", "throw_statement",
		"local_variable_declaration", "expression_statement"),
	Walk: func(n *gotreesitter.Node, lang *gotreesitter.Language, src []byte, sc *ts.Scope, visit func(*gotreesitter.Node, *ts.Scope)) {
		(&parser{lang: lang, src: src}).walkScoped(n, sc, visit)
	},
}

// extractMethod normalizes a Java method declaration into a vibekill.Func.
func (p *parser) extractMethod(d *gotreesitter.Node, typeName string, typeExported, isInterface bool) *vibekill.Func {
	nameNode := d.ChildByFieldName("name", p.lang)
	name := nameNode.Text(p.src)
	declName := typeName + "." + name

	isPrivate := p.hasModifier(d, "private")
	isPublic := p.hasModifier(d, "public") || (isInterface && !isPrivate)
	exported := p.public && typeExported && isPublic

	span := ts.Span(p.path, d)
	body := d.ChildByFieldName("body", p.lang)
	sigSpan := span
	if body != nil {
		sigSpan.End = ts.Span(p.path, body).Start
	}

	params, types := p.paramsOf(d.ChildByFieldName("parameters", p.lang))

	fn := &vibekill.Func{
		Name:            name,
		DeclName:        declName,
		Receiver:        typeName,
		Span:            span,
		NameSpan:        ts.Span(p.path, nameNode),
		SigSpan:         sigSpan,
		Doc:             p.docFor(d),
		Exported:        exported,
		Private:         isPrivate && !p.f.Test,
		SkipExportedDoc: p.hasAnnotation(d, "Override"),
		HasBody:         body != nil,
		IsMethod:        true,
		IsStatic:        p.hasModifier(d, "static"),
		Lines:           span.End.Line - span.Start.Line + 1,
		Complexity:      1,
		Params:          params,
		ParamTypes:      types,
		DeclIdents:      p.methodSigIdents(d, name, typeName),
		CodeLines:       map[int]bool{},
		StmtsByLine:     map[int]vibekill.StmtInfo{},
	}
	if body == nil {
		return fn
	}

	stmts := javaGrammar.BlockStmts(body)
	fn.StmtCount = len(stmts)
	fn.Complexity = javaGrammar.Complexity(body, p.src)
	fn.OwnComplexity = javaGrammar.OwnComplexity(body, p.src)
	fn.Tokens = ts.Tokens(d.ChildByFieldName("parameters", p.lang), body, p.lang, p.src, params)

	fn.Comments = ts.BodyComments(p.f.Comments, ts.Span(p.path, body))
	ts.MarkCodeLines(stmts, p.lang, javaGrammar.IsComment, fn.CodeLines)

	sc := &ts.Scope{}
	for _, param := range params {
		sc.Add(param)
	}

	key := func(n *gotreesitter.Node, sc *ts.Scope) string {
		return p.callNodeKey(n, typeName, sc)
	}
	fn.Calls = javaGrammar.Calls(body, p.path, p.src, sc, key)
	fn.Blocks = javaGrammar.Blocks(body, p.path, p.src, sc, key)
	javaGrammar.StmtInfos(body, fn.StmtsByLine, func(n *gotreesitter.Node) vibekill.StmtInfo {
		return vibekill.StmtInfo{HeadIdents: p.javaStmtHeadIdents(n), KindWords: p.javaStmtKinds(n)}
	})
	fn.PassThrough = p.isPassThrough(stmts, params)

	return fn
}

func (p *parser) paramsOf(params *gotreesitter.Node) (names, types []string) {
	if params == nil {
		return nil, nil
	}
	for i := 0; i < params.ChildCount(); i++ {
		c := params.Child(i)
		var name *gotreesitter.Node
		switch c.Type(p.lang) {
		case "formal_parameter":
			name = c.ChildByFieldName("name", p.lang)
		case "spread_parameter":
			if vd := ts.FindChild(c, p.lang, "variable_declarator"); vd != nil {
				name = vd.ChildByFieldName("name", p.lang)
			}
		}
		if name == nil {
			continue
		}
		typ := ""
		if t := c.ChildByFieldName("type", p.lang); t != nil {
			typ = t.Text(p.src)
		}
		names, types = append(names, name.Text(p.src)), append(types, typ)
	}
	return names, types
}

func (p *parser) methodSigIdents(d *gotreesitter.Node, name, typeName string) []string {
	var idents []string
	if typeName != "" {
		idents = append(idents, typeName)
	}
	if name != "" {
		idents = append(idents, name)
	}
	for _, field := range []string{"type_parameters", "type", "parameters"} {
		if n := d.ChildByFieldName(field, p.lang); n != nil {
			idents = append(idents, javaGrammar.Idents(n, p.src)...)
		}
	}
	return idents
}

func (p *parser) isDefaultSwitchBranch(branch *gotreesitter.Node) bool {
	for i := 0; i < branch.ChildCount(); i++ {
		c := branch.Child(i)
		if c.Type(p.lang) == "switch_label" {
			return strings.TrimSpace(c.Text(p.src)) == "default"
		}
	}
	return false
}

// walkScoped traverses n with lexical scope tracking, visiting initializer
// expressions before binding declared identifiers.
func (p *parser) walkScoped(n *gotreesitter.Node, sc *ts.Scope, fn func(*gotreesitter.Node, *ts.Scope)) {
	if n == nil {
		return
	}
	switch n.Type(p.lang) {
	case "block", "if_statement", "for_statement", "switch_block_statement_group", "switch_rule":
		sc = sc.Push()
	case "enhanced_for_statement":
		sc = sc.Push()
		if name := n.ChildByFieldName("name", p.lang); name != nil {
			sc.Add(name.Text(p.src))
		}
	case "try_with_resources_statement":
		sc = sc.Push()
		if res := n.ChildByFieldName("resources", p.lang); res != nil {
			ts.Walk(res, func(c *gotreesitter.Node) bool {
				if c.Type(p.lang) == "resource" {
					if name := c.ChildByFieldName("name", p.lang); name != nil {
						sc.Add(name.Text(p.src))
					}
				}
				return true
			})
		}
	case "catch_clause":
		sc = sc.Push()
		if param := ts.FindChild(n, p.lang, "catch_formal_parameter"); param != nil {
			if name := param.ChildByFieldName("name", p.lang); name != nil {
				sc.Add(name.Text(p.src))
			}
		}
	case "lambda_expression":
		sc = sc.Push()
		p.addLambdaParams(n.ChildByFieldName("parameters", p.lang), sc)
	case "variable_declarator":
		fn(n, sc)
		p.walkScoped(n.ChildByFieldName("value", p.lang), sc, fn)
		if name := n.ChildByFieldName("name", p.lang); name != nil {
			sc.Add(name.Text(p.src))
		}
		return
	}
	fn(n, sc)
	for i := 0; i < n.ChildCount(); i++ {
		p.walkScoped(n.Child(i), sc, fn)
	}
}

func (p *parser) addLambdaParams(params *gotreesitter.Node, sc *ts.Scope) {
	if params == nil {
		return
	}
	switch params.Type(p.lang) {
	case "identifier":
		sc.Add(params.Text(p.src))
	case "inferred_parameters":
		for i := 0; i < params.ChildCount(); i++ {
			c := params.Child(i)
			if c.Type(p.lang) == "identifier" {
				sc.Add(c.Text(p.src))
			}
		}
	case "formal_parameters":
		names, _ := p.paramsOf(params)
		for _, name := range names {
			sc.Add(name)
		}
	}
}

func (p *parser) callNodeKey(n *gotreesitter.Node, typeName string, sc *ts.Scope) string {
	switch n.Type(p.lang) {
	case "method_invocation":
		return p.calleeKey(n, typeName, sc)
	case "object_creation_expression":
		return p.newExprKey(n)
	case "method_reference":
		return p.methodRefKey(n, sc)
	}
	return ""
}

func (p *parser) newExprKey(expr *gotreesitter.Node) string {
	typ := expr.ChildByFieldName("type", p.lang)
	if typ == nil {
		return ""
	}
	name := typ.Text(p.src)
	if i := strings.Index(name, "<"); i >= 0 {
		name = name[:i]
	}
	if javaBuiltins[name] {
		return ""
	}
	if fqn, ok := p.imports.types[name]; ok {
		return fqn + ".new"
	}
	return ""
}

func (p *parser) resolveTypeMember(objName, member string, sc *ts.Scope) string {
	if i := strings.Index(objName, "<"); i >= 0 {
		objName = objName[:i]
	}
	if javaBuiltins[objName] {
		return ""
	}
	if !sc.Has(objName) {
		if fqn, ok := p.imports.types[objName]; ok {
			return fqn + "." + member
		}
		if isUpperIdent(objName) {
			return p.f.ModulePath + "." + objName + "." + member
		}
	}
	return "." + member
}

func (p *parser) methodRefKey(ref *gotreesitter.Node, sc *ts.Scope) string {
	var left, right *gotreesitter.Node
	seenColon := false
	for i := 0; i < ref.ChildCount(); i++ {
		c := ref.Child(i)
		if !c.IsNamed() && c.Text(p.src) == "::" {
			seenColon = true
			continue
		}
		if !seenColon && c.IsNamed() && left == nil {
			left = c
		} else if seenColon && (c.IsNamed() || c.Text(p.src) == "new") {
			right = c
			break
		}
	}
	if left == nil || right == nil {
		return ""
	}
	return p.resolveTypeMember(left.Text(p.src), right.Text(p.src), sc)
}

func isUpperIdent(s string) bool {
	return len(s) > 0 && s[0] >= 'A' && s[0] <= 'Z' && !strings.Contains(s, ".")
}

func (p *parser) calleeKey(call *gotreesitter.Node, typeName string, sc *ts.Scope) string {
	nameNode := call.ChildByFieldName("name", p.lang)
	if nameNode == nil {
		return ""
	}
	name := nameNode.Text(p.src)
	obj := call.ChildByFieldName("object", p.lang)
	if obj == nil {
		if sc.Has(name) {
			return ""
		}
		if fqn, ok := p.imports.staticMembers[name]; ok {
			return fqn
		}
		return p.f.ModulePath + "." + typeName + "." + name
	}
	if obj.Type(p.lang) == "identifier" {
		return p.resolveTypeMember(obj.Text(p.src), name, sc)
	}
	return "." + name
}

var javaBuiltins = map[string]bool{
	"Boolean": true, "Byte": true, "Character": true, "Class": true, "Double": true,
	"Enum": true, "Exception": true, "Float": true, "Integer": true, "Long": true,
	"Math": true, "Number": true, "Object": true, "Objects": true, "Runtime": true,
	"Short": true, "String": true, "StringBuffer": true, "StringBuilder": true,
	"System": true, "Thread": true, "Throwable": true,
}

func (p *parser) javaStmtHeadIdents(n *gotreesitter.Node) []string {
	var idents []string
	add := func(c *gotreesitter.Node) {
		if c != nil {
			idents = append(idents, javaGrammar.Idents(c, p.src)...)
		}
	}
	switch n.Type(p.lang) {
	case "if_statement", "while_statement", "switch_expression":
		add(n.ChildByFieldName("condition", p.lang))
	case "for_statement":
		add(n.ChildByFieldName("init", p.lang))
		add(n.ChildByFieldName("condition", p.lang))
		add(n.ChildByFieldName("update", p.lang))
	case "enhanced_for_statement":
		add(n.ChildByFieldName("name", p.lang))
		add(n.ChildByFieldName("value", p.lang))
	default:
		add(n)
	}
	return idents
}

func (p *parser) javaStmtKinds(n *gotreesitter.Node) []string {
	switch n.Type(p.lang) {
	case "return_statement":
		return []string{"return"}
	case "throw_statement":
		return []string{"throw"}
	case "for_statement", "enhanced_for_statement", "while_statement", "do_statement":
		return []string{"loop"}
	case "if_statement":
		return []string{"if"}
	case "local_variable_declaration":
		kinds := []string{"assign"}
		ts.Walk(n, func(c *gotreesitter.Node) bool {
			if c.Type(p.lang) == "method_invocation" {
				kinds = append(kinds, "call")
				return false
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
			if strings.Contains(inner.Text(p.src), "--") {
				return []string{"dec"}
			}
			return []string{"inc"}
		case "method_invocation":
			return []string{"call"}
		}
	}
	return nil
}

// isPassThrough reports whether a method body only calls another method with
// its own parameters in the same order.
func (p *parser) isPassThrough(stmts []*gotreesitter.Node, params []string) bool {
	if len(stmts) != 1 {
		return false
	}
	var call *gotreesitter.Node
	switch stmts[0].Type(p.lang) {
	case "return_statement", "expression_statement":
		if c := stmts[0].NamedChild(0); c != nil && c.Type(p.lang) == "method_invocation" {
			call = c
		}
	}
	return javaGrammar.PassesParams(call, params, p.src)
}
