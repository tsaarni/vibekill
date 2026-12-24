// This file reports TypeScript idioms that agents overuse: silenced checks, empty catch handlers,
// skipped tests and "failed to" messages.

package typescript

import (
	"slices"
	"strings"

	"github.com/odvcencio/gotreesitter"

	"github.com/tsaarni/vibekill"
	"github.com/tsaarni/vibekill/lang/internal/treesitter"
)

func (p *parser) collectIdioms(root *gotreesitter.Node) {
	treesitter.Silenced(p.f, func(c vibekill.Comment) bool { return isSuppressComment(c.Text) })

	treesitter.Walk(root, func(n *gotreesitter.Node) bool {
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
				p.addTest(n)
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
	args := p.g.Named(expr.ChildByFieldName("arguments", p.lang))
	if len(args) == 0 {
		return
	}
	if t := args[0].Type(p.lang); (t == "string" || t == "template_string") && strings.HasPrefix(unquoteString(args[0].Text(p.src)), "failed to") {
		p.f.LangFindings = append(p.f.LangFindings, vibekill.LangFinding{
			Check: "error/failed-to",
			Span:  treesitter.Span(p.path, expr),
			Msg:   `error message starts with "failed to": say only what was being done, such as "open config"`,
		})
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
	args := p.g.Named(call.ChildByFieldName("arguments", p.lang))
	if len(args) == 0 {
		return
	}
	if t := args[0].Type(p.lang); (t == "arrow_function" || t == "function_expression") && p.isEmptyCatchHandler(args[0].ChildByFieldName("body", p.lang)) {
		p.f.LangFindings = append(p.f.LangFindings, vibekill.LangFinding{
			Check: "error/empty-catch",
			Span:  treesitter.Span(p.path, call),
			Msg:   "catch handler swallows error without handling it: handle it or rethrow it",
		})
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

// addTest adds call to the tests of the file if it is a test, such as
// it("title", fn), test.only("title", fn) or test.each(rows)("title", fn).
func (p *parser) addTest(call *gotreesitter.Node) {
	fn, args := call.ChildByFieldName("function", p.lang), call.ChildByFieldName("arguments", p.lang)
	for fn != nil && fn.Type(p.lang) != "identifier" {
		switch fn.Type(p.lang) {
		case "call_expression":
			fn = fn.ChildByFieldName("function", p.lang)
		case "member_expression":
			// Others are not tests, such as test.describe, or do not run.
			prop := fn.ChildByFieldName("property", p.lang)
			if prop == nil || !slices.Contains([]string{"only", "each", "concurrent", "sequential", "fails", "failing"}, prop.Text(p.src)) {
				return
			}
			fn = fn.ChildByFieldName("object", p.lang)
		default:
			return
		}
	}
	if fn == nil || args == nil || fn.Text(p.src) != "it" && fn.Text(p.src) != "test" {
		return
	}
	title := ""
	for i := 0; i < args.ChildCount(); i++ {
		switch arg := args.Child(i); arg.Type(p.lang) {
		case "string", "template_string":
			title = strings.Trim(arg.Text(p.src), "'\"`")
		case "arrow_function", "function_expression":
			if title != "" {
				p.f.Tests = append(p.f.Tests, vibekill.Test{Name: title, Span: treesitter.Span(p.path, call)})
			}
			return
		}
	}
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
				Check: "bypass/skip-test",
				Span:  treesitter.Span(p.path, call),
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
					Check: "bypass/skip-test",
					Span:  treesitter.Span(p.path, call),
					Msg:   "test is skipped: fix it or delete it",
				})
			}
		}
	}
}
