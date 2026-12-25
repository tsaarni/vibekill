// This file records Python idioms: silenced checks, skipped tests, ignored
// exceptions and "failed to" messages.

package python

import (
	"slices"
	"strings"

	"github.com/odvcencio/gotreesitter"

	"github.com/tsaarni/vibekill"
	"github.com/tsaarni/vibekill/lang/internal/treesitter"
)

func (p *parser) collectIdioms(root *gotreesitter.Node) {
	treesitter.Silenced(p.f, func(c vibekill.Comment) bool { return c.IsLine && isSuppressComment(c.Text) })

	treesitter.Walk(root, func(n *gotreesitter.Node) bool {
		switch n.Type(pyLang) {
		case "decorator":
			name, _, _ := strings.Cut(strings.TrimPrefix(n.Text(p.src), "@"), "(")
			if p.f.Test && slices.Contains([]string{"pytest.mark.skip", "unittest.skip", "skip"}, name) {
				p.f.AddIdiom(vibekill.SkippedTest, treesitter.Span(p.path, n))
			}
		case "except_clause":
			if !p.f.Test {
				p.checkExcept(n)
			}
		case "raise_statement":
			if !p.f.Test {
				p.checkFailedTo(n)
			}
		}
		return true
	})
}

func isSuppressComment(text string) bool {
	return slices.ContainsFunc([]string{
		"noqa", "type: ignore", "type:ignore", "pylint: disable", "pyright: ignore", "ty: ignore",
		"ruff: noqa", "ruff: disable", "flake8: noqa", "mypy: ignore-errors", "nosec",
	}, func(prefix string) bool { return strings.HasPrefix(text, prefix) })
}

func (p *parser) checkExcept(clause *gotreesitter.Node) {
	body := treesitter.FindChild(clause, pyLang, "block")
	if body == nil {
		return
	}
	ignored, logged, raised := true, false, false
	for _, stmt := range grammar.BlockStmts(body) {
		t := stmt.Type(pyLang)
		ignored = ignored && (t == "pass_statement" || t == "ellipsis")
		logged = logged || t == "call" && p.isLoggerCall(stmt)
		raised = raised || t == "raise_statement"
	}
	if ignored && p.catchesAll(clause) {
		p.f.AddIdiom(vibekill.EmptyCatch, treesitter.Span(p.path, clause))
	}
	if logged && raised {
		p.f.AddIdiom(vibekill.LoggedAndPassedOn, treesitter.Span(p.path, clause))
	}
}

func (p *parser) catchesAll(clause *gotreesitter.Node) bool {
	caught := grammar.Named(clause)[0]
	if caught.Type(pyLang) == "as_pattern" {
		caught = caught.NamedChild(0)
	}
	// Without a type, the first child is the body. A type such as KeyError says
	// which error is expected, and ignoring that one is a decision.
	return caught.Type(pyLang) == "block" || caught.Text(p.src) == "Exception" || caught.Text(p.src) == "BaseException"
}

func (p *parser) isLoggerCall(call *gotreesitter.Node) bool {
	callee := p.field(call, "function")
	if callee.Type(pyLang) != "attribute" {
		return false
	}
	obj := strings.ToLower(p.field(callee, "object").Text(p.src))
	obj = strings.TrimLeft(obj[strings.LastIndex(obj, ".")+1:], "_")
	return obj == "log" || obj == "logging" || strings.HasSuffix(obj, "logger") || strings.HasSuffix(obj, "_log")
}

func (p *parser) checkFailedTo(raise *gotreesitter.Node) {
	call := raise.NamedChild(0)
	if call == nil || call.Type(pyLang) != "call" {
		return
	}
	if args := grammar.Named(p.field(call, "arguments")); len(args) > 0 && strings.HasPrefix(stringText(args[0].Text(p.src)), "failed to") {
		p.f.AddIdiom(vibekill.FailedToMessage, treesitter.Span(p.path, raise))
	}
}
