// This file reports Java idioms that agents overuse: suppressed warnings, disabled tests, empty
// catches and "failed to" messages.

package java

import (
	"strings"

	"github.com/odvcencio/gotreesitter"

	"github.com/tsaarni/vibekill"
	"github.com/tsaarni/vibekill/lang/internal/treesitter"
)

func (p *parser) collectIdioms(root *gotreesitter.Node) {
	treesitter.Silenced(p.f, func(c vibekill.Comment) bool { return isSuppressComment(c.Text) })

	treesitter.Walk(root, func(n *gotreesitter.Node) bool {
		switch n.Type(p.lang) {
		case "annotation", "marker_annotation":
			p.checkAnnotation(n)
		case "catch_clause":
			if !p.f.Test {
				javaGrammar.CatchClause(n, p.path, p.f, func(c *gotreesitter.Node) bool {
					return c.Type(p.lang) == "method_invocation" && p.isJavaLoggerCall(c)
				})
			}
		case "object_creation_expression":
			if !p.f.Test {
				p.checkFailedTo(n)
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

func (p *parser) checkAnnotation(anno *gotreesitter.Node) {
	nameNode := anno.ChildByFieldName("name", p.lang)
	if nameNode == nil {
		return
	}
	name := annotationSimpleName(nameNode.Text(p.src))
	if name == "SuppressWarnings" {
		p.f.LangFindings = append(p.f.LangFindings, vibekill.LangFinding{
			Check: "bypass/nolint",
			Span:  treesitter.Span(p.path, anno),
			Msg:   "linter is silenced by " + anno.Text(p.src) + ": fix what it reports",
		})
		return
	}
	if !p.f.Test {
		return
	}
	switch name {
	case "Disabled", "Ignore":
		p.f.LangFindings = append(p.f.LangFindings, vibekill.LangFinding{
			Check: "bypass/skip-test",
			Span:  treesitter.Span(p.path, anno),
			Msg:   "test is skipped: fix it or delete it",
		})
	case "Test":
		if p.hasDisabledTestArg(anno) {
			p.f.LangFindings = append(p.f.LangFindings, vibekill.LangFinding{
				Check: "bypass/skip-test",
				Span:  treesitter.Span(p.path, anno),
				Msg:   "test is skipped: fix it or delete it",
			})
		}
	}
}

func (p *parser) hasDisabledTestArg(anno *gotreesitter.Node) bool {
	args := anno.ChildByFieldName("arguments", p.lang)
	if args == nil {
		return false
	}
	found := false
	treesitter.Walk(args, func(n *gotreesitter.Node) bool {
		if n.Type(p.lang) == "element_value_pair" {
			k := n.ChildByFieldName("key", p.lang)
			v := n.ChildByFieldName("value", p.lang)
			if k != nil && v != nil && k.Text(p.src) == "enabled" && v.Text(p.src) == "false" {
				found = true
				return false
			}
		}
		return true
	})
	return found
}

func (p *parser) isJavaLoggerCall(call *gotreesitter.Node) bool {
	nameNode := call.ChildByFieldName("name", p.lang)
	obj := call.ChildByFieldName("object", p.lang)
	if nameNode == nil || obj == nil {
		return false
	}
	method := nameNode.Text(p.src)
	if method == "printStackTrace" {
		return true
	}
	objText := obj.Text(p.src)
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

func (p *parser) checkFailedTo(expr *gotreesitter.Node) {
	typ := expr.ChildByFieldName("type", p.lang)
	if typ == nil {
		return
	}
	typeName := typ.Text(p.src)
	if i := strings.Index(typeName, "<"); i >= 0 {
		typeName = typeName[:i]
	}
	if !strings.HasSuffix(typeName, "Exception") && !strings.HasSuffix(typeName, "Error") {
		return
	}
	args := javaGrammar.Named(expr.ChildByFieldName("arguments", p.lang))
	if len(args) == 0 {
		return
	}
	first := args[0]
	for first != nil && first.Type(p.lang) == "binary_expression" {
		op := first.ChildByFieldName("operator", p.lang)
		if op == nil || op.Text(p.src) != "+" {
			break
		}
		first = first.ChildByFieldName("left", p.lang)
	}
	if first != nil && first.Type(p.lang) == "string_literal" && strings.HasPrefix(unquoteJavaString(first.Text(p.src)), "failed to") {
		p.f.LangFindings = append(p.f.LangFindings, vibekill.LangFinding{
			Check: "error/failed-to",
			Span:  treesitter.Span(p.path, expr),
			Msg:   `error message starts with "failed to": say only what was being done, such as "open config"`,
		})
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
