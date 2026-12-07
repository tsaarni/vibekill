package java

import (
	"strings"

	"github.com/odvcencio/gotreesitter"

	"github.com/tsaarni/vibekill"
	"github.com/tsaarni/vibekill/lang/internal/ts"
)

func collectIdioms(root *gotreesitter.Node, lang *gotreesitter.Language, filePath string, src []byte, f *vibekill.File) {
	// nolint: linter suppression comments.
	for _, cg := range f.Comments {
		for _, c := range cg.List {
			if isSuppressComment(c.Text) {
				f.LangFindings = append(f.LangFindings, vibekill.LangFinding{
					Check: "nolint",
					Span:  c.Span,
					Msg:   "linter is silenced: " + c.Raw,
				})
			}
		}
	}

	ts.Walk(root, func(n *gotreesitter.Node) bool {
		switch n.Type(lang) {
		case "annotation", "marker_annotation":
			checkAnnotation(n, lang, filePath, src, f)
		case "catch_clause":
			if !f.Test {
				checkCatchClause(n, lang, filePath, src, f)
			}
		case "object_creation_expression":
			if !f.Test {
				checkFailedTo(n, lang, filePath, src, f)
			}
		}
		return true
	})
}

func isSuppressComment(text string) bool {
	lower := strings.ToLower(strings.TrimSpace(text))
	for _, prefix := range []string{
		"checkstyle:off", "nopmd", "nosonar", "noinspection",
	} {
		if strings.HasPrefix(lower, prefix) {
			return true
		}
	}
	return false
}

func checkAnnotation(anno *gotreesitter.Node, lang *gotreesitter.Language, filePath string, src []byte, f *vibekill.File) {
	nameNode := anno.ChildByFieldName("name", lang)
	if nameNode == nil {
		return
	}
	name := annotationSimpleName(nameNode.Text(src))
	if name == "SuppressWarnings" {
		f.LangFindings = append(f.LangFindings, vibekill.LangFinding{
			Check: "nolint",
			Span:  ts.Span(filePath, anno),
			Msg:   "linter is silenced: " + anno.Text(src),
		})
		return
	}
	if !f.Test {
		return
	}
	switch name {
	case "Disabled", "Ignore":
		f.LangFindings = append(f.LangFindings, vibekill.LangFinding{
			Check: "skip-test",
			Span:  ts.Span(filePath, anno),
			Msg:   "test is skipped",
		})
	case "Test":
		if hasDisabledTestArg(anno, lang, src) {
			f.LangFindings = append(f.LangFindings, vibekill.LangFinding{
				Check: "skip-test",
				Span:  ts.Span(filePath, anno),
				Msg:   "test is skipped",
			})
		}
	}
}

func hasDisabledTestArg(anno *gotreesitter.Node, lang *gotreesitter.Language, src []byte) bool {
	args := anno.ChildByFieldName("arguments", lang)
	if args == nil {
		return false
	}
	found := false
	ts.Walk(args, func(n *gotreesitter.Node) bool {
		if n.Type(lang) == "element_value_pair" {
			k := n.ChildByFieldName("key", lang)
			v := n.ChildByFieldName("value", lang)
			if k != nil && v != nil && k.Text(src) == "enabled" && v.Text(src) == "false" {
				found = true
				return false
			}
		}
		return true
	})
	return found
}

func checkCatchClause(clause *gotreesitter.Node, lang *gotreesitter.Language, filePath string, src []byte, f *vibekill.File) {
	body := clause.ChildByFieldName("body", lang)
	if body == nil {
		return
	}
	stmts := blockStmts(body, lang)
	if len(stmts) == 0 {
		f.LangFindings = append(f.LangFindings, vibekill.LangFinding{
			Check: "empty-catch",
			Span:  ts.Span(filePath, clause),
			Msg:   "catch block swallows error without handling it",
		})
		return
	}
	logged, rethrown := false, false
	for _, st := range stmts {
		switch st.Type(lang) {
		case "expression_statement":
			if c := st.NamedChild(0); c != nil && c.Type(lang) == "method_invocation" && isJavaLoggerCall(c, lang, src) {
				logged = true
			}
		case "throw_statement":
			rethrown = true
		}
	}
	if logged && rethrown {
		f.LangFindings = append(f.LangFindings, vibekill.LangFinding{
			Check: "log-and-return",
			Span:  ts.Span(filePath, clause),
			Msg:   "error is both logged and rethrown",
		})
	}
}

func isJavaLoggerCall(call *gotreesitter.Node, lang *gotreesitter.Language, src []byte) bool {
	nameNode := call.ChildByFieldName("name", lang)
	obj := call.ChildByFieldName("object", lang)
	if nameNode == nil || obj == nil {
		return false
	}
	method := nameNode.Text(src)
	if method == "printStackTrace" {
		return true
	}
	objText := obj.Text(src)
	if objText == "System.err" || objText == "System.out" {
		return strings.HasPrefix(method, "print")
	}
	if i := strings.LastIndex(objText, "."); i >= 0 {
		objText = objText[i+1:]
	}
	lower := strings.ToLower(objText)
	return lower == "log" || lower == "logger" ||
		strings.HasSuffix(objText, "Log") || strings.HasSuffix(objText, "Logger") ||
		strings.HasSuffix(objText, "_LOG") || strings.HasSuffix(objText, "_LOGGER")
}

func checkFailedTo(expr *gotreesitter.Node, lang *gotreesitter.Language, filePath string, src []byte, f *vibekill.File) {
	typ := expr.ChildByFieldName("type", lang)
	if typ == nil {
		return
	}
	typeName := typ.Text(src)
	if i := strings.Index(typeName, "<"); i >= 0 {
		typeName = typeName[:i]
	}
	if !strings.HasSuffix(typeName, "Exception") && !strings.HasSuffix(typeName, "Error") {
		return
	}
	argsNode := expr.ChildByFieldName("arguments", lang)
	if argsNode == nil {
		return
	}
	for i := 0; i < argsNode.ChildCount(); i++ {
		c := argsNode.Child(i)
		if !c.IsNamed() || isCommentNode(c.Type(lang)) {
			continue
		}
		first := c
		for first != nil && first.Type(lang) == "binary_expression" {
			op := first.ChildByFieldName("operator", lang)
			if op == nil || op.Text(src) != "+" {
				break
			}
			first = first.ChildByFieldName("left", lang)
		}
		if first != nil && first.Type(lang) == "string_literal" {
			if strings.HasPrefix(unquoteJavaString(first.Text(src)), "failed to") {
				f.LangFindings = append(f.LangFindings, vibekill.LangFinding{
					Check: "failed-to",
					Span:  ts.Span(filePath, expr),
					Msg:   `error message starts with "failed to"`,
				})
			}
		}
		return
	}
}

func unquoteJavaString(s string) string {
	if strings.HasPrefix(s, `"""`) && strings.HasSuffix(s, `"""`) && len(s) >= 6 {
		return strings.TrimSpace(s[3 : len(s)-3])
	}
	if len(s) >= 2 && s[0] == '"' && s[len(s)-1] == '"' {
		return s[1 : len(s)-1]
	}
	return s
}
