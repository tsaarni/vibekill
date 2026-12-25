// Package java adapts Java source files to vibekill's normalized IR using
// pure-Go Tree-sitter.
package java

import (
	"path/filepath"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/odvcencio/gotreesitter"
	javagrammar "github.com/odvcencio/gotreesitter/grammars/java"

	"github.com/tsaarni/vibekill"
	"github.com/tsaarni/vibekill/lang/internal/treesitter"
)

var javaLang = javagrammar.Language()

// Language implements vibekill.Language for Java source files.
type Language struct{ treesitter.SlashComments }

// New returns a Java language adapter.
func New() Language { return Language{} }

// Name returns "java".
func (Language) Name() string { return "java" }

// Aliases returns alternate CLI names for Java.
func (Language) Aliases() []string { return nil }

// MatchFile reports whether path is a Java source file.
func (Language) MatchFile(path string) bool { return strings.HasSuffix(path, ".java") }

// Compiled returns false, because compiled Java is not source code.
func (Language) Compiled(string, []string) bool { return false }

// SkipDir reports whether directory name should be skipped for Java trees.
func (Language) SkipDir(name string) bool {
	switch name {
	case "target", "build", "testdata", "node_modules":
		return true
	}
	return false
}

// Caps returns Java's language capabilities and conventions.
func (Language) Caps() vibekill.Capabilities {
	return vibekill.Capabilities{
		HasPackageDoc:           false,
		PackageScoped:           true,
		DocRequiresNamePrefix:   false,
		FileScopedUnexported:    true,
		SingleUsePrivateMethods: true,
		RepoScopedInterfaces:    true,
		InterfaceMethods:        interfaceMethods,
		GenericPackages:         genericPackages,
	}
}

var interfaceMethods = map[string]bool{
	"call": true, "clone": true, "close": true, "compareTo": true, "equals": true,
	"hashCode": true, "iterator": true, "main": true, "run": true, "toString": true,
}

var genericPackages = map[string]bool{
	"java.nio.file.Files": true, "java.nio.file.Path": true, "java.nio.file.Paths": true,
	"java.time.Duration": true, "java.time.Instant": true, "java.time.LocalDate": true,
	"java.time.LocalDateTime": true, "java.util.ArrayList": true, "java.util.Arrays": true,
	"java.util.Collections": true, "java.util.HashMap": true, "java.util.HashSet": true,
	"java.util.List": true, "java.util.Map": true, "java.util.Objects": true,
	"java.util.Optional": true, "java.util.Set": true, "java.util.stream.Collectors": true,
}

// parser holds one Java file while it is parsed.
type parser struct {
	lang          *gotreesitter.Language
	path          string
	src           []byte
	f             *vibekill.File
	imports       importIndex
	docFor        func(*gotreesitter.Node) *vibekill.CommentGroup
	fieldComments func(*gotreesitter.Node) []*vibekill.CommentGroup
	public        bool
}

// Parse reads a Java file into the common form that the checks use for all
// languages. It returns an error if the syntax is not valid.
func (Language) Parse(filePath string, src []byte, ctx *vibekill.ParseContext) (*vibekill.File, error) {
	tree, err := treesitter.Parse(filePath, src, ctx, "java.parser", javaLang)
	if err != nil {
		return nil, err
	}
	defer tree.Release()
	root := tree.RootNode()

	p := &parser{lang: javaLang, path: filePath, src: src}
	pkgPath := p.extractPackageName(root)
	modPath := pkgPath
	pkgShort := pkgPath
	if modPath == "" {
		modPath = filepath.ToSlash(filepath.Clean(filepath.Dir(filePath)))
		pkgShort = filepath.Base(filepath.Dir(filePath))
	} else if i := strings.LastIndex(pkgPath, "."); i >= 0 {
		pkgShort = pkgPath[i+1:]
	}

	f := &vibekill.File{
		Path:        filePath,
		Lang:        "java",
		PackageName: pkgShort,
		ModulePath:  modPath,
		Test:        isTestFile(filePath),
		Span:        treesitter.Span(filePath, root),
		Idents:      map[string]int{},
	}
	p.f = f
	p.public = !f.Test

	p.f.Comments = javaGrammar.Comments(root, p.path, p.src, readComment, p.f.Idents)
	p.docFor = treesitter.DocIndex(src, f.Comments)
	p.fieldComments = treesitter.FieldComments(src, f.Comments)

	// The first pass collects the imports.
	p.imports = importIndex{
		types:         map[string]string{},
		staticMembers: map[string]string{},
	}
	for i := 0; i < root.ChildCount(); i++ {
		child := root.Child(i)
		if child.Type(p.lang) == "import_declaration" {
			p.extractImport(child)
		}
	}

	// The second pass extracts the top-level type declarations and their nested
	// members.
	for i := 0; i < root.ChildCount(); i++ {
		p.extractTypeDecl(root.Child(i), "", true, true)
	}

	// The last pass collects the idiom findings of Java.
	p.collectIdioms(root)

	for i, im := range f.Imports {
		f.Imports[i].Library = library(im.ModulePath)
	}
	return f, nil
}

func library(pkg string) string {
	names := strings.SplitN(pkg, ".", 3)
	return strings.Join(names[:min(2, len(names))], ".")
}

// importIndex holds the names that the imports of a file bring into scope.
type importIndex struct {
	types         map[string]string
	staticMembers map[string]string
}

func isTestFile(p string) bool {
	slashed := filepath.ToSlash(p)
	if strings.Contains(slashed, "/src/test/") || strings.HasPrefix(slashed, "src/test/") {
		return true
	}
	base := filepath.Base(p)
	if strings.HasPrefix(base, "Test") && strings.HasSuffix(base, ".java") {
		return true
	}
	for _, suffix := range []string{"Test.java", "Tests.java", "IT.java", "Spec.java"} {
		if strings.HasSuffix(base, suffix) {
			return true
		}
	}
	return false
}

func readComment(raw string) vibekill.Comment {
	c := treesitter.SlashComment(raw)
	c.IsDirective = isDirective(c.Text)
	return c
}

func isDirective(text string) bool {
	lower := strings.ToLower(strings.TrimSpace(text))
	for _, prefix := range []string{
		"checkstyle:", "nopmd", "nosonar", "noinspection", "@formatter:", "formatter:",
	} {
		if strings.HasPrefix(lower, prefix) {
			return true
		}
	}
	return false
}

func (p *parser) extractPackageName(root *gotreesitter.Node) string {
	for i := 0; i < root.ChildCount(); i++ {
		c := root.Child(i)
		if c.Type(p.lang) != "package_declaration" {
			continue
		}
		for j := 0; j < c.ChildCount(); j++ {
			gc := c.Child(j)
			if t := gc.Type(p.lang); t == "scoped_identifier" || t == "identifier" {
				return gc.Text(p.src)
			}
		}
	}
	return ""
}

func (p *parser) extractImport(stmt *gotreesitter.Node) {
	f := p.f
	isStatic := false
	isWildcard := false
	var targetNode *gotreesitter.Node
	for i := 0; i < stmt.ChildCount(); i++ {
		c := stmt.Child(i)
		switch c.Type(p.lang) {
		case "scoped_identifier", "identifier":
			targetNode = c
		case "asterisk":
			isWildcard = true
		default:
			if c.Text(p.src) == "static" {
				isStatic = true
			}
		}
	}
	if targetNode == nil {
		return
	}
	target := targetNode.Text(p.src)
	span := treesitter.Span(p.path, stmt)

	switch {
	case !isStatic && isWildcard && !hasType(target):
		// This case handles import com.example.foo.*;
		f.Imports = append(f.Imports, vibekill.Import{
			ModulePath:  target,
			IsNamespace: true,
			Span:        span,
		})
		f.UsedExports = append(f.UsedExports, vibekill.ExportRef{
			ModulePath: target,
			Name:       "*",
			Span:       span,
		})
	case !isStatic && isWildcard:
		// This case handles import com.example.foo.Bar.*, which imports the
		// nested types of Bar.
		pkg, typeName, _ := splitType(target)
		f.Imports = append(f.Imports, vibekill.Import{
			ModulePath:   pkg,
			LocalName:    typeName,
			ImportedName: typeName,
			IsNamespace:  true,
			Span:         span,
		})
		f.UsedExports = append(f.UsedExports, vibekill.ExportRef{
			ModulePath: pkg,
			Name:       typeName,
			Span:       treesitter.Span(p.path, targetNode),
		})
	case !isStatic && !isWildcard:
		// This case handles import com.example.foo.Bar and
		// import com.example.foo.Bar.Nested.
		pkg, typeName, ok := splitType(target)
		if !ok {
			return
		}
		_, name, _ := splitLastDot(target)
		p.imports.types[name] = target
		f.Imports = append(f.Imports, vibekill.Import{
			ModulePath:   pkg,
			LocalName:    name,
			ImportedName: typeName,
			Span:         span,
		})
		f.UsedExports = append(f.UsedExports, vibekill.ExportRef{
			ModulePath: pkg,
			Name:       typeName,
			Span:       treesitter.Span(p.path, targetNode),
		})
	case isStatic && isWildcard:
		// This case handles import static com.example.foo.Bar.*;
		pkg, typeName, ok := splitType(target)
		if !ok {
			return
		}
		f.Imports = append(f.Imports, vibekill.Import{
			ModulePath:   pkg,
			LocalName:    typeName,
			ImportedName: typeName,
			IsNamespace:  true,
			Span:         span,
		})
		f.UsedExports = append(f.UsedExports, vibekill.ExportRef{
			ModulePath: pkg,
			Name:       typeName,
			Span:       treesitter.Span(p.path, targetNode),
		})
	case isStatic && !isWildcard:
		// This case handles import static com.example.foo.Bar.baz;
		typeFQN, memberName, ok := splitLastDot(target)
		if !ok {
			return
		}
		p.imports.staticMembers[memberName] = target
		pkg, typeName, ok := splitType(typeFQN)
		if !ok {
			return
		}
		f.Imports = append(f.Imports, vibekill.Import{
			ModulePath:   pkg,
			LocalName:    memberName,
			ImportedName: typeName,
			Span:         span,
		})
		f.UsedExports = append(f.UsedExports, vibekill.ExportRef{
			ModulePath: pkg,
			Name:       typeName,
			Span:       treesitter.Span(p.path, targetNode),
		})
	}
}

func splitType(s string) (pkg, typ string, ok bool) {
	names := strings.Split(s, ".")
	i := slices.IndexFunc(names, startsUpper)
	if i < 0 {
		return splitLastDot(s)
	}
	if i == 0 {
		return "", "", false
	}
	return strings.Join(names[:i], "."), names[i], true
}

func hasType(s string) bool {
	return slices.ContainsFunc(strings.Split(s, "."), startsUpper)
}

func startsUpper(name string) bool {
	r, _ := utf8.DecodeRuneInString(name)
	return unicode.IsUpper(r)
}

func splitLastDot(s string) (prefix, last string, ok bool) {
	i := strings.LastIndex(s, ".")
	if i <= 0 || i == len(s)-1 {
		return "", "", false
	}
	return s[:i], s[i+1:], true
}

func (p *parser) extractTypeDecl(decl *gotreesitter.Node, outerName string, outerExported, topLevel bool) {
	t := decl.Type(p.lang)
	switch t {
	case "class_declaration", "interface_declaration", "enum_declaration", "record_declaration", "annotation_type_declaration":
	default:
		return
	}

	nameNode := decl.ChildByFieldName("name", p.lang)
	if nameNode == nil {
		return
	}
	simpleName := nameNode.Text(p.src)
	fullName := simpleName
	if outerName != "" {
		fullName = outerName + "." + simpleName
	}

	isPub := p.hasModifier(decl, "public")
	// Members of an interface are implicitly public unless marked private.
	if !topLevel && outerExported && !p.hasModifier(decl, "private") {
		if parent := decl.Parent(); parent != nil && parent.Type(p.lang) == "interface_body" {
			isPub = true
		}
	}
	exported := p.public && outerExported && isPub
	doc := p.docFor(decl)

	var kind string
	switch t {
	case "class_declaration", "record_declaration":
		kind = "class"
	case "interface_declaration":
		kind = "interface"
	case "enum_declaration":
		kind = "enum"
	case "annotation_type_declaration":
		kind = "type"
	}

	var bases []string
	if super := decl.ChildByFieldName("superclass", p.lang); super != nil {
		bases = []string{treesitter.PlainName(strings.TrimPrefix(super.Text(p.src), "extends"))}
	}
	impls := p.extractSuperInterfaces(decl)
	var fields []vibekill.Field
	if t == "record_declaration" {
		fields = p.recordComponents(decl, exported)
	}

	var methods []string
	body := decl.ChildByFieldName("body", p.lang)
	isInterface := t == "interface_declaration"
	if body != nil {
		p.extractBodyMembers(body, fullName, exported, isInterface, &fields, &methods)
	}

	typ := &vibekill.Type{
		Name:       fullName,
		Kind:       kind,
		Span:       treesitter.Span(p.path, decl),
		NameSpan:   treesitter.Span(p.path, nameNode),
		Doc:        doc,
		Exported:   exported,
		DeclIdents: p.collectTypeHeaderIdents(decl),
		Fields:     fields,
		Methods:    methods,
		Implements: impls,
		Bases:      bases,
	}
	f := p.f
	f.Types = append(f.Types, typ)
	// The type DeclSpan goes after the DeclSpans of its methods and nested
	// types, so that Pass.declName matches the innermost declaration first.
	f.Decls = append(f.Decls, vibekill.DeclSpan{Name: fullName, Span: typ.Span})
	if topLevel && exported {
		f.Exports = append(f.Exports, vibekill.Export{Name: simpleName, Kind: kind, Span: typ.NameSpan})
	}
}

func (p *parser) extractBodyMembers(body *gotreesitter.Node, typeName string, typeExported, isInterface bool, fields *[]vibekill.Field, methods *[]string) {
	f := p.f
	for i := 0; i < body.ChildCount(); i++ {
		member := body.Child(i)
		switch member.Type(p.lang) {
		case "enum_body_declarations":
			p.extractBodyMembers(member, typeName, typeExported, false, fields, methods)
		case "field_declaration":
			comments := p.fieldComments(member)
			for _, name := range p.variableNames(member) {
				*fields = append(*fields, vibekill.Field{Name: name, Exported: typeExported && p.hasModifier(member, "public"), Comments: comments})
			}
		case "method_declaration":
			mNameNode := member.ChildByFieldName("name", p.lang)
			if mNameNode == nil {
				continue
			}
			mName := mNameNode.Text(p.src)
			*methods = append(*methods, mName)
			f.LocalKeys = append(f.LocalKeys, "."+mName, f.ModulePath+"."+typeName+"."+mName)
			fn := p.extractMethod(member, typeName, typeExported, isInterface)
			f.Funcs = append(f.Funcs, fn)
			f.Decls = append(f.Decls, vibekill.DeclSpan{Name: fn.DeclName, Span: fn.Span})
			if f.Test && slices.ContainsFunc([]string{"Test", "ParameterizedTest", "RepeatedTest"}, func(a string) bool { return p.hasAnnotation(member, a) }) {
				f.Tests = append(f.Tests, vibekill.Test{Name: fn.DeclName, Span: fn.Span, Doc: fn.Doc})
			}
		case "class_declaration", "interface_declaration", "enum_declaration", "record_declaration", "annotation_type_declaration":
			p.extractTypeDecl(member, typeName, typeExported, false)
		}
	}
}

func (p *parser) variableNames(field *gotreesitter.Node) []string {
	var out []string
	for i := 0; i < field.ChildCount(); i++ {
		if c := field.Child(i); c.Type(p.lang) == "variable_declarator" {
			if nameNode := c.ChildByFieldName("name", p.lang); nameNode != nil {
				out = append(out, nameNode.Text(p.src))
				p.f.LocalKeys = append(p.f.LocalKeys, "."+nameNode.Text(p.src))
			}
		}
	}
	return out
}

func (p *parser) recordComponents(decl *gotreesitter.Node, exported bool) []vibekill.Field {
	var out []vibekill.Field
	if params := decl.ChildByFieldName("parameters", p.lang); params != nil {
		for i := 0; i < params.ChildCount(); i++ {
			if c := params.Child(i); c.Type(p.lang) == "formal_parameter" {
				if name := c.ChildByFieldName("name", p.lang); name != nil {
					out = append(out, vibekill.Field{Name: name.Text(p.src), Exported: exported, Comments: p.fieldComments(c)})
				}
			}
		}
	}
	return out
}

func (p *parser) extractSuperInterfaces(decl *gotreesitter.Node) []string {
	ifaces := decl.ChildByFieldName("interfaces", p.lang)
	if ifaces == nil {
		return nil
	}
	var out []string
	treesitter.Walk(ifaces, func(n *gotreesitter.Node) bool {
		switch n.Type(p.lang) {
		case "type_identifier":
			out = append(out, n.Text(p.src))
			return false
		case "scoped_type_identifier":
			// The simple interface name is the last type_identifier.
			for i := n.ChildCount() - 1; i >= 0; i-- {
				if c := n.Child(i); c.Type(p.lang) == "type_identifier" {
					out = append(out, c.Text(p.src))
					break
				}
			}
			return false
		case "generic_type":
			for i := 0; i < n.ChildCount(); i++ {
				c := n.Child(i)
				switch c.Type(p.lang) {
				case "type_identifier":
					out = append(out, c.Text(p.src))
					return false
				case "scoped_type_identifier":
					for j := c.ChildCount() - 1; j >= 0; j-- {
						if gc := c.Child(j); gc.Type(p.lang) == "type_identifier" {
							out = append(out, gc.Text(p.src))
							return false
						}
					}
					return false
				}
			}
			return false
		}
		return true
	})
	return out
}

func (p *parser) hasModifier(decl *gotreesitter.Node, mod string) bool {
	mods := treesitter.FindChild(decl, p.lang, "modifiers")
	if mods == nil {
		return false
	}
	for i := 0; i < mods.ChildCount(); i++ {
		c := mods.Child(i)
		if !c.IsNamed() && c.Text(p.src) == mod {
			return true
		}
	}
	return false
}

func (p *parser) hasAnnotation(decl *gotreesitter.Node, name string) bool {
	mods := treesitter.FindChild(decl, p.lang, "modifiers")
	if mods == nil {
		return false
	}
	for i := 0; i < mods.ChildCount(); i++ {
		c := mods.Child(i)
		if t := c.Type(p.lang); t == "marker_annotation" || t == "annotation" {
			if an := c.ChildByFieldName("name", p.lang); an != nil && annotationSimpleName(an.Text(p.src)) == name {
				return true
			}
		}
	}
	return false
}

func annotationSimpleName(s string) string {
	if i := strings.LastIndex(s, "."); i >= 0 {
		return s[i+1:]
	}
	return s
}

func (p *parser) collectTypeHeaderIdents(decl *gotreesitter.Node) []string {
	var idents []string
	for i := 0; i < decl.ChildCount(); i++ {
		c := decl.Child(i)
		switch c.Type(p.lang) {
		case "class_body", "interface_body", "enum_body", "annotation_type_body":
			continue
		}
		idents = append(idents, javaGrammar.Idents(c, p.src)...)
	}
	return idents
}
