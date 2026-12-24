// Package typescript adapts TypeScript and TSX source files to vibekill's
// normalized IR using pure-Go Tree-sitter.
package typescript

import (
	"path/filepath"
	"strings"

	"github.com/odvcencio/gotreesitter"
	tsxgrammar "github.com/odvcencio/gotreesitter/grammars/tsx"
	tsgrammar "github.com/odvcencio/gotreesitter/grammars/typescript"

	"github.com/tsaarni/vibekill"
	"github.com/tsaarni/vibekill/lang/internal/treesitter"
)

var (
	tsLang  = tsgrammar.Language()
	tsxLang = tsxgrammar.Language()
)

// Language implements vibekill.Language for TypeScript and TSX source files.
type Language struct{}

// New returns a TypeScript language adapter.
func New() Language { return Language{} }

// Name returns "typescript".
func (Language) Name() string { return "typescript" }

// Aliases returns alternate CLI names for TypeScript.
func (Language) Aliases() []string { return []string{"ts", "tsx"} }

// MatchFile reports whether path is a TypeScript or TSX source file (excluding .d.ts).
func (Language) MatchFile(path string) bool {
	if strings.HasSuffix(path, ".d.ts") || strings.HasSuffix(path, ".d.tsx") {
		return false
	}
	return strings.HasSuffix(path, ".ts") || strings.HasSuffix(path, ".tsx")
}

// SkipDir reports whether directory name should be skipped for TypeScript trees.
func (Language) SkipDir(name string) bool {
	switch name {
	case "node_modules", "vendor", "dist", "build", "coverage", "testdata":
		return true
	}
	return false
}

// Caps returns TypeScript's language capabilities and conventions.
func (Language) Caps() vibekill.Capabilities {
	return vibekill.Capabilities{
		HasPackageDoc:         false,
		DocRequiresNamePrefix: false,
		FileScopedUnexported:  true,
		RepoScopedInterfaces:  true,
	}
}

// parser holds one TypeScript or TSX file while it is parsed.
type parser struct {
	// lang is TypeScript or TSX.
	lang    *gotreesitter.Language
	g       *treesitter.Grammar
	path    string
	src     []byte
	ctx     *vibekill.ParseContext
	f       *vibekill.File
	imports importIndex
	docFor  func(*gotreesitter.Node) *vibekill.CommentGroup
	// exportedNames holds the names that a local export clause exports.
	exportedNames map[string]vibekill.Span
}

// Parse parses a TypeScript or TSX file with Tree-sitter and returns its normalized IR.
func (Language) Parse(filePath string, src []byte, ctx *vibekill.ParseContext) (*vibekill.File, error) {
	lang, key := tsLang, "ts.parser"
	if strings.HasSuffix(filePath, ".tsx") {
		lang, key = tsxLang, "tsx.parser"
	}
	tree, err := treesitter.Parse(filePath, src, ctx, key, lang)
	if err != nil {
		return nil, err
	}
	defer tree.Release()
	root := tree.RootNode()

	modPath := normalizeModulePath(filePath)
	f := &vibekill.File{
		Path:        filePath,
		Lang:        "typescript",
		PackageName: moduleStem(filePath),
		ModulePath:  modPath,
		Test:        isTestFile(filePath),
		Span:        treesitter.Span(filePath, root),
		Idents:      map[string]int{},
	}
	p := &parser{
		lang: lang,
		g:    grammar(lang),
		path: filePath,
		src:  src,
		ctx:  ctx,
		f:    f,
		imports: importIndex{
			named:     map[string]importedSym{},
			namespace: map[string]string{},
		},
		exportedNames: map[string]vibekill.Span{},
	}
	p.f.Comments = p.g.Comments(root, p.path, p.src, isTSDirective, p.f.Idents)
	p.docFor = treesitter.DocIndex(src, f.Comments)

	// The first pass collects the imports and the export clauses.
	for i := 0; i < root.ChildCount(); i++ {
		child := root.Child(i)
		switch child.Type(lang) {
		case "import_statement":
			p.extractImport(child)
		case "export_statement":
			p.extractExportClause(child)
		}
	}

	// The second pass extracts the top-level functions, classes, interfaces,
	// types, enums and values.
	for i := 0; i < root.ChildCount(); i++ {
		child := root.Child(i)
		t := child.Type(lang)
		if t == "export_statement" {
			doc := p.docFor(child)
			decl := child.ChildByFieldName("declaration", lang)
			isDef := p.isDefaultExport(child)
			if decl != nil {
				p.extractTopDecl(decl, child, doc, true, isDef)
			} else if isDef {
				p.extractDefaultExport(child, doc)
			}
			continue
		}
		p.extractTopDecl(child, child, p.docFor(child), false, false)
	}

	// The third pass collects references through namespace imports, such as
	// ns.foo, with lexical scope tracking.
	p.collectNamespaceRefs(root)

	// The last pass collects the idiom findings of TypeScript.
	p.collectIdioms(root)

	for i, im := range f.Imports {
		f.Imports[i].Library = library(im.ModulePath)
	}
	return f, nil
}

// library returns the npm package of the module mod, such as react for
// react/jsx-runtime and @scope/pkg for @scope/pkg/sub, or "" for a module
// that resolveImport resolved to a file path.
func library(mod string) string {
	if filepath.IsAbs(mod) {
		return ""
	}
	names := strings.SplitN(mod, "/", 3)
	if strings.HasPrefix(mod, "@") && len(names) > 1 {
		return names[0] + "/" + names[1]
	}
	return names[0]
}

// importedSym records where an imported local name comes from, so that a call
// of it gets the callee key of the module that declares it.
type importedSym struct {
	mod  string
	name string
}

// importIndex holds the names that the imports of a file bring into scope.
type importIndex struct {
	// named maps a local name to the symbol it imports.
	named map[string]importedSym
	// namespace maps the local name of a namespace import to its module.
	namespace map[string]string
}

func isTestFile(p string) bool {
	slashed := filepath.ToSlash(p)
	if strings.Contains(slashed, "/__tests__/") {
		return true
	}
	base := filepath.Base(p)
	for _, suffix := range []string{".test.ts", ".test.tsx", ".spec.ts", ".spec.tsx"} {
		if strings.HasSuffix(base, suffix) {
			return true
		}
	}
	return false
}

func moduleStem(p string) string {
	base := filepath.Base(p)
	for _, ext := range []string{".tsx", ".ts"} {
		if strings.HasSuffix(base, ext) {
			base = strings.TrimSuffix(base, ext)
			break
		}
	}
	if base == "index" {
		return filepath.Base(filepath.Dir(p))
	}
	return base
}

func isTSDirective(raw string) bool {
	text, _ := vibekill.StripCommentText(raw)
	trimmed := strings.TrimSpace(text)
	for _, prefix := range []string{
		"eslint-disable", "eslint-enable",
		"@ts-ignore", "@ts-expect-error", "@ts-nocheck", "@ts-check",
		"biome-ignore", "prettier-ignore",
		"istanbul ignore", "c8 ignore", "v8 ignore",
	} {
		if strings.HasPrefix(trimmed, prefix) {
			return true
		}
	}
	return false
}

func (p *parser) extractImport(stmt *gotreesitter.Node) {
	sourceNode := stmt.ChildByFieldName("source", p.lang)
	if sourceNode == nil {
		return
	}
	spec := unquoteString(sourceNode.Text(p.src))
	if spec == "" {
		return
	}
	mod := resolveImport(p.path, spec, p.ctx)
	span := treesitter.Span(p.path, stmt)

	clause := treesitter.FindChild(stmt, p.lang, "import_clause")
	if clause == nil {
		p.f.Imports = append(p.f.Imports, vibekill.Import{ModulePath: mod, Span: span})
		return
	}

	foundAny := false
	for i := 0; i < clause.ChildCount(); i++ {
		c := clause.Child(i)
		switch c.Type(p.lang) {
		case "identifier":
			local := c.Text(p.src)
			p.imports.named[local] = importedSym{mod: mod, name: "default"}
			p.f.Imports = append(p.f.Imports, vibekill.Import{ModulePath: mod, LocalName: local, ImportedName: "default", IsDefault: true, Span: span})
			p.f.UsedExports = append(p.f.UsedExports, vibekill.ExportRef{ModulePath: mod, Name: "default", Span: treesitter.Span(p.path, c)})
			foundAny = true
		case "namespace_import":
			if id := treesitter.FindChild(c, p.lang, "identifier"); id != nil {
				local := id.Text(p.src)
				p.imports.namespace[local] = mod
				p.f.Imports = append(p.f.Imports, vibekill.Import{ModulePath: mod, LocalName: local, IsNamespace: true, Span: span})
				foundAny = true
			}
		case "named_imports":
			p.specifiers(c, "import_specifier", func(spec, nameNode *gotreesitter.Node, orig, local string) {
				p.imports.named[local] = importedSym{mod: mod, name: orig}
				p.f.Imports = append(p.f.Imports, vibekill.Import{ModulePath: mod, LocalName: local, ImportedName: orig, Span: treesitter.Span(p.path, spec)})
				p.f.UsedExports = append(p.f.UsedExports, vibekill.ExportRef{ModulePath: mod, Name: orig, Span: treesitter.Span(p.path, nameNode)})
				foundAny = true
			})
		}
	}
	if !foundAny {
		p.f.Imports = append(p.f.Imports, vibekill.Import{ModulePath: mod, Span: span})
	}
}

func (p *parser) extractExportClause(stmt *gotreesitter.Node) {
	sourceNode := stmt.ChildByFieldName("source", p.lang)
	if sourceNode != nil {
		// A re-export looks like `export { a, b as c } from './x'` or
		// `export * from './x'`.
		spec := unquoteString(sourceNode.Text(p.src))
		if spec == "" {
			return
		}
		mod := resolveImport(p.path, spec, p.ctx)
		p.f.Imports = append(p.f.Imports, vibekill.Import{ModulePath: mod, Span: treesitter.Span(p.path, stmt)})
		if clause := treesitter.FindChild(stmt, p.lang, "export_clause"); clause != nil {
			p.specifiers(clause, "export_specifier", func(spec, nameNode *gotreesitter.Node, orig, outName string) {
				p.f.UsedExports = append(p.f.UsedExports, vibekill.ExportRef{ModulePath: mod, Name: orig, Span: treesitter.Span(p.path, nameNode)})
				if !p.f.Test {
					p.f.Exports = append(p.f.Exports, vibekill.Export{Name: outName, Kind: "reexport", Span: treesitter.Span(p.path, spec)})
				}
			})
		} else {
			p.f.UsedExports = append(p.f.UsedExports, vibekill.ExportRef{ModulePath: mod, Name: "*", Span: treesitter.Span(p.path, stmt)})
		}
		return
	}
	// A local export clause looks like `export { a, b as c }`.
	if clause := treesitter.FindChild(stmt, p.lang, "export_clause"); clause != nil {
		p.specifiers(clause, "export_specifier", func(_, nameNode *gotreesitter.Node, local, outName string) {
			p.exportedNames[local] = treesitter.Span(p.path, nameNode)
			if !p.f.Test {
				p.f.Exports = append(p.f.Exports, vibekill.Export{Name: outName, Kind: "export", Span: treesitter.Span(p.path, nameNode)})
			}
		})
	}
}

// specifiers calls fn for each import or export specifier of type typ under
// clause, with its name node, its name, and its alias, which is its name
// when it has none.
func (p *parser) specifiers(clause *gotreesitter.Node, typ string, fn func(spec, nameNode *gotreesitter.Node, name, alias string)) {
	treesitter.Walk(clause, func(n *gotreesitter.Node) bool {
		if n.Type(p.lang) != typ {
			return true
		}
		if nameNode := n.ChildByFieldName("name", p.lang); nameNode != nil {
			name, alias := nameNode.Text(p.src), nameNode.Text(p.src)
			if a := n.ChildByFieldName("alias", p.lang); a != nil {
				alias = a.Text(p.src)
			}
			fn(n, nameNode, name, alias)
		}
		return false
	})
}

func (p *parser) isDefaultExport(stmt *gotreesitter.Node) bool {
	for i := 0; i < stmt.ChildCount(); i++ {
		if stmt.Child(i).Text(p.src) == "default" {
			return true
		}
	}
	return false
}

func (p *parser) extractDefaultExport(stmt *gotreesitter.Node, doc *vibekill.CommentGroup) {
	if !p.f.Test {
		p.f.Exports = append(p.f.Exports, vibekill.Export{Name: "default", Kind: "default", Span: treesitter.Span(p.path, stmt)})
	}
	val := stmt.ChildByFieldName("value", p.lang)
	if val == nil {
		return
	}
	switch val.Type(p.lang) {
	case "arrow_function", "function_expression":
		fn := p.extractFuncNode(val, stmt, "default", "", treesitter.Span(p.path, stmt), doc, !p.f.Test)
		p.f.Funcs = append(p.f.Funcs, fn)
		p.f.Decls = append(p.f.Decls, vibekill.DeclSpan{Name: "default", Span: fn.Span})
	}
}

// extractTopDecl normalizes a top-level declaration (exported or unexported)
// into Funcs, Types, Exports, Decls and LocalKeys on p.f.
func (p *parser) extractTopDecl(decl, outer *gotreesitter.Node, doc *vibekill.CommentGroup, exported, isDefault bool) {
	isExp := func(name string) bool {
		if p.f.Test {
			return false
		}
		if exported {
			return true
		}
		_, ok := p.exportedNames[name]
		return ok
	}
	exportName := func(name string) string {
		if isDefault {
			return "default"
		}
		return name
	}

	switch decl.Type(p.lang) {
	case "function_declaration":
		nameNode := decl.ChildByFieldName("name", p.lang)
		if nameNode == nil {
			return
		}
		name := nameNode.Text(p.src)
		exp := isExp(name)
		fn := p.extractFuncNode(decl, outer, name, "", treesitter.Span(p.path, nameNode), doc, exp)
		p.f.Funcs = append(p.f.Funcs, fn)
		p.f.Decls = append(p.f.Decls, vibekill.DeclSpan{Name: name, Span: treesitter.Span(p.path, outer)})
		p.f.LocalKeys = append(p.f.LocalKeys, p.f.ModulePath+"."+name)
		if exported && !p.f.Test {
			p.f.Exports = append(p.f.Exports, vibekill.Export{Name: exportName(name), Kind: "func", Span: fn.NameSpan})
		}
	case "lexical_declaration", "variable_declaration":
		p.extractLexicalDecl(decl, outer, doc, exported, isExp)
	case "class_declaration", "abstract_class_declaration":
		p.extractClass(decl, outer, doc, exported, isDefault, isExp)
	case "interface_declaration":
		p.extractInterface(decl, outer, doc, exported, isExp)
	case "type_alias_declaration", "enum_declaration":
		nameNode := decl.ChildByFieldName("name", p.lang)
		if nameNode == nil {
			return
		}
		name := nameNode.Text(p.src)
		kind := "type"
		if decl.Type(p.lang) == "enum_declaration" {
			kind = "enum"
		}
		typ := &vibekill.Type{
			Name:       name,
			Kind:       kind,
			Span:       treesitter.Span(p.path, outer),
			NameSpan:   treesitter.Span(p.path, nameNode),
			Doc:        doc,
			Exported:   isExp(name),
			DeclIdents: p.g.Idents(decl, p.src),
		}
		p.addType(typ, exported, exportName(name), kind)
	}
}

func (p *parser) addType(typ *vibekill.Type, exported bool, exportName, kind string) {
	p.f.Types = append(p.f.Types, typ)
	p.f.Decls = append(p.f.Decls, vibekill.DeclSpan{Name: typ.Name, Span: typ.Span})
	if exported && !p.f.Test {
		p.f.Exports = append(p.f.Exports, vibekill.Export{Name: exportName, Kind: kind, Span: typ.NameSpan})
	}
}

func (p *parser) extractLexicalDecl(decl, outer *gotreesitter.Node, doc *vibekill.CommentGroup, exported bool, isExp func(string) bool) {
	firstName := ""
	for i := 0; i < decl.ChildCount(); i++ {
		c := decl.Child(i)
		if c.Type(p.lang) != "variable_declarator" {
			continue
		}
		nameNode := c.ChildByFieldName("name", p.lang)
		if nameNode == nil || nameNode.Type(p.lang) != "identifier" {
			continue
		}
		name := nameNode.Text(p.src)
		if firstName == "" {
			firstName = name
		}
		val := c.ChildByFieldName("value", p.lang)
		if val != nil && (val.Type(p.lang) == "arrow_function" || val.Type(p.lang) == "function_expression") {
			exp := isExp(name)
			fn := p.extractFuncNode(val, outer, name, "", treesitter.Span(p.path, nameNode), doc, exp)
			p.f.Funcs = append(p.f.Funcs, fn)
			p.f.LocalKeys = append(p.f.LocalKeys, p.f.ModulePath+"."+name)
			if exported && !p.f.Test {
				p.f.Exports = append(p.f.Exports, vibekill.Export{Name: name, Kind: "func", Span: fn.NameSpan})
			}
		} else if exported && !p.f.Test {
			p.f.Exports = append(p.f.Exports, vibekill.Export{Name: name, Kind: "var", Span: treesitter.Span(p.path, nameNode)})
		}
	}
	if firstName != "" {
		p.f.Decls = append(p.f.Decls, vibekill.DeclSpan{Name: firstName, Span: treesitter.Span(p.path, outer)})
	}
}

// extractClass normalizes a class declaration, counting fields (including
// constructor parameter properties), methods, and implemented interfaces.
func (p *parser) extractClass(decl, outer *gotreesitter.Node, doc *vibekill.CommentGroup, exported, isDefault bool, isExp func(string) bool) {
	nameNode := decl.ChildByFieldName("name", p.lang)
	if nameNode == nil {
		return
	}
	name := nameNode.Text(p.src)
	exp := isExp(name)

	var methods, impls, fields []string
	hasSuperclass := false
	if heritage := treesitter.FindChild(decl, p.lang, "class_heritage"); heritage != nil {
		treesitter.Walk(heritage, func(n *gotreesitter.Node) bool {
			if n.Type(p.lang) == "extends_clause" {
				hasSuperclass = true
				return false
			}
			if n.Type(p.lang) == "implements_clause" {
				for i := 0; i < n.ChildCount(); i++ {
					c := n.Child(i)
					switch c.Type(p.lang) {
					case "type_identifier":
						impls = append(impls, c.Text(p.src))
					case "generic_type":
						if tn := c.ChildByFieldName("name", p.lang); tn != nil {
							impls = append(impls, tn.Text(p.src))
						}
					}
				}
				return false
			}
			return true
		})
	}

	if body := decl.ChildByFieldName("body", p.lang); body != nil {
		for i := 0; i < body.ChildCount(); i++ {
			member := body.Child(i)
			switch member.Type(p.lang) {
			case "public_field_definition", "field_definition":
				if fn := member.ChildByFieldName("name", p.lang); fn != nil {
					fields = append(fields, fn.Text(p.src))
					p.f.LocalKeys = append(p.f.LocalKeys, "."+fn.Text(p.src))
				}
			case "method_definition":
				mNameNode := member.ChildByFieldName("name", p.lang)
				if mNameNode == nil {
					continue
				}
				mName := mNameNode.Text(p.src)
				if mName == "constructor" {
					fields = append(fields, p.constructorParamProps(member)...)
					continue
				}
				methods = append(methods, mName)
				p.f.LocalKeys = append(p.f.LocalKeys, "."+mName)
				mDoc := p.docFor(member)
				mExp := exp && !strings.HasPrefix(mName, "#") && !p.isPrivateMember(member)
				fn := p.extractFuncNode(member, member, mName, name, treesitter.Span(p.path, mNameNode), mDoc, mExp)
				p.f.Funcs = append(p.f.Funcs, fn)
				p.f.Decls = append(p.f.Decls, vibekill.DeclSpan{Name: fn.DeclName, Span: fn.Span})
			}
		}
	}

	typ := &vibekill.Type{
		Name:          name,
		Kind:          "class",
		Span:          treesitter.Span(p.path, outer),
		NameSpan:      treesitter.Span(p.path, nameNode),
		Doc:           doc,
		Exported:      exp,
		DeclIdents:    p.collectClassHeaderIdents(decl),
		Fields:        fields,
		Methods:       methods,
		Implements:    impls,
		HasSuperclass: hasSuperclass,
	}
	exName := name
	if isDefault {
		exName = "default"
	}
	// The class goes after its methods, so that Pass.declName finds a method first.
	p.addType(typ, exported, exName, "class")
}

// constructorParamProps returns the constructor parameters declared as
// fields with an accessibility modifier or readonly.
func (p *parser) constructorParamProps(ctor *gotreesitter.Node) []string {
	params := ctor.ChildByFieldName("parameters", p.lang)
	if params == nil {
		return nil
	}
	var out []string
	treesitter.Walk(params, func(c *gotreesitter.Node) bool {
		t := c.Type(p.lang)
		if t != "required_parameter" && t != "optional_parameter" {
			return true
		}
		for i := 0; i < c.ChildCount(); i++ {
			if ct := c.Child(i).Type(p.lang); ct == "accessibility_modifier" || ct == "readonly" {
				if pat := c.ChildByFieldName("pattern", p.lang); pat != nil {
					out = append(out, pat.Text(p.src))
				}
				break
			}
		}
		return false
	})
	return out
}

func (p *parser) isPrivateMember(member *gotreesitter.Node) bool {
	for i := 0; i < member.ChildCount(); i++ {
		c := member.Child(i)
		if c.Type(p.lang) == "accessibility_modifier" && c.Text(p.src) == "private" {
			return true
		}
	}
	return false
}

func (p *parser) collectClassHeaderIdents(decl *gotreesitter.Node) []string {
	var idents []string
	for i := 0; i < decl.ChildCount(); i++ {
		c := decl.Child(i)
		if c.Type(p.lang) == "class_body" {
			continue
		}
		idents = append(idents, p.g.Idents(c, p.src)...)
	}
	return idents
}

func (p *parser) extractInterface(decl, outer *gotreesitter.Node, doc *vibekill.CommentGroup, exported bool, isExp func(string) bool) {
	nameNode := decl.ChildByFieldName("name", p.lang)
	if nameNode == nil {
		return
	}
	name := nameNode.Text(p.src)
	var methods []string
	if body := decl.ChildByFieldName("body", p.lang); body != nil {
		treesitter.Walk(body, func(n *gotreesitter.Node) bool {
			if n.Type(p.lang) == "method_signature" {
				if mn := n.ChildByFieldName("name", p.lang); mn != nil {
					methods = append(methods, mn.Text(p.src))
				}
				return false
			}
			return true
		})
	}
	typ := &vibekill.Type{
		Name:       name,
		Kind:       "interface",
		Span:       treesitter.Span(p.path, outer),
		NameSpan:   treesitter.Span(p.path, nameNode),
		Doc:        doc,
		Exported:   isExp(name),
		DeclIdents: p.g.Idents(decl, p.src),
		Methods:    methods,
	}
	p.addType(typ, exported, name, "interface")
}

func (p *parser) collectNamespaceRefs(root *gotreesitter.Node) {
	if len(p.imports.namespace) == 0 {
		return
	}
	p.walkScoped(root, &treesitter.Scope{}, func(n *gotreesitter.Node, sc *treesitter.Scope) {
		if n.Type(p.lang) != "member_expression" {
			return
		}
		obj := n.ChildByFieldName("object", p.lang)
		prop := n.ChildByFieldName("property", p.lang)
		if obj != nil && prop != nil && obj.Type(p.lang) == "identifier" {
			ns := obj.Text(p.src)
			if !sc.Has(ns) {
				if mod, ok := p.imports.namespace[ns]; ok {
					p.f.UsedExports = append(p.f.UsedExports, vibekill.ExportRef{
						ModulePath: mod,
						Name:       prop.Text(p.src),
						Span:       treesitter.Span(p.path, n),
					})
				}
			}
		}
	})
}

func unquoteString(s string) string {
	if len(s) >= 2 && strings.IndexByte("'\"`", s[0]) >= 0 && s[len(s)-1] == s[0] {
		return s[1 : len(s)-1]
	}
	return s
}
