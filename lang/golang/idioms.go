// This file reports Go idioms that agents overuse: logged and returned errors, discarded errors,
// recover, skipped tests and "failed to" messages.

package golang

import (
	"strconv"
	"strings"

	"github.com/odvcencio/gotreesitter"

	"github.com/tsaarni/vibekill"
	"github.com/tsaarni/vibekill/lang/internal/treesitter"
)

func (p *parser) finding(check string, n *gotreesitter.Node, msg string) {
	p.f.LangFindings = append(p.f.LangFindings, vibekill.LangFinding{Check: check, Span: treesitter.Span(p.path, n), Msg: msg})
}

func (p *parser) collectIdioms(root *gotreesitter.Node) {
	treesitter.Silenced(p.f, func(c vibekill.Comment) bool {
		return strings.HasPrefix(c.Raw, "//nolint") || strings.HasPrefix(c.Raw, "//lint:ignore")
	})

	treesitter.Walk(root, func(n *gotreesitter.Node) bool {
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
		p.finding("error/log-and-return", ifs, "error is both logged and returned: return it, and log it only where it is handled")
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
	treesitter.Walk(n, func(c *gotreesitter.Node) bool {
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
	args := goGrammar.Named(argsNode)

	// A call of recover() recovers a panic.
	if fn.Type(p.lang) == "identifier" && fn.Text(p.src) == "recover" && len(args) == 0 {
		p.finding("error/recover", call, "panic is recovered: return an error instead, unless this is a crash boundary")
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

	// The bypass/skip-test finding applies to test files.
	if p.f.Test {
		switch selName {
		case "Skip", "Skipf", "SkipNow":
			p.finding("bypass/skip-test", call, "test is skipped: fix it or delete it")
		}
		return
	}

	// The error/failed-to finding applies to files other than tests.
	if (selName == "Errorf" || selName == "New") && len(args) > 0 {
		if t := args[0].Type(p.lang); t == "interpreted_string_literal" || t == "raw_string_literal" {
			if s, err := strconv.Unquote(args[0].Text(p.src)); err == nil && strings.HasPrefix(s, "failed to") {
				p.finding("error/failed-to", call, `error message starts with "failed to": say only what was being done, such as "open config"`)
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
	if len(lExprs) == 1 && len(rExprs) == 1 && p.isIdent(lExprs[0], "_") && p.isIdent(rExprs[0], "err") {
		p.finding("error/blank-err", assign, "error is discarded with _ = err: handle it or return it")
	}
}

func (p *parser) isIdent(n *gotreesitter.Node, name string) bool {
	return n.Type(p.lang) == "identifier" && n.Text(p.src) == name
}

func (p *parser) exprList(n *gotreesitter.Node) []*gotreesitter.Node {
	if n.Type(p.lang) != "expression_list" {
		return []*gotreesitter.Node{n}
	}
	return goGrammar.Named(n)
}
