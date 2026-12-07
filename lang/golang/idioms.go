package golang

import (
	"strconv"
	"strings"

	"github.com/odvcencio/gotreesitter"

	"github.com/tsaarni/vibekill"
	"github.com/tsaarni/vibekill/lang/internal/ts"
)

func collectIdioms(root *gotreesitter.Node, lang *gotreesitter.Language, path string, src []byte, f *vibekill.File) {
	// nolint directives across all files.
	for _, cg := range f.Comments {
		for _, c := range cg.List {
			if strings.HasPrefix(c.Raw, "//nolint") || strings.HasPrefix(c.Raw, "//lint:ignore") {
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
		case "if_statement":
			if !f.Test && isErrCheck(n.ChildByFieldName("condition", lang), lang, src) {
				if body := n.ChildByFieldName("consequence", lang); body != nil {
					checkLogAndReturn(n, body, lang, path, src, f)
				}
			}
		case "call_expression":
			checkCallIdioms(n, lang, path, src, f)
		case "assignment_statement":
			checkBlankErr(n, lang, path, src, f)
		}
		return true
	})
}

func checkLogAndReturn(ifs, body *gotreesitter.Node, lang *gotreesitter.Language, path string, src []byte, f *vibekill.File) {
	logged, returned := false, false
	for _, st := range blockStmts(body, lang) {
		switch st.Type(lang) {
		case "call_expression":
			if isLoggerCall(st, lang, src) {
				logged = true
			}
		case "expression_statement":
			if c := st.NamedChild(0); c != nil && c.Type(lang) == "call_expression" && isLoggerCall(c, lang, src) {
				logged = true
			}
		case "return_statement":
			if mentionsIdent(st, lang, src, "err") {
				returned = true
			}
		}
	}
	if logged && returned {
		f.LangFindings = append(f.LangFindings, vibekill.LangFinding{
			Check: "log-and-return",
			Span:  ts.Span(path, ifs),
			Msg:   "error is both logged and returned",
		})
	}
}

func isLoggerCall(call *gotreesitter.Node, lang *gotreesitter.Language, src []byte) bool {
	fn := call.ChildByFieldName("function", lang)
	if fn == nil || fn.Type(lang) != "selector_expression" {
		return false
	}
	op := fn.ChildByFieldName("operand", lang)
	return op != nil && op.Type(lang) == "identifier" && isLogger(op.Text(src))
}

func isLogger(name string) bool {
	switch strings.ToLower(name) {
	case "log", "slog", "klog", "glog", "logr", "logrus", "zap", "zerolog", "logger":
		return true
	}
	return strings.HasSuffix(name, "Log") || strings.HasSuffix(name, "Logger")
}

func isErrCheck(cond *gotreesitter.Node, lang *gotreesitter.Language, src []byte) bool {
	if cond == nil || cond.Type(lang) != "binary_expression" {
		return false
	}
	op := cond.ChildByFieldName("operator", lang)
	left := cond.ChildByFieldName("left", lang)
	return op != nil && op.Text(src) == "!=" && left != nil && left.Type(lang) == "identifier" && left.Text(src) == "err"
}

func mentionsIdent(n *gotreesitter.Node, lang *gotreesitter.Language, src []byte, target string) bool {
	found := false
	ts.Walk(n, func(c *gotreesitter.Node) bool {
		if found {
			return false
		}
		if c.Type(lang) == "identifier" && c.Text(src) == target {
			found = true
			return false
		}
		return true
	})
	return found
}

// checkCallIdioms inspects a call expression for recover(), skipped tests,
// and "failed to" error-wrapping messages.
func checkCallIdioms(call *gotreesitter.Node, lang *gotreesitter.Language, path string, src []byte, f *vibekill.File) {
	fn := call.ChildByFieldName("function", lang)
	argsNode := call.ChildByFieldName("arguments", lang)
	if fn == nil || argsNode == nil {
		return
	}
	var args []*gotreesitter.Node
	for i := 0; i < argsNode.ChildCount(); i++ {
		c := argsNode.Child(i)
		if c.IsNamed() && c.Type(lang) != "comment" {
			args = append(args, c)
		}
	}

	// recover()
	if fn.Type(lang) == "identifier" && fn.Text(src) == "recover" && len(args) == 0 {
		f.LangFindings = append(f.LangFindings, vibekill.LangFinding{
			Check: "recover",
			Span:  ts.Span(path, call),
			Msg:   "panic is recovered",
		})
		return
	}

	if fn.Type(lang) != "selector_expression" {
		return
	}
	field := fn.ChildByFieldName("field", lang)
	if field == nil {
		return
	}
	selName := field.Text(src)

	// skip-test (in test files)
	if f.Test {
		switch selName {
		case "Skip", "Skipf", "SkipNow":
			f.LangFindings = append(f.LangFindings, vibekill.LangFinding{
				Check: "skip-test",
				Span:  ts.Span(path, call),
				Msg:   "test is skipped",
			})
		}
		return
	}

	// failed-to (non-test files)
	if (selName == "Errorf" || selName == "New") && len(args) > 0 {
		if t := args[0].Type(lang); t == "interpreted_string_literal" || t == "raw_string_literal" {
			if s, err := strconv.Unquote(args[0].Text(src)); err == nil && strings.HasPrefix(s, "failed to") {
				f.LangFindings = append(f.LangFindings, vibekill.LangFinding{
					Check: "failed-to",
					Span:  ts.Span(path, call),
					Msg:   `error message starts with "failed to"`,
				})
			}
		}
	}
}

func checkBlankErr(assign *gotreesitter.Node, lang *gotreesitter.Language, path string, src []byte, f *vibekill.File) {
	lhs := assign.ChildByFieldName("left", lang)
	rhs := assign.ChildByFieldName("right", lang)
	if lhs == nil || rhs == nil {
		return
	}
	lExprs := exprList(lhs, lang)
	rExprs := exprList(rhs, lang)
	if len(lExprs) == 1 && len(rExprs) == 1 &&
		lExprs[0].Type(lang) == "identifier" && lExprs[0].Text(src) == "_" &&
		rExprs[0].Type(lang) == "identifier" && rExprs[0].Text(src) == "err" {
		f.LangFindings = append(f.LangFindings, vibekill.LangFinding{
			Check: "blank-err",
			Span:  ts.Span(path, assign),
			Msg:   "error is discarded with _ = err",
		})
	}
}

func exprList(n *gotreesitter.Node, lang *gotreesitter.Language) []*gotreesitter.Node {
	if n.Type(lang) != "expression_list" {
		return []*gotreesitter.Node{n}
	}
	var out []*gotreesitter.Node
	for i := 0; i < n.ChildCount(); i++ {
		c := n.Child(i)
		if c.IsNamed() && c.Type(lang) != "comment" {
			out = append(out, c)
		}
	}
	return out
}
