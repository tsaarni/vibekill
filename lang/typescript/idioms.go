package typescript

import (
	"strings"

	"github.com/odvcencio/gotreesitter"

	"github.com/tsaarni/vibekill"
	"github.com/tsaarni/vibekill/lang/internal/ts"
)

func collectIdioms(root *gotreesitter.Node, lang *gotreesitter.Language, filePath string, src []byte, f *vibekill.File) {
	// nolint: linter and typechecker suppression comments.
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
		case "catch_clause":
			if !f.Test {
				checkCatchClause(n, lang, filePath, src, f)
			}
		case "new_expression":
			if !f.Test {
				checkFailedTo(n, lang, filePath, src, f)
			}
		case "call_expression":
			if f.Test {
				checkSkipTest(n, lang, filePath, src, f)
			} else {
				checkEmptyPromiseCatch(n, lang, filePath, src, f)
			}
		}
		return true
	})
}

func isSuppressComment(text string) bool {
	trimmed := strings.TrimSpace(text)
	for _, prefix := range []string{
		"eslint-disable", "@ts-ignore", "@ts-expect-error", "@ts-nocheck", "biome-ignore",
	} {
		if strings.HasPrefix(trimmed, prefix) {
			return true
		}
	}
	return false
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
			if c := st.NamedChild(0); c != nil && c.Type(lang) == "call_expression" && isTSLoggerCall(c, lang, src) {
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

func isTSLoggerCall(call *gotreesitter.Node, lang *gotreesitter.Language, src []byte) bool {
	fn := call.ChildByFieldName("function", lang)
	if fn == nil || fn.Type(lang) != "member_expression" {
		return false
	}
	obj := fn.ChildByFieldName("object", lang)
	prop := fn.ChildByFieldName("property", lang)
	if obj == nil || prop == nil {
		return false
	}
	objName := obj.Text(src)
	if objName == "console" {
		switch prop.Text(src) {
		case "error", "warn", "log", "info", "debug":
			return true
		}
		return false
	}
	lower := strings.ToLower(objName)
	return lower == "log" || lower == "logger" || lower == "pino" || lower == "winston" ||
		strings.HasSuffix(objName, "Log") || strings.HasSuffix(objName, "Logger")
}

func checkFailedTo(expr *gotreesitter.Node, lang *gotreesitter.Language, filePath string, src []byte, f *vibekill.File) {
	ctor := expr.ChildByFieldName("constructor", lang)
	if ctor == nil || !strings.HasSuffix(ctor.Text(src), "Error") {
		return
	}
	argsNode := expr.ChildByFieldName("arguments", lang)
	if argsNode == nil {
		return
	}
	for i := 0; i < argsNode.ChildCount(); i++ {
		c := argsNode.Child(i)
		if !c.IsNamed() || c.Type(lang) == "comment" {
			continue
		}
		if t := c.Type(lang); t == "string" || t == "template_string" {
			if strings.HasPrefix(unquoteString(c.Text(src)), "failed to") {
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

func checkEmptyPromiseCatch(call *gotreesitter.Node, lang *gotreesitter.Language, filePath string, src []byte, f *vibekill.File) {
	fn := call.ChildByFieldName("function", lang)
	if fn == nil || fn.Type(lang) != "member_expression" {
		return
	}
	prop := fn.ChildByFieldName("property", lang)
	if prop == nil || prop.Text(src) != "catch" {
		return
	}
	argsNode := call.ChildByFieldName("arguments", lang)
	if argsNode == nil {
		return
	}
	for i := 0; i < argsNode.ChildCount(); i++ {
		c := argsNode.Child(i)
		if !c.IsNamed() || c.Type(lang) == "comment" {
			continue
		}
		if t := c.Type(lang); t == "arrow_function" || t == "function_expression" {
			if isEmptyCatchHandler(c.ChildByFieldName("body", lang), lang) {
				f.LangFindings = append(f.LangFindings, vibekill.LangFinding{
					Check: "empty-catch",
					Span:  ts.Span(filePath, call),
					Msg:   "catch handler swallows error without handling it",
				})
			}
		}
		return
	}
}

func isEmptyCatchHandler(body *gotreesitter.Node, lang *gotreesitter.Language) bool {
	if body == nil {
		return false
	}
	switch body.Type(lang) {
	case "statement_block":
		return len(blockStmts(body, lang)) == 0
	case "null", "undefined":
		return true
	}
	return false
}

func checkSkipTest(call *gotreesitter.Node, lang *gotreesitter.Language, filePath string, src []byte, f *vibekill.File) {
	fn := call.ChildByFieldName("function", lang)
	if fn == nil {
		return
	}
	switch fn.Type(lang) {
	case "identifier":
		switch fn.Text(src) {
		case "xit", "xtest", "xdescribe":
			f.LangFindings = append(f.LangFindings, vibekill.LangFinding{
				Check: "skip-test",
				Span:  ts.Span(filePath, call),
				Msg:   "test is skipped",
			})
		}
	case "member_expression":
		obj := fn.ChildByFieldName("object", lang)
		prop := fn.ChildByFieldName("property", lang)
		if obj == nil || prop == nil {
			return
		}
		switch obj.Text(src) {
		case "it", "test", "describe":
			if prop.Text(src) == "skip" || prop.Text(src) == "todo" {
				f.LangFindings = append(f.LangFindings, vibekill.LangFinding{
					Check: "skip-test",
					Span:  ts.Span(filePath, call),
					Msg:   "test is skipped",
				})
			}
		}
	}
}
