// This file extracts the signatures and parameters of Python functions, and the
// calls and identifiers in their bodies.

package python

import (
	"bytes"
	"slices"
	"strings"

	"github.com/odvcencio/gotreesitter"
	pygrammar "github.com/odvcencio/gotreesitter/grammars/python"

	"github.com/tsaarni/vibekill"
	"github.com/tsaarni/vibekill/lang/internal/treesitter"
)

var pyLang = pygrammar.Language()

var grammar = &treesitter.Grammar{
	Lang:         pyLang,
	CommentTypes: treesitter.Set("comment"),
	// A string that is a statement of its own does nothing. It is a docstring,
	// or text about the code above it.
	IsStringComment: func(n *gotreesitter.Node, lang *gotreesitter.Language) bool {
		if n.Type(lang) != "string" {
			return false
		}
		parent := n.Parent()
		return parent != nil && (parent.Type(lang) == "block" || parent.Type(lang) == "module")
	},
	BlockTypes: treesitter.Set("block"),
	BranchTypes: treesitter.Set("if_statement", "elif_clause", "for_statement", "while_statement", "except_clause",
		"case_clause", "conditional_expression", "if_clause"),
	CaseTypes: treesitter.Set("case_clause"),
	BoolType:  "boolean_operator",
	BoolOps:   treesitter.Set("and", "or"),
	SkipBranch: func(n *gotreesitter.Node, lang *gotreesitter.Language, src []byte) bool {
		pattern := treesitter.FindChild(n, lang, "case_pattern")
		return pattern != nil && pattern.Text(src) == "_"
	},
	IdentTypes:  treesitter.Set("identifier", "true", "false", "none"),
	OpaqueTypes: treesitter.Set("lambda"),
	NestedTypes: treesitter.Set("function_definition", "class_definition"),
	CallTypes:   treesitter.Set("call"),
	EmptyTypes:  treesitter.Set("none"),
	ReturnTypes: treesitter.Set("return_statement", "lambda"),
	FlowTokens:  treesitter.Set("if", "elif", "else", "for", "while", "case", "return", "except", "lambda", "and", "or"),
	StmtTypes: treesitter.Set("if_statement", "for_statement", "while_statement", "match_statement", "return_statement",
		"raise_statement", "assignment", "augmented_assignment", "call", "await"),
	Walk: func(n *gotreesitter.Node, _ *gotreesitter.Language, src []byte, sc *treesitter.Scope, visit func(*gotreesitter.Node, *treesitter.Scope)) {
		walkScoped(n, src, sc, visit)
	},
}

func (p *parser) extractFunc(def, outer *gotreesitter.Node, class *vibekill.Type) {
	decorators := p.decorators(outer)
	has := func(names ...string) bool {
		return slices.ContainsFunc(decorators, func(d string) bool { return slices.Contains(names, d[strings.LastIndex(d, ".")+1:]) })
	}
	// The function that the overloads describe comes after them.
	if has("overload") {
		return
	}
	nameNode, params, body := p.field(def, "name"), p.field(def, "parameters"), p.field(def, "body")
	name := nameNode.Text(p.src)
	fn := treesitter.NewFunc(p.path, outer, body)
	fn.Name, fn.DeclName, fn.NameSpan = name, name, treesitter.Span(p.path, nameNode)
	fn.Doc = p.docOf(outer, body)
	fn.Exported = p.exported(name, class)
	fn.Required = isDunder(name) || has("override", "setter", "deleter")
	fn.DeclIdents = grammar.IdentsIn(p.src, nameNode, params, p.field(def, "return_type"))

	plain := false
	fn.Params, fn.ParamTypes, plain = p.paramsOf(params)
	if class != nil {
		fn.IsMethod, fn.Receiver, fn.DeclName = true, class.Name, class.Name+"."+name
		fn.IsStatic = has("staticmethod")
		fn.DeclIdents = append(fn.DeclIdents, class.Name)
		class.Methods = append(class.Methods, name)
		p.f.LocalKeys = append(p.f.LocalKeys, "."+name)
		if !fn.IsStatic && len(fn.Params) > 0 {
			fn.Params, fn.ParamTypes = fn.Params[1:], fn.ParamTypes[1:]
		}
		if name == "__init__" {
			p.assignedFields(body, class)
		} else if isDunder(name) {
			class.Implements = append(class.Implements, name)
		}
	}
	p.f.LocalKeys = append(p.f.LocalKeys, p.f.ModulePath+"."+fn.DeclName)

	sc := &treesitter.Scope{}
	addParams(params, p.src, sc)
	stmts := grammar.FillBody(fn, treesitter.Body{
		Node: body, Params: params, Path: p.path, Src: p.src, Comments: p.bodyComments(def, params, body), Scope: sc,
		Key: p.calleeKey,
		Info: func(n *gotreesitter.Node) vibekill.StmtInfo {
			return vibekill.StmtInfo{HeadIdents: p.headIdents(n), KindWords: kindWords(n, p.src)}
		},
	})
	if plain && len(decorators) == 0 && !isDunder(name) && len(stmts) == 1 {
		fn.PassThrough = grammar.PassesParams(returnedCall(stmts[0]), fn.Params, p.src)
	}

	p.f.Funcs = append(p.f.Funcs, fn)
	p.f.Decls = append(p.f.Decls, vibekill.DeclSpan{Name: fn.DeclName, Span: fn.Span})
	if p.f.Test && strings.HasPrefix(name, "test") {
		p.f.Tests = append(p.f.Tests, vibekill.Test{Name: fn.DeclName, Span: fn.Span, Doc: fn.Doc})
	}
	if class == nil && fn.Exported {
		p.f.Exports = append(p.f.Exports, vibekill.Export{Name: name, Kind: "func", Span: fn.NameSpan})
	}
}

func (p *parser) bodyComments(def, params, body *gotreesitter.Node) []*vibekill.CommentGroup {
	// The syntax tree leaves the first and last comments out of the body. A
	// comment below the body belongs to it if it is indented more than def.
	indent := treesitter.Span(p.path, def).Start.Column
	start, end := treesitter.Span(p.path, params).End, treesitter.Span(p.path, body).End
	var out []*vibekill.CommentGroup
	for _, cg := range p.f.Comments {
		at := cg.Span.Start
		if at.Offset < start.Offset {
			continue
		}
		if at.Offset >= end.Offset {
			if at.Line > end.Line && at.Column <= indent || len(bytes.TrimSpace(p.src[end.Offset:at.Offset])) > 0 {
				break
			}
			end = cg.Span.End
		}
		if !cg.List[0].IsDoc {
			out = append(out, cg)
		}
	}
	return out
}

func (p *parser) paramsOf(params *gotreesitter.Node) (names, types []string, plain bool) {
	// Passing on the names of plain parameters passes on everything. Defaults,
	// * and ** say more than the names.
	plain = true
	for _, c := range grammar.Named(params) {
		name := c
		switch c.Type(pyLang) {
		case "identifier":
		case "typed_parameter":
			name = c.NamedChild(0)
			plain = plain && name.Type(pyLang) == "identifier"
		case "default_parameter", "typed_default_parameter":
			name, plain = p.field(c, "name"), false
		case "list_splat_pattern", "dictionary_splat_pattern":
			plain = false
		default:
			plain = false
			continue
		}
		typ := ""
		if t := p.field(c, "type"); t != nil {
			typ = t.Text(p.src)
		}
		names, types = append(names, strings.TrimLeft(name.Text(p.src), "*")), append(types, typ)
	}
	return names, types, plain
}

func (p *parser) assignedFields(body *gotreesitter.Node, class *vibekill.Type) {
	treesitter.Walk(body, func(n *gotreesitter.Node) bool {
		if n.Type(pyLang) == "assignment" {
			treesitter.Walk(p.field(n, "left"), func(t *gotreesitter.Node) bool {
				if t.Type(pyLang) == "attribute" && p.field(t, "object").Text(p.src) == "self" {
					p.addField(class, p.field(t, "attribute").Text(p.src), nil)
				}
				return t.Type(pyLang) != "attribute" && t.Type(pyLang) != "subscript"
			})
		}
		return !grammar.NestedTypes[n.Type(pyLang)]
	})
}

func returnedCall(stmt *gotreesitter.Node) *gotreesitter.Node {
	if stmt.Type(pyLang) == "return_statement" {
		stmt = stmt.NamedChild(0)
	}
	if stmt == nil || stmt.Type(pyLang) != "call" {
		return nil
	}
	return stmt
}

func addParams(params *gotreesitter.Node, src []byte, sc *treesitter.Scope) {
	if params == nil {
		return
	}
	for i := 0; i < params.NamedChildCount(); i++ {
		c := params.NamedChild(i)
		if name := c.ChildByFieldName("name", pyLang); name != nil {
			c = name
		} else if c.Type(pyLang) == "typed_parameter" {
			c = c.NamedChild(0)
		}
		bind(c, src, sc)
	}
}

func bind(target *gotreesitter.Node, src []byte, sc *treesitter.Scope) {
	treesitter.Walk(target, func(n *gotreesitter.Node) bool {
		if n.Type(pyLang) == "identifier" {
			sc.Add(n.Text(src))
		}
		// Assigning to a.b or a[b] binds no name.
		return n.Type(pyLang) != "attribute" && n.Type(pyLang) != "subscript"
	})
}

func walkScoped(n *gotreesitter.Node, src []byte, sc *treesitter.Scope, fn func(*gotreesitter.Node, *treesitter.Scope)) {
	if n == nil {
		return
	}
	field := func(name string) *gotreesitter.Node { return n.ChildByFieldName(name, pyLang) }
	children := func(sc *treesitter.Scope) {
		for i := 0; i < n.ChildCount(); i++ {
			walkScoped(n.Child(i), src, sc, fn)
		}
	}
	fn(n, sc)
	switch n.Type(pyLang) {
	case "function_definition", "class_definition":
		bind(field("name"), src, sc)
		sc = sc.Push()
		addParams(field("parameters"), src, sc)
	case "lambda":
		sc = sc.Push()
		addParams(field("parameters"), src, sc)
	case "list_comprehension", "set_comprehension", "dictionary_comprehension", "generator_expression":
		// The expression comes before the for that binds its names.
		sc = sc.Push()
		for i := 0; i < n.NamedChildCount(); i++ {
			if c := n.NamedChild(i); c.Type(pyLang) == "for_in_clause" {
				bind(c.ChildByFieldName("left", pyLang), src, sc)
			}
		}
	case "for_statement":
		bind(field("left"), src, sc)
	case "assignment":
		// The value is evaluated before the name is bound.
		children(sc)
		bind(field("left"), src, sc)
		return
	case "named_expression":
		children(sc)
		bind(field("name"), src, sc)
		return
	case "as_pattern_target":
		bind(n, src, sc)
	}
	children(sc)
}

func (p *parser) calleeKey(call *gotreesitter.Node, sc *treesitter.Scope) string {
	callee := p.field(call, "function")
	switch callee.Type(pyLang) {
	case "identifier":
		name := callee.Text(p.src)
		if sc.Has(name) {
			return ""
		}
		if key, ok := p.imports.named[name]; ok {
			return key
		}
		if builtins[name] || strings.HasSuffix(name, "Error") {
			return ""
		}
		return p.f.ModulePath + "." + name
	case "attribute":
		obj, name := p.field(callee, "object"), p.field(callee, "attribute").Text(p.src)
		if path := p.moduleOf(obj, sc); path != "" {
			return path + "." + name
		}
		if key, ok := p.imports.named[obj.Text(p.src)]; ok && !sc.Has(obj.Text(p.src)) {
			return key + "." + name
		}
		return "." + name
	}
	return ""
}

var builtins = treesitter.Set(strings.Fields(`
	Exception KeyboardInterrupt StopIteration SystemExit abs all any ascii bin bool breakpoint bytearray bytes
	callable chr classmethod compile complex delattr dict dir divmod enumerate eval exec filter float format
	frozenset getattr globals hasattr hash hex id input int isinstance issubclass iter len list locals map max
	memoryview min next object oct open ord pow print property range repr reversed round set setattr slice sorted
	staticmethod str sum super tuple type vars zip`)...)

func (p *parser) headIdents(n *gotreesitter.Node) []string {
	switch n.Type(pyLang) {
	case "if_statement", "while_statement":
		return grammar.IdentsIn(p.src, p.field(n, "condition"))
	case "for_statement":
		return grammar.IdentsIn(p.src, p.field(n, "left"), p.field(n, "right"))
	case "match_statement":
		return grammar.IdentsIn(p.src, p.field(n, "subject"))
	}
	return grammar.IdentsIn(p.src, n)
}

func kindWords(n *gotreesitter.Node, src []byte) []string {
	switch n.Type(pyLang) {
	case "return_statement":
		return []string{"return"}
	case "raise_statement":
		return []string{"throw"}
	case "for_statement", "while_statement":
		return []string{"loop"}
	case "if_statement":
		return []string{"if"}
	case "call":
		return []string{"call"}
	case "await":
		return []string{"await", "call"}
	case "augmented_assignment":
		if op := n.ChildByFieldName("operator", pyLang); op != nil && op.Text(src) == "-=" {
			return []string{"dec"}
		}
		return []string{"inc"}
	case "assignment":
		if right := n.ChildByFieldName("right", pyLang); right != nil && (right.Type(pyLang) == "call" || right.Type(pyLang) == "await") {
			return []string{"assign", "call"}
		}
		return []string{"assign"}
	}
	return nil
}
