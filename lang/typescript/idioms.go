package typescript

import (
	"strings"

	"github.com/odvcencio/gotreesitter"

	"github.com/tsaarni/vibekill"
	"github.com/tsaarni/vibekill/lang/internal/ts"
)

func (p *parser) collectIdioms(root *gotreesitter.Node) {
	ts.Silenced(p.f, func(c vibekill.Comment) bool { return isSuppressComment(c.Text) })

	ts.Walk(root, func(n *gotreesitter.Node) bool {
		switch n.Type(p.lang) {
		case "catch_clause":
			if !p.f.Test {
				p.g.CatchClause(n, p.path, p.f, func(c *gotreesitter.Node) bool {
					return c.Type(p.lang) == "call_expression" && p.isTSLoggerCall(c)
				})
			}
		case "new_expression":
			if !p.f.Test {
				p.checkFailedTo(n)
			}
		case "call_expression":
			if p.f.Test {
				p.checkSkipTest(n)
			} else {
				p.checkEmptyPromiseCatch(n)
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

func (p *parser) isTSLoggerCall(call *gotreesitter.Node) bool {
	fn := call.ChildByFieldName("function", p.lang)
	if fn == nil || fn.Type(p.lang) != "member_expression" {
		return false
	}
	obj := fn.ChildByFieldName("object", p.lang)
	prop := fn.ChildByFieldName("property", p.lang)
	if obj == nil || prop == nil {
		return false
	}
	objName := obj.Text(p.src)
	if objName == "console" {
		switch prop.Text(p.src) {
		case "error", "warn", "log", "info", "debug":
			return true
		}
		return false
	}
	lower := strings.ToLower(objName)
	return lower == "log" || lower == "logger" || lower == "pino" || lower == "winston" ||
		strings.HasSuffix(objName, "Log") || strings.HasSuffix(objName, "Logger")
}

func (p *parser) checkFailedTo(expr *gotreesitter.Node) {
	ctor := expr.ChildByFieldName("constructor", p.lang)
	if ctor == nil || !strings.HasSuffix(ctor.Text(p.src), "Error") {
		return
	}
	argsNode := expr.ChildByFieldName("arguments", p.lang)
	if argsNode == nil {
		return
	}
	for i := 0; i < argsNode.ChildCount(); i++ {
		c := argsNode.Child(i)
		if !c.IsNamed() || c.Type(p.lang) == "comment" {
			continue
		}
		if t := c.Type(p.lang); t == "string" || t == "template_string" {
			if strings.HasPrefix(unquoteString(c.Text(p.src)), "failed to") {
				p.f.LangFindings = append(p.f.LangFindings, vibekill.LangFinding{
					Check: "failed-to",
					Span:  ts.Span(p.path, expr),
					Msg:   `error message starts with "failed to": say only what was being done, such as "open config"`,
				})
			}
		}
		return
	}
}

func (p *parser) checkEmptyPromiseCatch(call *gotreesitter.Node) {
	fn := call.ChildByFieldName("function", p.lang)
	if fn == nil || fn.Type(p.lang) != "member_expression" {
		return
	}
	prop := fn.ChildByFieldName("property", p.lang)
	if prop == nil || prop.Text(p.src) != "catch" {
		return
	}
	argsNode := call.ChildByFieldName("arguments", p.lang)
	if argsNode == nil {
		return
	}
	for i := 0; i < argsNode.ChildCount(); i++ {
		c := argsNode.Child(i)
		if !c.IsNamed() || c.Type(p.lang) == "comment" {
			continue
		}
		if t := c.Type(p.lang); t == "arrow_function" || t == "function_expression" {
			if p.isEmptyCatchHandler(c.ChildByFieldName("body", p.lang)) {
				p.f.LangFindings = append(p.f.LangFindings, vibekill.LangFinding{
					Check: "empty-catch",
					Span:  ts.Span(p.path, call),
					Msg:   "catch handler swallows error without handling it: handle it or rethrow it",
				})
			}
		}
		return
	}
}

func (p *parser) isEmptyCatchHandler(body *gotreesitter.Node) bool {
	if body == nil {
		return false
	}
	switch body.Type(p.lang) {
	case "statement_block":
		return len(p.g.BlockStmts(body)) == 0
	case "null", "undefined":
		return true
	}
	return false
}

func (p *parser) checkSkipTest(call *gotreesitter.Node) {
	fn := call.ChildByFieldName("function", p.lang)
	if fn == nil {
		return
	}
	switch fn.Type(p.lang) {
	case "identifier":
		switch fn.Text(p.src) {
		case "xit", "xtest", "xdescribe":
			p.f.LangFindings = append(p.f.LangFindings, vibekill.LangFinding{
				Check: "skip-test",
				Span:  ts.Span(p.path, call),
				Msg:   "test is skipped: fix it or delete it",
			})
		}
	case "member_expression":
		obj := fn.ChildByFieldName("object", p.lang)
		prop := fn.ChildByFieldName("property", p.lang)
		if obj == nil || prop == nil {
			return
		}
		switch obj.Text(p.src) {
		case "it", "test", "describe":
			if prop.Text(p.src) == "skip" || prop.Text(p.src) == "todo" {
				p.f.LangFindings = append(p.f.LangFindings, vibekill.LangFinding{
					Check: "skip-test",
					Span:  ts.Span(p.path, call),
					Msg:   "test is skipped: fix it or delete it",
				})
			}
		}
	}
}
