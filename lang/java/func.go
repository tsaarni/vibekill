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
	BoolOps:     ts.Set("&&", "||"),
	SkipBranch:  isDefaultSwitchBranch,
	IdentTypes:  ts.Set("identifier", "type_identifier", "true", "false", "null_literal"),
	OpaqueTypes: ts.Set("lambda_expression", "class_body"),
	StmtTypes: ts.Set("if_statement", "for_statement", "enhanced_for_statement", "while_statement",
		"do_statement", "switch_expression", "return_statement", "throw_statement",
		"local_variable_declaration", "expression_statement"),
	Walk: walkScoped,
}

// extractMethod normalizes a Java method declaration into a vibekill.Func.
func extractMethod(d *gotreesitter.Node, typeName string, typeExported, isInterface bool, lang *gotreesitter.Language, filePath string, src []byte, f *vibekill.File, imports *importIndex, doc *vibekill.CommentGroup) *vibekill.Func {
	nameNode := d.ChildByFieldName("name", lang)
	name := nameNode.Text(src)
	declName := typeName + "." + name

	isPrivate := hasModifier(d, lang, src, "private")
	isPublic := hasModifier(d, lang, src, "public") || (isInterface && !isPrivate)
	exported := !f.Test && typeExported && isPublic

	span := ts.Span(filePath, d)
	body := d.ChildByFieldName("body", lang)
	sigSpan := span
	if body != nil {
		sigSpan.End = ts.Span(filePath, body).Start
	}

	params := paramNames(d.ChildByFieldName("parameters", lang), lang, src)

	fn := &vibekill.Func{
		Name:            name,
		DeclName:        declName,
		Receiver:        typeName,
		Span:            span,
		NameSpan:        ts.Span(filePath, nameNode),
		SigSpan:         sigSpan,
		Doc:             doc,
		Exported:        exported,
		Private:         isPrivate && !f.Test,
		SkipExportedDoc: hasAnnotation(d, lang, src, "Override"),
		HasBody:         body != nil,
		IsMethod:        true,
		IsStatic:        hasModifier(d, lang, src, "static"),
		Lines:           span.End.Line - span.Start.Line + 1,
		Complexity:      1,
		Params:          params,
		DeclIdents:      methodSigIdents(d, name, typeName, lang, src),
		CodeLines:       map[int]bool{},
		StmtsByLine:     map[int]vibekill.StmtInfo{},
	}
	if body == nil {
		return fn
	}

	stmts := javaGrammar.BlockStmts(body)
	fn.StmtCount = len(stmts)
	fn.Complexity = javaGrammar.Complexity(body, src)
	fn.Tokens = ts.Tokens(d.ChildByFieldName("parameters", lang), body, lang, src, params)

	fn.Comments = ts.BodyComments(f.Comments, ts.Span(filePath, body))
	ts.MarkCodeLines(stmts, lang, javaGrammar.IsComment, fn.CodeLines)

	sc := &ts.Scope{}
	for _, p := range params {
		sc.Add(p)
	}

	key := func(n *gotreesitter.Node, sc *ts.Scope) string {
		return callNodeKey(n, lang, src, f.ModulePath, typeName, imports, sc)
	}
	fn.Calls = javaGrammar.Calls(body, filePath, src, sc, key)
	fn.Blocks = javaGrammar.Blocks(body, filePath, src, sc, key)
	javaGrammar.StmtInfos(body, fn.StmtsByLine, func(n *gotreesitter.Node) vibekill.StmtInfo {
		return vibekill.StmtInfo{HeadIdents: javaStmtHeadIdents(n, lang, src), KindWords: javaStmtKinds(n, lang, src)}
	})
	fn.PassThrough = isPassThrough(stmts, params, lang, src)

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
		case "formal_parameter":
			if n := c.ChildByFieldName("name", lang); n != nil {
				names = append(names, n.Text(src))
			}
		case "spread_parameter":
			if vd := ts.FindChild(c, lang, "variable_declarator"); vd != nil {
				if n := vd.ChildByFieldName("name", lang); n != nil {
					names = append(names, n.Text(src))
				}
			}
		}
	}
	return names
}

func methodSigIdents(d *gotreesitter.Node, name, typeName string, lang *gotreesitter.Language, src []byte) []string {
	var idents []string
	if typeName != "" {
		idents = append(idents, typeName)
	}
	if name != "" {
		idents = append(idents, name)
	}
	for _, field := range []string{"type_parameters", "type", "parameters"} {
		if n := d.ChildByFieldName(field, lang); n != nil {
			idents = append(idents, javaGrammar.Idents(n, src)...)
		}
	}
	return idents
}

func isDefaultSwitchBranch(branch *gotreesitter.Node, lang *gotreesitter.Language, src []byte) bool {
	for i := 0; i < branch.ChildCount(); i++ {
		c := branch.Child(i)
		if c.Type(lang) == "switch_label" {
			return strings.TrimSpace(c.Text(src)) == "default"
		}
	}
	return false
}

// walkScoped traverses n with lexical scope tracking, visiting initializer
// expressions before binding declared identifiers.
func walkScoped(n *gotreesitter.Node, lang *gotreesitter.Language, src []byte, sc *ts.Scope, fn func(*gotreesitter.Node, *ts.Scope)) {
	if n == nil {
		return
	}
	switch n.Type(lang) {
	case "block", "if_statement", "for_statement", "switch_block_statement_group", "switch_rule":
		sc = sc.Push()
	case "enhanced_for_statement":
		sc = sc.Push()
		if name := n.ChildByFieldName("name", lang); name != nil {
			sc.Add(name.Text(src))
		}
	case "try_with_resources_statement":
		sc = sc.Push()
		if res := n.ChildByFieldName("resources", lang); res != nil {
			ts.Walk(res, func(c *gotreesitter.Node) bool {
				if c.Type(lang) == "resource" {
					if name := c.ChildByFieldName("name", lang); name != nil {
						sc.Add(name.Text(src))
					}
				}
				return true
			})
		}
	case "catch_clause":
		sc = sc.Push()
		if p := ts.FindChild(n, lang, "catch_formal_parameter"); p != nil {
			if name := p.ChildByFieldName("name", lang); name != nil {
				sc.Add(name.Text(src))
			}
		}
	case "lambda_expression":
		sc = sc.Push()
		addLambdaParams(n.ChildByFieldName("parameters", lang), lang, src, sc)
	case "variable_declarator":
		fn(n, sc)
		walkScoped(n.ChildByFieldName("value", lang), lang, src, sc, fn)
		if name := n.ChildByFieldName("name", lang); name != nil {
			sc.Add(name.Text(src))
		}
		return
	}
	fn(n, sc)
	for i := 0; i < n.ChildCount(); i++ {
		walkScoped(n.Child(i), lang, src, sc, fn)
	}
}

func addLambdaParams(params *gotreesitter.Node, lang *gotreesitter.Language, src []byte, sc *ts.Scope) {
	if params == nil {
		return
	}
	switch params.Type(lang) {
	case "identifier":
		sc.Add(params.Text(src))
	case "inferred_parameters":
		for i := 0; i < params.ChildCount(); i++ {
			c := params.Child(i)
			if c.Type(lang) == "identifier" {
				sc.Add(c.Text(src))
			}
		}
	case "formal_parameters":
		for _, p := range paramNames(params, lang, src) {
			sc.Add(p)
		}
	}
}

func callNodeKey(n *gotreesitter.Node, lang *gotreesitter.Language, src []byte, mod, typeName string, imports *importIndex, sc *ts.Scope) string {
	switch n.Type(lang) {
	case "method_invocation":
		return calleeKey(n, lang, src, mod, typeName, imports, sc)
	case "object_creation_expression":
		return newExprKey(n, lang, src, imports)
	case "method_reference":
		return methodRefKey(n, lang, src, mod, imports, sc)
	}
	return ""
}

func newExprKey(expr *gotreesitter.Node, lang *gotreesitter.Language, src []byte, imports *importIndex) string {
	typ := expr.ChildByFieldName("type", lang)
	if typ == nil {
		return ""
	}
	name := typ.Text(src)
	if i := strings.Index(name, "<"); i >= 0 {
		name = name[:i]
	}
	if javaBuiltins[name] {
		return ""
	}
	if fqn, ok := imports.types[name]; ok {
		return fqn + ".new"
	}
	return ""
}

func resolveTypeMember(objName, member, mod string, imports *importIndex, sc *ts.Scope) string {
	if i := strings.Index(objName, "<"); i >= 0 {
		objName = objName[:i]
	}
	if javaBuiltins[objName] {
		return ""
	}
	if !sc.Has(objName) {
		if fqn, ok := imports.types[objName]; ok {
			return fqn + "." + member
		}
		if isUpperIdent(objName) {
			return mod + "." + objName + "." + member
		}
	}
	return "." + member
}

func methodRefKey(ref *gotreesitter.Node, lang *gotreesitter.Language, src []byte, mod string, imports *importIndex, sc *ts.Scope) string {
	var left, right *gotreesitter.Node
	seenColon := false
	for i := 0; i < ref.ChildCount(); i++ {
		c := ref.Child(i)
		if !c.IsNamed() && c.Text(src) == "::" {
			seenColon = true
			continue
		}
		if !seenColon && c.IsNamed() && left == nil {
			left = c
		} else if seenColon && (c.IsNamed() || c.Text(src) == "new") {
			right = c
			break
		}
	}
	if left == nil || right == nil {
		return ""
	}
	return resolveTypeMember(left.Text(src), right.Text(src), mod, imports, sc)
}

func isUpperIdent(s string) bool {
	return len(s) > 0 && s[0] >= 'A' && s[0] <= 'Z' && !strings.Contains(s, ".")
}

func calleeKey(call *gotreesitter.Node, lang *gotreesitter.Language, src []byte, mod, typeName string, imports *importIndex, sc *ts.Scope) string {
	nameNode := call.ChildByFieldName("name", lang)
	if nameNode == nil {
		return ""
	}
	name := nameNode.Text(src)
	obj := call.ChildByFieldName("object", lang)
	if obj == nil {
		if sc.Has(name) {
			return ""
		}
		if fqn, ok := imports.staticMembers[name]; ok {
			return fqn
		}
		return mod + "." + typeName + "." + name
	}
	if obj.Type(lang) == "identifier" {
		return resolveTypeMember(obj.Text(src), name, mod, imports, sc)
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

func javaStmtHeadIdents(n *gotreesitter.Node, lang *gotreesitter.Language, src []byte) []string {
	var idents []string
	add := func(c *gotreesitter.Node) {
		if c != nil {
			idents = append(idents, javaGrammar.Idents(c, src)...)
		}
	}
	switch n.Type(lang) {
	case "if_statement", "while_statement", "switch_expression":
		add(n.ChildByFieldName("condition", lang))
	case "for_statement":
		add(n.ChildByFieldName("init", lang))
		add(n.ChildByFieldName("condition", lang))
		add(n.ChildByFieldName("update", lang))
	case "enhanced_for_statement":
		add(n.ChildByFieldName("name", lang))
		add(n.ChildByFieldName("value", lang))
	default:
		add(n)
	}
	return idents
}

func javaStmtKinds(n *gotreesitter.Node, lang *gotreesitter.Language, src []byte) []string {
	switch n.Type(lang) {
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
			if c.Type(lang) == "method_invocation" {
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
		switch inner.Type(lang) {
		case "assignment_expression":
			return []string{"assign"}
		case "update_expression":
			if strings.Contains(inner.Text(src), "--") {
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
func isPassThrough(stmts []*gotreesitter.Node, params []string, lang *gotreesitter.Language, src []byte) bool {
	if len(stmts) != 1 {
		return false
	}
	var call *gotreesitter.Node
	switch stmts[0].Type(lang) {
	case "return_statement", "expression_statement":
		if c := stmts[0].NamedChild(0); c != nil && c.Type(lang) == "method_invocation" {
			call = c
		}
	}
	return javaGrammar.PassesParams(call, params, src)
}
