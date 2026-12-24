// This file records Go idioms that agents overuse: logged and returned errors, discarded errors,
// recover, skipped tests and "failed to" messages.

package golang

import (
	"strconv"
	"strings"

	"github.com/odvcencio/gotreesitter"

	"github.com/tsaarni/vibekill"
	"github.com/tsaarni/vibekill/lang/internal/treesitter"
)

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
		p.f.AddIdiom(vibekill.LoggedAndPassedOn, treesitter.Span(p.path, ifs))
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
		p.f.AddIdiom(vibekill.RecoveredPanic, treesitter.Span(p.path, call))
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

	// Skipped tests are recorded in test files.
	if p.f.Test {
		switch selName {
		case "Skip", "Skipf", "SkipNow":
			p.f.AddIdiom(vibekill.SkippedTest, treesitter.Span(p.path, call))
		}
		return
	}

	// Messages are recorded in files other than tests.
	if (selName == "Errorf" || selName == "New") && len(args) > 0 {
		if t := args[0].Type(p.lang); t == "interpreted_string_literal" || t == "raw_string_literal" {
			if s, err := strconv.Unquote(args[0].Text(p.src)); err == nil && strings.HasPrefix(s, "failed to") {
				p.f.AddIdiom(vibekill.FailedToMessage, treesitter.Span(p.path, call))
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
		p.f.AddIdiom(vibekill.DiscardedError, treesitter.Span(p.path, assign))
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
