// Package typescript adapts TypeScript and TSX source files to vibekill's
// normalized IR using pure-Go Tree-sitter.
package typescript

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/odvcencio/gotreesitter"
	tsxgrammar "github.com/odvcencio/gotreesitter/grammars/tsx"
	tsgrammar "github.com/odvcencio/gotreesitter/grammars/typescript"

	"github.com/tsaarni/vibekill"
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
	case "node_modules", "dist", "build", "coverage", "testdata":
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

func getParser(ctx *vibekill.ParseContext, isTSX bool) (*gotreesitter.Language, *gotreesitter.Parser) {
	lang := tsLang
	key := "ts.parser"
	if isTSX {
		lang = tsxLang
		key = "tsx.parser"
	}
	if ctx != nil {
		if p, ok := ctx.Data[key].(*gotreesitter.Parser); ok {
			return lang, p
		}
	}
	p := gotreesitter.NewParser(lang)
	if ctx != nil {
		ctx.Data[key] = p
	}
	return lang, p
}

// Parse parses a TypeScript or TSX file with Tree-sitter and returns its normalized IR.
func (Language) Parse(filePath string, src []byte, ctx *vibekill.ParseContext) (*vibekill.File, error) {
	lang, parser := getParser(ctx, strings.HasSuffix(filePath, ".tsx"))
	tree, err := parser.Parse(src)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", filePath, err)
	}
	defer tree.Release()
	root := tree.RootNode()
	if root.HasError() {
		if errNode := firstError(root); errNode != nil {
			p := nodeSpan(filePath, errNode).Start
			return nil, fmt.Errorf("%s: syntax error", p)
		}
		return nil, fmt.Errorf("%s: syntax error", filePath)
	}

	modPath := normalizeModulePath(filePath)
	f := &vibekill.File{
		Path:        filePath,
		Lang:        "typescript",
		PackageName: moduleStem(filePath),
		ModulePath:  modPath,
		Test:        isTestFile(filePath),
		Span:        nodeSpan(filePath, root),
		Idents:      map[string]int{},
	}

	// Collect all comments and identifier counts in one walk.
	var rawComments []vibekill.Comment
	walk(root, func(n *gotreesitter.Node) bool {
		t := n.Type(lang)
		switch t {
		case "comment":
			raw := n.Text(src)
			text, isLine := vibekill.StripCommentText(raw)
			rawComments = append(rawComments, vibekill.Comment{
				Span:        nodeSpan(filePath, n),
				Raw:         raw,
				Text:        text,
				IsLine:      isLine,
				IsDirective: isTSDirective(raw),
			})
			return false
		case "identifier", "type_identifier", "property_identifier", "shorthand_property_identifier", "shorthand_property_identifier_pattern":
			f.Idents[n.Text(src)]++
		}
		return true
	})
	f.Comments = vibekill.GroupComments(src, rawComments)

	// Index standalone comment groups by their ending line for doc attachment.
	docByEndLine := map[int]*vibekill.CommentGroup{}
	for _, cg := range f.Comments {
		if vibekill.IsStandaloneComment(src, cg) {
			docByEndLine[cg.Span.End.Line] = cg
		}
	}
	docFor := func(n *gotreesitter.Node) *vibekill.CommentGroup {
		return docByEndLine[int(n.StartPoint().Row)]
	}

	// First pass: collect imports and named re-export / export clauses.
	imports := importIndex{
		named:     map[string]importedSym{},
		namespace: map[string]string{},
	}
	exportedNames := map[string]vibekill.Span{}
	for i := 0; i < root.ChildCount(); i++ {
		child := root.Child(i)
		switch child.Type(lang) {
		case "import_statement":
			extractImport(child, lang, filePath, src, ctx, f, &imports)
		case "export_statement":
			extractExportClause(child, lang, filePath, src, ctx, f, exportedNames)
		}
	}

	// Second pass: extract top-level functions, classes, interfaces, types, enums, and values.
	for i := 0; i < root.ChildCount(); i++ {
		child := root.Child(i)
		t := child.Type(lang)
		if t == "export_statement" {
			doc := docFor(child)
			decl := child.ChildByFieldName("declaration", lang)
			isDef := isDefaultExport(child, lang, src)
			if decl != nil {
				extractTopDecl(decl, child, lang, filePath, src, f, &imports, doc, docFor, true, isDef, exportedNames)
			} else if isDef {
				extractDefaultExport(child, lang, filePath, src, f, &imports, doc)
			}
			continue
		}
		extractTopDecl(child, child, lang, filePath, src, f, &imports, docFor(child), docFor, false, false, exportedNames)
	}

	// Collect namespace export references (e.g. ns.foo) with lexical scope tracking.
	collectNamespaceRefs(root, lang, filePath, src, &imports, f)

	// Collect TypeScript-specific syntactic idiom findings.
	collectIdioms(root, lang, filePath, src, f)

	return f, nil
}

type importedSym struct {
	mod  string
	name string
}

type importIndex struct {
	named     map[string]importedSym // localName -> {mod, origName}
	namespace map[string]string      // localName -> mod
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

func extractImport(stmt *gotreesitter.Node, lang *gotreesitter.Language, filePath string, src []byte, ctx *vibekill.ParseContext, f *vibekill.File, idx *importIndex) {
	sourceNode := stmt.ChildByFieldName("source", lang)
	if sourceNode == nil {
		return
	}
	spec := unquoteString(sourceNode.Text(src))
	if spec == "" {
		return
	}
	mod := resolveImport(filePath, spec, ctx)
	span := nodeSpan(filePath, stmt)

	clause := findChildByType(stmt, lang, "import_clause")
	if clause == nil {
		f.Imports = append(f.Imports, vibekill.Import{ModulePath: mod, Span: span})
		return
	}

	foundAny := false
	for i := 0; i < clause.ChildCount(); i++ {
		c := clause.Child(i)
		switch c.Type(lang) {
		case "identifier":
			local := c.Text(src)
			idx.named[local] = importedSym{mod: mod, name: "default"}
			f.Imports = append(f.Imports, vibekill.Import{ModulePath: mod, LocalName: local, ImportedName: "default", IsDefault: true, Span: span})
			f.UsedExports = append(f.UsedExports, vibekill.ExportRef{ModulePath: mod, Name: "default", Span: nodeSpan(filePath, c)})
			foundAny = true
		case "namespace_import":
			if id := findChildByType(c, lang, "identifier"); id != nil {
				local := id.Text(src)
				idx.namespace[local] = mod
				f.Imports = append(f.Imports, vibekill.Import{ModulePath: mod, LocalName: local, IsNamespace: true, Span: span})
				foundAny = true
			}
		case "named_imports":
			walk(c, func(n *gotreesitter.Node) bool {
				if n.Type(lang) != "import_specifier" {
					return true
				}
				nameNode := n.ChildByFieldName("name", lang)
				if nameNode == nil {
					return false
				}
				orig := nameNode.Text(src)
				local := orig
				if alias := n.ChildByFieldName("alias", lang); alias != nil {
					local = alias.Text(src)
				}
				idx.named[local] = importedSym{mod: mod, name: orig}
				f.Imports = append(f.Imports, vibekill.Import{ModulePath: mod, LocalName: local, ImportedName: orig, Span: nodeSpan(filePath, n)})
				f.UsedExports = append(f.UsedExports, vibekill.ExportRef{ModulePath: mod, Name: orig, Span: nodeSpan(filePath, nameNode)})
				foundAny = true
				return false
			})
		}
	}
	if !foundAny {
		f.Imports = append(f.Imports, vibekill.Import{ModulePath: mod, Span: span})
	}
}

func extractExportClause(stmt *gotreesitter.Node, lang *gotreesitter.Language, filePath string, src []byte, ctx *vibekill.ParseContext, f *vibekill.File, exportedNames map[string]vibekill.Span) {
	sourceNode := stmt.ChildByFieldName("source", lang)
	if sourceNode != nil {
		// Re-export: `export { a, b as c } from './x'` or `export * from './x'`
		spec := unquoteString(sourceNode.Text(src))
		if spec == "" {
			return
		}
		mod := resolveImport(filePath, spec, ctx)
		f.Imports = append(f.Imports, vibekill.Import{ModulePath: mod, Span: nodeSpan(filePath, stmt)})
		if clause := findChildByType(stmt, lang, "export_clause"); clause != nil {
			walk(clause, func(n *gotreesitter.Node) bool {
				if n.Type(lang) != "export_specifier" {
					return true
				}
				nameNode := n.ChildByFieldName("name", lang)
				if nameNode == nil {
					return false
				}
				orig := nameNode.Text(src)
				outName := orig
				if alias := n.ChildByFieldName("alias", lang); alias != nil {
					outName = alias.Text(src)
				}
				f.UsedExports = append(f.UsedExports, vibekill.ExportRef{ModulePath: mod, Name: orig, Span: nodeSpan(filePath, nameNode)})
				if !f.Test {
					f.Exports = append(f.Exports, vibekill.Export{Name: outName, Kind: "reexport", Span: nodeSpan(filePath, n)})
				}
				return false
			})
		} else {
			f.UsedExports = append(f.UsedExports, vibekill.ExportRef{ModulePath: mod, Name: "*", Span: nodeSpan(filePath, stmt)})
		}
		return
	}
	// Local export clause: `export { a, b as c }`
	if clause := findChildByType(stmt, lang, "export_clause"); clause != nil {
		walk(clause, func(n *gotreesitter.Node) bool {
			if n.Type(lang) != "export_specifier" {
				return true
			}
			nameNode := n.ChildByFieldName("name", lang)
			if nameNode == nil {
				return false
			}
			local := nameNode.Text(src)
			outName := local
			if alias := n.ChildByFieldName("alias", lang); alias != nil {
				outName = alias.Text(src)
			}
			exportedNames[local] = nodeSpan(filePath, nameNode)
			if !f.Test {
				f.Exports = append(f.Exports, vibekill.Export{Name: outName, Kind: "export", Span: nodeSpan(filePath, nameNode)})
			}
			return false
		})
	}
}

func isDefaultExport(stmt *gotreesitter.Node, lang *gotreesitter.Language, src []byte) bool {
	for i := 0; i < stmt.ChildCount(); i++ {
		if stmt.Child(i).Text(src) == "default" {
			return true
		}
	}
	return false
}

func extractDefaultExport(stmt *gotreesitter.Node, lang *gotreesitter.Language, filePath string, src []byte, f *vibekill.File, imports *importIndex, doc *vibekill.CommentGroup) {
	if !f.Test {
		f.Exports = append(f.Exports, vibekill.Export{Name: "default", Kind: "default", Span: nodeSpan(filePath, stmt)})
	}
	val := stmt.ChildByFieldName("value", lang)
	if val == nil {
		return
	}
	switch val.Type(lang) {
	case "arrow_function", "function_expression":
		fn := extractFuncNode(val, stmt, "default", "", nodeSpan(filePath, stmt), lang, filePath, src, f, imports, doc, !f.Test)
		f.Funcs = append(f.Funcs, fn)
		f.Decls = append(f.Decls, vibekill.DeclSpan{Name: "default", Span: fn.Span})
	}
}

// extractTopDecl normalizes a top-level declaration (exported or unexported)
// into Funcs, Types, Exports, Decls and LocalKeys on f.
func extractTopDecl(decl, outer *gotreesitter.Node, lang *gotreesitter.Language, filePath string, src []byte, f *vibekill.File, imports *importIndex, doc *vibekill.CommentGroup, docFor func(*gotreesitter.Node) *vibekill.CommentGroup, exported, isDefault bool, exportedNames map[string]vibekill.Span) {
	isExp := func(name string) bool {
		if f.Test {
			return false
		}
		if exported {
			return true
		}
		_, ok := exportedNames[name]
		return ok
	}
	exportName := func(name string) string {
		if isDefault {
			return "default"
		}
		return name
	}

	switch decl.Type(lang) {
	case "function_declaration":
		nameNode := decl.ChildByFieldName("name", lang)
		if nameNode == nil {
			return
		}
		name := nameNode.Text(src)
		exp := isExp(name)
		fn := extractFuncNode(decl, outer, name, "", nodeSpan(filePath, nameNode), lang, filePath, src, f, imports, doc, exp)
		f.Funcs = append(f.Funcs, fn)
		f.Decls = append(f.Decls, vibekill.DeclSpan{Name: name, Span: nodeSpan(filePath, outer)})
		f.LocalKeys = append(f.LocalKeys, f.ModulePath+"."+name)
		if exported && !f.Test {
			f.Exports = append(f.Exports, vibekill.Export{Name: exportName(name), Kind: "func", Span: fn.NameSpan})
		}
	case "lexical_declaration", "variable_declaration":
		extractLexicalDecl(decl, outer, lang, filePath, src, f, imports, doc, exported, isExp)
	case "class_declaration", "abstract_class_declaration":
		extractClass(decl, outer, lang, filePath, src, f, imports, doc, docFor, exported, isDefault, isExp)
	case "interface_declaration":
		extractInterface(decl, outer, lang, filePath, src, f, doc, exported, isExp)
	case "type_alias_declaration", "enum_declaration":
		nameNode := decl.ChildByFieldName("name", lang)
		if nameNode == nil {
			return
		}
		name := nameNode.Text(src)
		kind := "type"
		if decl.Type(lang) == "enum_declaration" {
			kind = "enum"
		}
		typ := &vibekill.Type{
			Name:       name,
			Kind:       kind,
			Span:       nodeSpan(filePath, outer),
			NameSpan:   nodeSpan(filePath, nameNode),
			Doc:        doc,
			Exported:   isExp(name),
			DeclIdents: collectIdents(decl, lang, src),
		}
		f.Types = append(f.Types, typ)
		f.Decls = append(f.Decls, vibekill.DeclSpan{Name: name, Span: typ.Span})
		if exported && !f.Test {
			f.Exports = append(f.Exports, vibekill.Export{Name: exportName(name), Kind: kind, Span: typ.NameSpan})
		}
	}
}

func extractLexicalDecl(decl, outer *gotreesitter.Node, lang *gotreesitter.Language, filePath string, src []byte, f *vibekill.File, imports *importIndex, doc *vibekill.CommentGroup, exported bool, isExp func(string) bool) {
	firstName := ""
	for i := 0; i < decl.ChildCount(); i++ {
		c := decl.Child(i)
		if c.Type(lang) != "variable_declarator" {
			continue
		}
		nameNode := c.ChildByFieldName("name", lang)
		if nameNode == nil || nameNode.Type(lang) != "identifier" {
			continue
		}
		name := nameNode.Text(src)
		if firstName == "" {
			firstName = name
		}
		val := c.ChildByFieldName("value", lang)
		if val != nil && (val.Type(lang) == "arrow_function" || val.Type(lang) == "function_expression") {
			exp := isExp(name)
			fn := extractFuncNode(val, outer, name, "", nodeSpan(filePath, nameNode), lang, filePath, src, f, imports, doc, exp)
			f.Funcs = append(f.Funcs, fn)
			f.LocalKeys = append(f.LocalKeys, f.ModulePath+"."+name)
			if exported && !f.Test {
				f.Exports = append(f.Exports, vibekill.Export{Name: name, Kind: "func", Span: fn.NameSpan})
			}
		} else if exported && !f.Test {
			f.Exports = append(f.Exports, vibekill.Export{Name: name, Kind: "var", Span: nodeSpan(filePath, nameNode)})
		}
	}
	if firstName != "" {
		f.Decls = append(f.Decls, vibekill.DeclSpan{Name: firstName, Span: nodeSpan(filePath, outer)})
	}
}

// extractClass normalizes a class declaration, counting fields (including
// constructor parameter properties), methods, and implemented interfaces.
func extractClass(decl, outer *gotreesitter.Node, lang *gotreesitter.Language, filePath string, src []byte, f *vibekill.File, imports *importIndex, doc *vibekill.CommentGroup, docFor func(*gotreesitter.Node) *vibekill.CommentGroup, exported, isDefault bool, isExp func(string) bool) {
	nameNode := decl.ChildByFieldName("name", lang)
	if nameNode == nil {
		return
	}
	name := nameNode.Text(src)
	exp := isExp(name)

	var methods, impls []string
	fieldCount := 0
	if heritage := findChildByType(decl, lang, "class_heritage"); heritage != nil {
		walk(heritage, func(n *gotreesitter.Node) bool {
			if n.Type(lang) == "implements_clause" {
				for i := 0; i < n.ChildCount(); i++ {
					c := n.Child(i)
					switch c.Type(lang) {
					case "type_identifier":
						impls = append(impls, c.Text(src))
					case "generic_type":
						if tn := c.ChildByFieldName("name", lang); tn != nil {
							impls = append(impls, tn.Text(src))
						}
					}
				}
				return false
			}
			return true
		})
	}

	if body := decl.ChildByFieldName("body", lang); body != nil {
		for i := 0; i < body.ChildCount(); i++ {
			member := body.Child(i)
			switch member.Type(lang) {
			case "public_field_definition", "field_definition":
				fieldCount++
				if fn := member.ChildByFieldName("name", lang); fn != nil {
					f.LocalKeys = append(f.LocalKeys, "."+fn.Text(src))
				}
			case "method_definition":
				mNameNode := member.ChildByFieldName("name", lang)
				if mNameNode == nil {
					continue
				}
				mName := mNameNode.Text(src)
				if mName == "constructor" {
					fieldCount += countConstructorParamProps(member, lang)
					continue
				}
				methods = append(methods, mName)
				f.LocalKeys = append(f.LocalKeys, "."+mName)
				mDoc := docFor(member)
				mExp := exp && !strings.HasPrefix(mName, "#") && !isPrivateMember(member, lang, src)
				fn := extractFuncNode(member, member, mName, name, nodeSpan(filePath, mNameNode), lang, filePath, src, f, imports, mDoc, mExp)
				f.Funcs = append(f.Funcs, fn)
			}
		}
	}

	typ := &vibekill.Type{
		Name:       name,
		Kind:       "class",
		Span:       nodeSpan(filePath, outer),
		NameSpan:   nodeSpan(filePath, nameNode),
		Doc:        doc,
		Exported:   exp,
		DeclIdents: collectClassHeaderIdents(decl, lang, src),
		FieldCount: fieldCount,
		Methods:    methods,
		Implements: impls,
	}
	f.Types = append(f.Types, typ)
	f.Decls = append(f.Decls, vibekill.DeclSpan{Name: name, Span: typ.Span})
	if exported && !f.Test {
		exName := name
		if isDefault {
			exName = "default"
		}
		f.Exports = append(f.Exports, vibekill.Export{Name: exName, Kind: "class", Span: typ.NameSpan})
	}
}

func countConstructorParamProps(ctor *gotreesitter.Node, lang *gotreesitter.Language) int {
	params := ctor.ChildByFieldName("parameters", lang)
	if params == nil {
		return 0
	}
	n := 0
	walk(params, func(c *gotreesitter.Node) bool {
		t := c.Type(lang)
		if t == "required_parameter" || t == "optional_parameter" {
			for i := 0; i < c.ChildCount(); i++ {
				ct := c.Child(i).Type(lang)
				if ct == "accessibility_modifier" || ct == "readonly" {
					n++
					return false
				}
			}
			return false
		}
		return true
	})
	return n
}

func isPrivateMember(member *gotreesitter.Node, lang *gotreesitter.Language, src []byte) bool {
	for i := 0; i < member.ChildCount(); i++ {
		c := member.Child(i)
		if c.Type(lang) == "accessibility_modifier" && c.Text(src) == "private" {
			return true
		}
	}
	return false
}

func collectClassHeaderIdents(decl *gotreesitter.Node, lang *gotreesitter.Language, src []byte) []string {
	var idents []string
	for i := 0; i < decl.ChildCount(); i++ {
		c := decl.Child(i)
		if c.Type(lang) == "class_body" {
			continue
		}
		idents = append(idents, collectIdents(c, lang, src)...)
	}
	return idents
}

func extractInterface(decl, outer *gotreesitter.Node, lang *gotreesitter.Language, filePath string, src []byte, f *vibekill.File, doc *vibekill.CommentGroup, exported bool, isExp func(string) bool) {
	nameNode := decl.ChildByFieldName("name", lang)
	if nameNode == nil {
		return
	}
	name := nameNode.Text(src)
	var methods []string
	if body := decl.ChildByFieldName("body", lang); body != nil {
		walk(body, func(n *gotreesitter.Node) bool {
			if n.Type(lang) == "method_signature" {
				if mn := n.ChildByFieldName("name", lang); mn != nil {
					methods = append(methods, mn.Text(src))
				}
				return false
			}
			return true
		})
	}
	typ := &vibekill.Type{
		Name:       name,
		Kind:       "interface",
		Span:       nodeSpan(filePath, outer),
		NameSpan:   nodeSpan(filePath, nameNode),
		Doc:        doc,
		Exported:   isExp(name),
		DeclIdents: collectIdents(decl, lang, src),
		Methods:    methods,
	}
	f.Types = append(f.Types, typ)
	f.Decls = append(f.Decls, vibekill.DeclSpan{Name: name, Span: typ.Span})
	if exported && !f.Test {
		f.Exports = append(f.Exports, vibekill.Export{Name: name, Kind: "interface", Span: typ.NameSpan})
	}
}

func collectNamespaceRefs(root *gotreesitter.Node, lang *gotreesitter.Language, filePath string, src []byte, imports *importIndex, f *vibekill.File) {
	if len(imports.namespace) == 0 {
		return
	}
	walkScoped(root, lang, src, &scope{}, func(n *gotreesitter.Node, sc *scope) {
		if n.Type(lang) != "member_expression" {
			return
		}
		obj := n.ChildByFieldName("object", lang)
		prop := n.ChildByFieldName("property", lang)
		if obj != nil && prop != nil && obj.Type(lang) == "identifier" {
			ns := obj.Text(src)
			if !sc.has(ns) {
				if mod, ok := imports.namespace[ns]; ok {
					f.UsedExports = append(f.UsedExports, vibekill.ExportRef{
						ModulePath: mod,
						Name:       prop.Text(src),
						Span:       nodeSpan(filePath, n),
					})
				}
			}
		}
	})
}

func unquoteString(s string) string {
	if len(s) >= 2 && (s[0] == '\'' || s[0] == '"' || s[0] == '`') && s[len(s)-1] == s[0] {
		return s[1 : len(s)-1]
	}
	return s
}

func nodeSpan(filePath string, n *gotreesitter.Node) vibekill.Span {
	sp := n.StartPoint()
	ep := n.EndPoint()
	return vibekill.Span{
		Start: vibekill.Pos{File: filePath, Line: int(sp.Row) + 1, Column: int(sp.Column) + 1, Offset: int(n.StartByte())},
		End:   vibekill.Pos{File: filePath, Line: int(ep.Row) + 1, Column: int(ep.Column) + 1, Offset: int(n.EndByte())},
	}
}

func firstError(n *gotreesitter.Node) *gotreesitter.Node {
	if n.IsError() || n.IsMissing() {
		return n
	}
	for i := 0; i < n.ChildCount(); i++ {
		c := n.Child(i)
		if c.HasError() || c.IsError() || c.IsMissing() {
			if found := firstError(c); found != nil {
				return found
			}
		}
	}
	return nil
}

func walk(n *gotreesitter.Node, fn func(*gotreesitter.Node) bool) {
	if n == nil || !fn(n) {
		return
	}
	for i := 0; i < n.ChildCount(); i++ {
		walk(n.Child(i), fn)
	}
}

func findChildByType(n *gotreesitter.Node, lang *gotreesitter.Language, typ string) *gotreesitter.Node {
	for i := 0; i < n.ChildCount(); i++ {
		c := n.Child(i)
		if c.Type(lang) == typ {
			return c
		}
	}
	return nil
}

func collectIdents(n *gotreesitter.Node, lang *gotreesitter.Language, src []byte) []string {
	var idents []string
	walk(n, func(c *gotreesitter.Node) bool {
		t := c.Type(lang)
		if t == "arrow_function" || t == "function_expression" {
			return false
		}
		switch t {
		case "identifier", "type_identifier", "property_identifier", "shorthand_property_identifier",
			"true", "false", "null", "undefined":
			idents = append(idents, c.Text(src))
		}
		return true
	})
	return idents
}
