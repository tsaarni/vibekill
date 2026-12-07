// Package java adapts Java source files to vibekill's normalized IR using
// pure-Go Tree-sitter.
package java

import (
	"path/filepath"
	"strings"

	"github.com/odvcencio/gotreesitter"
	javagrammar "github.com/odvcencio/gotreesitter/grammars/java"

	"github.com/tsaarni/vibekill"
	"github.com/tsaarni/vibekill/lang/internal/ts"
)

var javaLang = javagrammar.Language()

// Language implements vibekill.Language for Java source files.
type Language struct{}

// New returns a Java language adapter.
func New() Language { return Language{} }

// Name returns "java".
func (Language) Name() string { return "java" }

// Aliases returns alternate CLI names for Java.
func (Language) Aliases() []string { return nil }

// MatchFile reports whether path is a Java source file.
func (Language) MatchFile(path string) bool { return strings.HasSuffix(path, ".java") }

// SkipDir reports whether directory name should be skipped for Java trees.
func (Language) SkipDir(name string) bool {
	switch name {
	case "target", "build", "testdata":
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

// Parse parses a Java file with Tree-sitter and returns its normalized IR.
func (Language) Parse(filePath string, src []byte, ctx *vibekill.ParseContext) (*vibekill.File, error) {
	lang := javaLang
	tree, err := ts.Parse(filePath, src, ctx, "java.parser", lang)
	if err != nil {
		return nil, err
	}
	defer tree.Release()
	root := tree.RootNode()

	pkgPath := extractPackageName(root, lang, src)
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
		Span:        ts.Span(filePath, root),
		Idents:      map[string]int{},
	}

	// Collect all comments and identifier counts in one walk.
	var rawComments []vibekill.Comment
	ts.Walk(root, func(n *gotreesitter.Node) bool {
		switch n.Type(lang) {
		case "line_comment", "block_comment":
			raw := n.Text(src)
			text, isLine := vibekill.StripCommentText(raw)
			rawComments = append(rawComments, vibekill.Comment{
				Span:        ts.Span(filePath, n),
				Raw:         raw,
				Text:        text,
				IsLine:      isLine,
				IsDirective: isJavaDirective(raw),
			})
			return false
		case "identifier", "type_identifier":
			f.Idents[n.Text(src)]++
		}
		return true
	})
	f.Comments = vibekill.GroupComments(src, rawComments)
	docFor := ts.DocIndex(src, f.Comments)

	// First pass: collect imports.
	imports := importIndex{
		types:         map[string]string{},
		staticMembers: map[string]string{},
	}
	for i := 0; i < root.ChildCount(); i++ {
		child := root.Child(i)
		if child.Type(lang) == "import_declaration" {
			extractImport(child, lang, filePath, src, f, &imports)
		}
	}

	// Second pass: extract top-level type declarations (and nested members).
	for i := 0; i < root.ChildCount(); i++ {
		extractTypeDecl(root.Child(i), "", true, true, lang, filePath, src, f, &imports, docFor)
	}

	// Collect Java-specific syntactic idiom findings.
	collectIdioms(root, lang, filePath, src, f)

	return f, nil
}

type importIndex struct {
	types         map[string]string // simpleName -> fully qualified type (pkg.Type)
	staticMembers map[string]string // memberName -> fully qualified member (pkg.Type.member)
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

func isJavaDirective(raw string) bool {
	text, _ := vibekill.StripCommentText(raw)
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

func extractPackageName(root *gotreesitter.Node, lang *gotreesitter.Language, src []byte) string {
	for i := 0; i < root.ChildCount(); i++ {
		c := root.Child(i)
		if c.Type(lang) != "package_declaration" {
			continue
		}
		for j := 0; j < c.ChildCount(); j++ {
			gc := c.Child(j)
			if t := gc.Type(lang); t == "scoped_identifier" || t == "identifier" {
				return gc.Text(src)
			}
		}
	}
	return ""
}

// extractImport classifies single-type, package wildcard, static member, and
// static wildcard imports into Imports, UsedExports, and the local importIndex.
func extractImport(stmt *gotreesitter.Node, lang *gotreesitter.Language, filePath string, src []byte, f *vibekill.File, idx *importIndex) {
	isStatic := false
	isWildcard := false
	var targetNode *gotreesitter.Node
	for i := 0; i < stmt.ChildCount(); i++ {
		c := stmt.Child(i)
		switch c.Type(lang) {
		case "scoped_identifier", "identifier":
			targetNode = c
		case "asterisk":
			isWildcard = true
		default:
			if c.Text(src) == "static" {
				isStatic = true
			}
		}
	}
	if targetNode == nil {
		return
	}
	target := targetNode.Text(src)
	span := ts.Span(filePath, stmt)

	switch {
	case !isStatic && isWildcard:
		// import com.example.foo.*;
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
	case !isStatic && !isWildcard:
		// import com.example.foo.Bar;
		pkg, name, ok := splitLastDot(target)
		if !ok {
			return
		}
		idx.types[name] = target
		f.Imports = append(f.Imports, vibekill.Import{
			ModulePath:   pkg,
			LocalName:    name,
			ImportedName: name,
			Span:         span,
		})
		f.UsedExports = append(f.UsedExports, vibekill.ExportRef{
			ModulePath: pkg,
			Name:       name,
			Span:       ts.Span(filePath, targetNode),
		})
	case isStatic && isWildcard:
		// import static com.example.foo.Bar.*;
		pkg, typeName, ok := splitLastDot(target)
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
			Span:       ts.Span(filePath, targetNode),
		})
	case isStatic && !isWildcard:
		// import static com.example.foo.Bar.baz;
		typeFQN, memberName, ok := splitLastDot(target)
		if !ok {
			return
		}
		idx.staticMembers[memberName] = target
		pkg, typeName, ok := splitLastDot(typeFQN)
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
			Span:       ts.Span(filePath, targetNode),
		})
	}
}

func splitLastDot(s string) (prefix, last string, ok bool) {
	i := strings.LastIndex(s, ".")
	if i <= 0 || i == len(s)-1 {
		return "", "", false
	}
	return s[:i], s[i+1:], true
}

// extractTypeDecl normalizes a class, interface, enum, record, or annotation
// declaration and its methods/nested types into f.
func extractTypeDecl(decl *gotreesitter.Node, outerName string, outerExported, topLevel bool, lang *gotreesitter.Language, filePath string, src []byte, f *vibekill.File, imports *importIndex, docFor func(*gotreesitter.Node) *vibekill.CommentGroup) {
	t := decl.Type(lang)
	switch t {
	case "class_declaration", "interface_declaration", "enum_declaration", "record_declaration", "annotation_type_declaration":
	default:
		return
	}

	nameNode := decl.ChildByFieldName("name", lang)
	if nameNode == nil {
		return
	}
	simpleName := nameNode.Text(src)
	fullName := simpleName
	if outerName != "" {
		fullName = outerName + "." + simpleName
	}

	isPub := hasModifier(decl, lang, src, "public")
	// Members of an interface are implicitly public unless marked private.
	if !topLevel && outerExported && !hasModifier(decl, lang, src, "private") {
		if parent := decl.Parent(); parent != nil && parent.Type(lang) == "interface_body" {
			isPub = true
		}
	}
	exported := !f.Test && outerExported && isPub
	doc := docFor(decl)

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

	hasSuperclass := decl.ChildByFieldName("superclass", lang) != nil
	impls := extractSuperInterfaces(decl, lang, src)
	fieldCount := 0
	if t == "record_declaration" {
		fieldCount += countRecordComponents(decl, lang)
	}

	var methods []string
	body := decl.ChildByFieldName("body", lang)
	isInterface := t == "interface_declaration"
	if body != nil {
		extractBodyMembers(body, fullName, exported, isInterface, lang, filePath, src, f, imports, docFor, &fieldCount, &methods)
	}

	typ := &vibekill.Type{
		Name:          fullName,
		Kind:          kind,
		Span:          ts.Span(filePath, decl),
		NameSpan:      ts.Span(filePath, nameNode),
		Doc:           doc,
		Exported:      exported,
		DeclIdents:    collectTypeHeaderIdents(decl, lang, src),
		FieldCount:    fieldCount,
		Methods:       methods,
		Implements:    impls,
		HasSuperclass: hasSuperclass,
	}
	f.Types = append(f.Types, typ)
	// Append type DeclSpan after its method and nested-type DeclSpans so
	// Pass.declName matches the innermost declaration first.
	f.Decls = append(f.Decls, vibekill.DeclSpan{Name: fullName, Span: typ.Span})
	if topLevel && exported {
		f.Exports = append(f.Exports, vibekill.Export{Name: simpleName, Kind: kind, Span: typ.NameSpan})
	}
}

func extractBodyMembers(body *gotreesitter.Node, typeName string, typeExported, isInterface bool, lang *gotreesitter.Language, filePath string, src []byte, f *vibekill.File, imports *importIndex, docFor func(*gotreesitter.Node) *vibekill.CommentGroup, fieldCount *int, methods *[]string) {
	for i := 0; i < body.ChildCount(); i++ {
		member := body.Child(i)
		switch member.Type(lang) {
		case "enum_body_declarations":
			extractBodyMembers(member, typeName, typeExported, false, lang, filePath, src, f, imports, docFor, fieldCount, methods)
		case "field_declaration":
			decls := countVariableDeclarators(member, lang, src, f)
			if decls == 0 {
				decls = 1
			}
			*fieldCount += decls
		case "method_declaration":
			mNameNode := member.ChildByFieldName("name", lang)
			if mNameNode == nil {
				continue
			}
			mName := mNameNode.Text(src)
			*methods = append(*methods, mName)
			f.LocalKeys = append(f.LocalKeys, "."+mName, f.ModulePath+"."+typeName+"."+mName)
			fn := extractMethod(member, typeName, typeExported, isInterface, lang, filePath, src, f, imports, docFor(member))
			f.Funcs = append(f.Funcs, fn)
			f.Decls = append(f.Decls, vibekill.DeclSpan{Name: fn.DeclName, Span: fn.Span})
		case "class_declaration", "interface_declaration", "enum_declaration", "record_declaration", "annotation_type_declaration":
			extractTypeDecl(member, typeName, typeExported, false, lang, filePath, src, f, imports, docFor)
		}
	}
}

func countVariableDeclarators(field *gotreesitter.Node, lang *gotreesitter.Language, src []byte, f *vibekill.File) int {
	n := 0
	for i := 0; i < field.ChildCount(); i++ {
		c := field.Child(i)
		if c.Type(lang) == "variable_declarator" {
			n++
			if nameNode := c.ChildByFieldName("name", lang); nameNode != nil {
				f.LocalKeys = append(f.LocalKeys, "."+nameNode.Text(src))
			}
		}
	}
	return n
}

func countRecordComponents(decl *gotreesitter.Node, lang *gotreesitter.Language) int {
	params := decl.ChildByFieldName("parameters", lang)
	if params == nil {
		return 0
	}
	n := 0
	for i := 0; i < params.ChildCount(); i++ {
		if params.Child(i).Type(lang) == "formal_parameter" {
			n++
		}
	}
	return n
}

func extractSuperInterfaces(decl *gotreesitter.Node, lang *gotreesitter.Language, src []byte) []string {
	ifaces := decl.ChildByFieldName("interfaces", lang)
	if ifaces == nil {
		return nil
	}
	var out []string
	ts.Walk(ifaces, func(n *gotreesitter.Node) bool {
		switch n.Type(lang) {
		case "type_identifier":
			out = append(out, n.Text(src))
			return false
		case "scoped_type_identifier":
			// Use the simple interface name (last type_identifier).
			for i := n.ChildCount() - 1; i >= 0; i-- {
				if c := n.Child(i); c.Type(lang) == "type_identifier" {
					out = append(out, c.Text(src))
					break
				}
			}
			return false
		case "generic_type":
			for i := 0; i < n.ChildCount(); i++ {
				c := n.Child(i)
				switch c.Type(lang) {
				case "type_identifier":
					out = append(out, c.Text(src))
					return false
				case "scoped_type_identifier":
					for j := c.ChildCount() - 1; j >= 0; j-- {
						if gc := c.Child(j); gc.Type(lang) == "type_identifier" {
							out = append(out, gc.Text(src))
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

func hasModifier(decl *gotreesitter.Node, lang *gotreesitter.Language, src []byte, mod string) bool {
	mods := ts.FindChild(decl, lang, "modifiers")
	if mods == nil {
		return false
	}
	for i := 0; i < mods.ChildCount(); i++ {
		c := mods.Child(i)
		if !c.IsNamed() && c.Text(src) == mod {
			return true
		}
	}
	return false
}

func hasAnnotation(decl *gotreesitter.Node, lang *gotreesitter.Language, src []byte, name string) bool {
	mods := ts.FindChild(decl, lang, "modifiers")
	if mods == nil {
		return false
	}
	for i := 0; i < mods.ChildCount(); i++ {
		c := mods.Child(i)
		if t := c.Type(lang); t == "marker_annotation" || t == "annotation" {
			if an := c.ChildByFieldName("name", lang); an != nil && annotationSimpleName(an.Text(src)) == name {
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

func collectTypeHeaderIdents(decl *gotreesitter.Node, lang *gotreesitter.Language, src []byte) []string {
	var idents []string
	for i := 0; i < decl.ChildCount(); i++ {
		c := decl.Child(i)
		switch c.Type(lang) {
		case "class_body", "interface_body", "enum_body", "annotation_type_body":
			continue
		}
		idents = append(idents, collectIdents(c, lang, src)...)
	}
	return idents
}

func collectIdents(n *gotreesitter.Node, lang *gotreesitter.Language, src []byte) []string {
	var idents []string
	ts.Walk(n, func(c *gotreesitter.Node) bool {
		switch c.Type(lang) {
		case "lambda_expression", "class_body":
			return false
		case "identifier", "type_identifier", "true", "false", "null_literal":
			idents = append(idents, c.Text(src))
		}
		return true
	})
	return idents
}
