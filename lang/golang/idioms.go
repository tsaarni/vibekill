package golang

import (
	"strconv"
	"strings"

	"github.com/odvcencio/gotreesitter"

	"github.com/tsaarni/vibekill"
	"github.com/tsaarni/vibekill/lang/internal/ts"
)

func (p *parser) finding(check string, n *gotreesitter.Node, msg string) {
	p.f.LangFindings = append(p.f.LangFindings, vibekill.LangFinding{Check: check, Span: ts.Span(p.path, n), Msg: msg})
}

func (p *parser) collectIdioms(root *gotreesitter.Node) {
	ts.Silenced(p.f, func(c vibekill.Comment) bool {
		return strings.HasPrefix(c.Raw, "//nolint") || strings.HasPrefix(c.Raw, "//lint:ignore")
	})

	ts.Walk(root, func(n *gotreesitter.Node) bool {
		switch n.Type(p.lang) {
		case "if_statement":
			if !p.f.Test && p.isErrCheck(n.ChildByFieldName("condition", p.lang)) {
				if body := n.ChildByFieldName("consequence", p.lang); body != nil {
					p.checkLogAndReturn(n, body)
				}
			}
		case "call_expression":
			p.checkCallIdioms(n)
		case "assignment_statement":
			p.checkBlankErr(n)
		}
		return true
	})
}

func (p *parser) checkLogAndReturn(ifs, body *gotreesitter.Node) {
	logged, returned := false, false
	for _, st := range goGrammar.BlockStmts(body) {
		switch st.Type(p.lang) {
		case "call_expression":
			if p.isLoggerCall(st) {
				logged = true
			}
		case "expression_statement":
			if c := st.NamedChild(0); c != nil && c.Type(p.lang) == "call_expression" && p.isLoggerCall(c) {
				logged = true
			}
		case "return_statement":
			if p.mentionsIdent(st, "err") {
				returned = true
			}
		}
	}
	if logged && returned {
		p.finding("log-and-return", ifs, "error is both logged and returned: return it, and log it only where it is handled")
	}
}

func (p *parser) isLoggerCall(call *gotreesitter.Node) bool {
	fn := call.ChildByFieldName("function", p.lang)
	if fn == nil || fn.Type(p.lang) != "selector_expression" {
		return false
	}
	op := fn.ChildByFieldName("operand", p.lang)
	return op != nil && op.Type(p.lang) == "identifier" && isLogger(op.Text(p.src))
}

func isLogger(name string) bool {
	switch strings.ToLower(name) {
	case "log", "slog", "klog", "glog", "logr", "logrus", "zap", "zerolog", "logger":
		return true
	}
	return strings.HasSuffix(name, "Log") || strings.HasSuffix(name, "Logger")
}

func (p *parser) isErrCheck(cond *gotreesitter.Node) bool {
	if cond == nil || cond.Type(p.lang) != "binary_expression" {
		return false
	}
	op := cond.ChildByFieldName("operator", p.lang)
	left := cond.ChildByFieldName("left", p.lang)
	return op != nil && op.Text(p.src) == "!=" && left != nil && left.Type(p.lang) == "identifier" && left.Text(p.src) == "err"
}

func (p *parser) mentionsIdent(n *gotreesitter.Node, target string) bool {
	found := false
	ts.Walk(n, func(c *gotreesitter.Node) bool {
		if found {
			return false
		}
		if c.Type(p.lang) == "identifier" && c.Text(p.src) == target {
			found = true
			return false
		}
		return true
	})
	return found
}

// checkCallIdioms inspects a call expression for recover(), skipped tests,
// and "failed to" error-wrapping messages.
func (p *parser) checkCallIdioms(call *gotreesitter.Node) {
	fn := call.ChildByFieldName("function", p.lang)
	argsNode := call.ChildByFieldName("arguments", p.lang)
	if fn == nil || argsNode == nil {
		return
	}
	var args []*gotreesitter.Node
	for i := 0; i < argsNode.ChildCount(); i++ {
		c := argsNode.Child(i)
		if c.IsNamed() && c.Type(p.lang) != "comment" {
			args = append(args, c)
		}
	}

	// recover()
	if fn.Type(p.lang) == "identifier" && fn.Text(p.src) == "recover" && len(args) == 0 {
		p.finding("recover", call, "panic is recovered: return an error instead, unless this is a crash boundary")
		return
	}

	if fn.Type(p.lang) != "selector_expression" {
		return
	}
	field := fn.ChildByFieldName("field", p.lang)
	if field == nil {
		return
	}
	selName := field.Text(p.src)

	// skip-test (in test files)
	if p.f.Test {
		switch selName {
		case "Skip", "Skipf", "SkipNow":
			p.finding("skip-test", call, "test is skipped: fix it or delete it")
		}
		return
	}

	// failed-to (non-test files)
	if (selName == "Errorf" || selName == "New") && len(args) > 0 {
		if t := args[0].Type(p.lang); t == "interpreted_string_literal" || t == "raw_string_literal" {
			if s, err := strconv.Unquote(args[0].Text(p.src)); err == nil && strings.HasPrefix(s, "failed to") {
				p.finding("failed-to", call, `error message starts with "failed to": say only what was being done, such as "open config"`)
			}
		}
	}
}

func (p *parser) checkBlankErr(assign *gotreesitter.Node) {
	lhs := assign.ChildByFieldName("left", p.lang)
	rhs := assign.ChildByFieldName("right", p.lang)
	if lhs == nil || rhs == nil {
		return
	}
	lExprs := p.exprList(lhs)
	rExprs := p.exprList(rhs)
	if len(lExprs) == 1 && len(rExprs) == 1 &&
		lExprs[0].Type(p.lang) == "identifier" && lExprs[0].Text(p.src) == "_" &&
		rExprs[0].Type(p.lang) == "identifier" && rExprs[0].Text(p.src) == "err" {
		p.finding("blank-err", assign, "error is discarded with _ = err: handle it or return it")
	}
}

func (p *parser) exprList(n *gotreesitter.Node) []*gotreesitter.Node {
	if n.Type(p.lang) != "expression_list" {
		return []*gotreesitter.Node{n}
	}
	var out []*gotreesitter.Node
	for i := 0; i < n.ChildCount(); i++ {
		c := n.Child(i)
		if c.IsNamed() && c.Type(p.lang) != "comment" {
			out = append(out, c)
		}
	}
	return out
}
