// This file reads the CommonJS imports and exports of JavaScript files, which
// are ordinary calls of require and assignments to module.exports.

package typescript

import (
	"slices"
	"strings"

	"github.com/odvcencio/gotreesitter"

	"github.com/tsaarni/vibekill"
	"github.com/tsaarni/vibekill/lang/internal/treesitter"
)

func (p *parser) collectRequires(root *gotreesitter.Node) {
	treesitter.Walk(root, func(n *gotreesitter.Node) bool {
		if n.Type(p.lang) != "call_expression" || n.ChildByFieldName("function", p.lang).Text(p.src) != "require" {
			return true
		}
		args := p.g.Named(n.ChildByFieldName("arguments", p.lang))
		if len(args) == 1 && args[0].Type(p.lang) == "string" {
			p.addRequire(n, resolveImport(p.path, unquoteString(args[0].Text(p.src)), p.ctx))
		}
		return true
	})
}

func (p *parser) addRequire(call *gotreesitter.Node, mod string) {
	im := vibekill.Import{ModulePath: mod, Span: treesitter.Span(p.path, call)}
	use := func(name string, n *gotreesitter.Node) {
		p.f.UsedExports = append(p.f.UsedExports, vibekill.ExportRef{ModulePath: mod, Name: name, Span: treesitter.Span(p.path, n)})
	}

	// In require("m").name, only that name is used.
	val, member := call, ""
	if parent := call.Parent(); parent.Type(p.lang) == "member_expression" {
		val, member = parent, parent.ChildByFieldName("property", p.lang).Text(p.src)
	}
	decl := val.Parent()
	var target *gotreesitter.Node
	// A name inside a function is not visible in the rest of the file.
	topLevel := false
	if decl.Type(p.lang) == "variable_declarator" {
		target = decl.ChildByFieldName("name", p.lang)
		topLevel = decl.Parent().Parent().Type(p.lang) == "program"
	}
	bind := func(local *gotreesitter.Node, name string) {
		if topLevel {
			p.imports.named[local.Text(p.src)] = importedSym{mod: mod, name: name}
		}
	}
	switch {
	case target != nil && target.Type(p.lang) == "identifier" && member != "":
		im.LocalName, im.ImportedName = target.Text(p.src), member
		bind(target, member)
		use(member, val)
	case target != nil && target.Type(p.lang) == "identifier":
		// The name stands for the module, and also for the function or class
		// that the module may export as a whole.
		im.LocalName, im.IsNamespace = target.Text(p.src), true
		bind(target, "default")
		if topLevel {
			p.imports.namespace[im.LocalName] = mod
		}
		use("*", target)
	case target != nil && member == "" && p.plainPattern(target):
		for _, c := range p.g.Named(target) {
			name, local := c, c
			if c.Type(p.lang) == "pair_pattern" {
				name, local = c.ChildByFieldName("key", p.lang), c.ChildByFieldName("value", p.lang)
			}
			bind(local, name.Text(p.src))
			use(name.Text(p.src), name)
		}
	case member != "":
		im.ImportedName = member
		use(member, val)
	default:
		// The module is passed on, run for its effects or taken apart in another
		// way, so any export may be used.
		use("*", call)
	}
	p.f.Imports = append(p.f.Imports, im)
}

func (p *parser) plainPattern(pattern *gotreesitter.Node) bool {
	return pattern.Type(p.lang) == "object_pattern" && !slices.ContainsFunc(p.g.Named(pattern), func(c *gotreesitter.Node) bool {
		return c.Type(p.lang) != "shorthand_property_identifier_pattern" && c.Type(p.lang) != "pair_pattern"
	})
}

func (p *parser) assignedExports(stmt *gotreesitter.Node) (names []string, val *gotreesitter.Node) {
	if stmt.Type(p.lang) != "expression_statement" {
		return nil, nil
	}
	val = stmt.NamedChild(0)
	for val != nil && val.Type(p.lang) == "assignment_expression" {
		left := val.ChildByFieldName("left", p.lang).Text(p.src)
		// The value of module.exports itself is what an import gets as default.
		if left == "module.exports" {
			names = append(names, "default")
		} else if name, ok := strings.CutPrefix(strings.TrimPrefix(left, "module."), "exports."); ok && !strings.Contains(name, ".") {
			names = append(names, name)
		}
		val = val.ChildByFieldName("right", p.lang)
	}
	return names, val
}

func (p *parser) addModuleExports(stmt *gotreesitter.Node) {
	add := func(name string, value *gotreesitter.Node) {
		span := treesitter.Span(p.path, value)
		switch value.Type(p.lang) {
		case "identifier", "shorthand_property_identifier":
			p.exportedNames[value.Text(p.src)] = span
		}
		if !p.f.Test {
			p.f.Exports = append(p.f.Exports, vibekill.Export{Name: name, Kind: "export", Span: span})
		}
	}
	names, val := p.assignedExports(stmt)
	for _, name := range names {
		if name != "default" || val.Type(p.lang) != "object" {
			add(name, val)
			continue
		}
		for _, c := range p.g.Named(val) {
			switch c.Type(p.lang) {
			case "shorthand_property_identifier":
				add(c.Text(p.src), c)
			case "pair":
				add(c.ChildByFieldName("key", p.lang).Text(p.src), c.ChildByFieldName("value", p.lang))
			case "method_definition":
				add(c.ChildByFieldName("name", p.lang).Text(p.src), c)
			}
		}
	}
}

func (p *parser) extractModuleExports(stmt *gotreesitter.Node) {
	names, val := p.assignedExports(stmt)
	if len(names) == 0 {
		return
	}
	if val.Type(p.lang) == "class" {
		p.extractClass(val, stmt, p.docFor(stmt), false, false, func(string) bool { return !p.f.Test })
		return
	}
	p.extractFuncValue(val, stmt, names[0], p.docFor(stmt))
}
