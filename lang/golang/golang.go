// Package golang adapts Go source files to vibekill's normalized IR using
// pure-Go Tree-sitter.
package golang

import (
	"bytes"
	"cmp"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/odvcencio/gotreesitter"
	gogrammar "github.com/odvcencio/gotreesitter/grammars/go"

	"github.com/tsaarni/vibekill"
	"github.com/tsaarni/vibekill/lang/internal/treesitter"
)

// Language implements vibekill.Language for Go source files.
type Language struct{ treesitter.SlashComments }

// New returns a Go language adapter.
func New() Language { return Language{} }

// Name returns "Go".
func (Language) Name() string { return "Go" }

// Aliases returns alternate CLI names for Go.
func (Language) Aliases() []string { return []string{"golang"} }

// MatchFile reports whether path is a Go source file.
func (Language) MatchFile(path string) bool { return strings.HasSuffix(path, ".go") }

// Compiled returns false, because compiled Go is not source code.
func (Language) Compiled(string, []string) bool { return false }

// SkipDir reports whether directory name should be skipped for Go trees.
func (Language) SkipDir(name string) bool {
	switch name {
	case "testdata", "vendor", "node_modules":
		return true
	}
	return false
}

// Caps returns Go's language capabilities and conventions.
func (Language) Caps() vibekill.Capabilities {
	return vibekill.Capabilities{
		Provides:               []vibekill.Fact{vibekill.Code, vibekill.PackageDocs, vibekill.Interfaces, vibekill.Getters, vibekill.LiteralConstructors, vibekill.DiscardedErrors, vibekill.RecoveredPanics},
		PackageScoped:          true,
		DocRequiresNamePrefix:  true,
		RequireExportedTypeDoc: true,
		InterfaceMethods:       interfaceMethods,
		GenericPackages:        genericPackages,
	}
}

var interfaceMethods = map[string]bool{
	"Close": true, "Error": true, "Format": true, "GoString": true, "Len": true, "Less": true,
	"MarshalJSON": true, "MarshalText": true, "MarshalYAML": true, "Read": true, "ServeHTTP": true,
	"String": true, "Swap": true, "UnmarshalJSON": true, "UnmarshalText": true, "UnmarshalYAML": true,
	"Unwrap": true, "Write": true,
}

var genericPackages = map[string]bool{
	"bytes": true, "cmp": true, "errors": true, "fmt": true, "maps": true, "path": true,
	"path/filepath": true, "slices": true, "sort": true, "strconv": true, "strings": true,
}

var goLang = gogrammar.Language()

// parser holds one Go file while it is parsed.
type parser struct {
	lang          *gotreesitter.Language
	path          string
	src           []byte
	f             *vibekill.File
	imports       map[string]string
	docFor        func(*gotreesitter.Node) *vibekill.CommentGroup
	fieldComments func(*gotreesitter.Node) []*vibekill.CommentGroup
	public        bool
}

var (
	newCall = regexp.MustCompile(`\bnew\(\s*`)
	// typeOnly matches the start of a type that is not also an expression.
	typeOnly = regexp.MustCompile(`^(\[|<-\s*chan\b|(map|chan|struct|func|interface)\b)`)
)

func hideNewValue(src []byte) []byte {
	out := bytes.Clone(src)
	for _, m := range newCall.FindAllIndex(src, -1) {
		if !typeOnly.Match(src[m[1]:]) {
			copy(out[m[0]:], "nEw")
		}
	}
	return out
}

// Parse reads a Go file into the common form that the checks use for all
// languages. It returns an error if the syntax is not valid.
func (Language) Parse(filePath string, src []byte, ctx *vibekill.ParseContext) (*vibekill.File, error) {
	tree, err := treesitter.Parse(filePath, src, ctx, "go.parser", goLang)
	if err != nil {
		var err2 error
		if tree, err2 = treesitter.Parse(filePath, hideNewValue(src), ctx, "go.parser", goLang); err2 != nil {
			return nil, err
		}
	}
	defer tree.Release()
	root := tree.RootNode()

	f := &vibekill.File{
		Path:       filePath,
		ModulePath: treesitter.Cached(ctx, "go.packages", func() packages { return packages{} }).of(filepath.Dir(filePath)),
		Test:       strings.HasSuffix(filePath, "_test.go"),
		Span:       treesitter.Span(filePath, root),
		Idents:     map[string]int{},
	}
	p := &parser{lang: goLang, path: filePath, src: src, f: f, imports: map[string]string{}}
	p.f.Comments = goGrammar.Comments(root, p.path, p.src, readComment, p.f.Idents)
	p.docFor = treesitter.DocIndex(src, f.Comments)
	p.fieldComments = treesitter.FieldComments(src, f.Comments)

	for i := 0; i < root.ChildCount(); i++ {
		child := root.Child(i)
		switch child.Type(p.lang) {
		case "package_clause":
			if pkgID := treesitter.FindChild(child, p.lang, "package_identifier"); pkgID != nil {
				f.PackageName = pkgID.Text(src)
			}
			f.Doc = p.docFor(child)
		case "import_declaration":
			p.extractImports(child)
		}
	}
	p.public = !f.Test && f.PackageName != "main"

	for i := 0; i < root.ChildCount(); i++ {
		child := root.Child(i)
		switch child.Type(p.lang) {
		case "function_declaration", "method_declaration":
			p.addFunc(p.extractFunc(child))
		case "type_declaration":
			p.extractTypes(child)
		case "var_declaration", "const_declaration":
			p.extractValues(child)
		}
	}
	p.collectFieldKeys(root)
	p.collectUsedExports(root)
	p.collectIdioms(root)
	mods := treesitter.Cached(ctx, "go.modules", func() modules { return modules{} }).of(filepath.Dir(filePath))
	for i, im := range f.Imports {
		f.Imports[i].Library = library(im.ModulePath, mods)
	}
	return f, nil
}

func (p *parser) addFunc(fn *vibekill.Func) {
	f := p.f
	f.Funcs = append(f.Funcs, fn)
	f.Decls = append(f.Decls, vibekill.DeclSpan{Name: fn.DeclName, Span: fn.Span})
	if f.Test && isTest(fn) {
		f.Tests = append(f.Tests, vibekill.Test{Name: fn.DeclName, Span: fn.Span, Doc: fn.Doc})
	}
	if fn.IsMethod {
		f.LocalKeys = append(f.LocalKeys, "."+fn.Name)
		return
	}
	f.LocalKeys = append(f.LocalKeys, f.ModulePath+"."+fn.Name)
	if p.public && isExported(fn.Name) {
		f.Exports = append(f.Exports, vibekill.Export{Name: fn.Name, Kind: "func", Span: fn.NameSpan})
	}
}

func (p *parser) collectFieldKeys(root *gotreesitter.Node) {
	treesitter.Walk(root, func(n *gotreesitter.Node) bool {
		if n.Type(p.lang) != "field_declaration" {
			return true
		}
		for i := 0; i < n.ChildCount(); i++ {
			if c := n.Child(i); c.Type(p.lang) == "field_identifier" {
				p.f.LocalKeys = append(p.f.LocalKeys, "."+c.Text(p.src))
			}
		}
		return true
	})
}

// goDirective matches the standard form //tool:name, the older forms that have no
// colon, markers such as // +optional for Kubernetes tools, and // #nosec.
var goDirective = regexp.MustCompile(`^//([a-z0-9]+:[a-z0-9]|line |export |extern |\s*nolint\b|lint:|\s*\+[a-zA-Z]|\s*#nosec\b)`)

func readComment(raw string) vibekill.Comment {
	c := treesitter.SlashComment(raw)
	c.IsDirective = goDirective.MatchString(raw)
	return c
}

func isTest(fn *vibekill.Func) bool {
	rest, ok := strings.CutPrefix(fn.Name, "Test")
	return ok && (rest == "" || !unicode.IsLower([]rune(rest)[0])) && !slices.Contains(fn.ParamTypes, "*testing.M")
}

func isExported(name string) bool {
	if name == "" {
		return false
	}
	r, _ := utf8.DecodeRuneInString(name)
	return unicode.IsUpper(r)
}

func (p *parser) extractImports(decl *gotreesitter.Node) {
	treesitter.Walk(decl, func(n *gotreesitter.Node) bool {
		if n.Type(p.lang) != "import_spec" {
			return true
		}
		pathNode := n.ChildByFieldName("path", p.lang)
		if pathNode == nil {
			return false
		}
		imp, err := strconv.Unquote(pathNode.Text(p.src))
		if err != nil {
			return false
		}
		local := path.Base(imp)
		if nameNode := n.ChildByFieldName("name", p.lang); nameNode != nil {
			local = nameNode.Text(p.src)
		}
		p.imports[local] = imp
		p.f.Imports = append(p.f.Imports, vibekill.Import{
			ModulePath: imp,
			LocalName:  local,
			Span:       treesitter.Span(p.path, n),
		})
		return false
	})
}

func (p *parser) extractTypes(decl *gotreesitter.Node) {
	grouped := false
	for i := 0; i < decl.ChildCount(); i++ {
		if decl.Child(i).Text(p.src) == "(" {
			grouped = true
			break
		}
	}
	declDoc := p.docFor(decl)
	firstName := ""
	treesitter.Walk(decl, func(n *gotreesitter.Node) bool {
		t := n.Type(p.lang)
		if t != "type_spec" && t != "type_alias" {
			return true
		}
		nameNode := n.ChildByFieldName("name", p.lang)
		if nameNode == nil {
			return false
		}
		name := nameNode.Text(p.src)
		if firstName == "" {
			firstName = name
		}
		doc := p.docFor(n)
		if doc == nil && !grouped {
			doc = declDoc
		}
		typeNode := n.ChildByFieldName("type", p.lang)
		kind := "type"
		exported := p.public && isExported(name)
		var fields []vibekill.Field
		var methods, bases []string
		if typeNode != nil {
			switch typeNode.Type(p.lang) {
			case "struct_type":
				kind = "struct"
				fields, bases = p.structFields(typeNode, exported)
			case "interface_type":
				kind = "interface"
				methods = p.interfaceMethodNames(typeNode)
			}
		}
		typ := &vibekill.Type{
			Name:       name,
			Kind:       kind,
			Span:       treesitter.Span(p.path, n),
			NameSpan:   treesitter.Span(p.path, nameNode),
			Doc:        doc,
			Exported:   exported,
			DeclIdents: goGrammar.Idents(n, p.src),
			Fields:     fields,
			Methods:    methods,
			Bases:      bases,
		}
		p.f.Types = append(p.f.Types, typ)
		if typ.Exported {
			p.f.Exports = append(p.f.Exports, vibekill.Export{Name: name, Kind: "type", Span: typ.NameSpan})
		}
		return false
	})
	if firstName != "" {
		p.f.Decls = append(p.f.Decls, vibekill.DeclSpan{Name: firstName, Span: treesitter.Span(p.path, decl)})
	}
}

func (p *parser) structFields(st *gotreesitter.Node, typeExported bool) (fields []vibekill.Field, bases []string) {
	treesitter.Walk(st, func(n *gotreesitter.Node) bool {
		if n.Type(p.lang) != "field_declaration" {
			return true
		}
		comments := p.fieldComments(n)
		add := func(name string) {
			exported := typeExported && isExported(treesitter.PlainName(name))
			fields = append(fields, vibekill.Field{Name: name, Exported: exported, Comments: comments})
		}
		named := false
		for i := 0; i < n.ChildCount(); i++ {
			if n.FieldNameForChild(i, p.lang) == "name" {
				add(n.Child(i).Text(p.src))
				named = true
			}
		}
		if !named {
			if typ := n.ChildByFieldName("type", p.lang); typ != nil {
				add(typ.Text(p.src))
				bases = append(bases, treesitter.PlainName(typ.Text(p.src)))
			}
		}
		return false
	})
	return fields, bases
}

func (p *parser) interfaceMethodNames(it *gotreesitter.Node) []string {
	var methods []string
	for i := 0; i < it.ChildCount(); i++ {
		c := it.Child(i)
		if c.Type(p.lang) == "method_elem" || c.Type(p.lang) == "method_spec" {
			if name := c.ChildByFieldName("name", p.lang); name != nil {
				methods = append(methods, name.Text(p.src))
			}
		}
	}
	return methods
}

func (p *parser) extractValues(decl *gotreesitter.Node) {
	firstName := ""
	kind := "var"
	if decl.Type(p.lang) == "const_declaration" {
		kind = "const"
	}
	treesitter.Walk(decl, func(n *gotreesitter.Node) bool {
		t := n.Type(p.lang)
		if t != "var_spec" && t != "const_spec" {
			return true
		}
		for i := 0; i < n.ChildCount(); i++ {
			if n.FieldNameForChild(i, p.lang) == "name" {
				id := n.Child(i)
				name := id.Text(p.src)
				if firstName == "" {
					firstName = name
				}
				if p.public && isExported(name) {
					p.f.Exports = append(p.f.Exports, vibekill.Export{Name: name, Kind: kind, Span: treesitter.Span(p.path, id)})
				}
			}
		}
		return false
	})
	if firstName != "" {
		p.f.Decls = append(p.f.Decls, vibekill.DeclSpan{Name: firstName, Span: treesitter.Span(p.path, decl)})
	}
}

func (p *parser) isPackageName(n *gotreesitter.Node, sc *treesitter.Scope) bool {
	if n == nil || n.Type(p.lang) != "identifier" && n.Type(p.lang) != "package_identifier" {
		return false
	}
	return !sc.Has(n.Text(p.src))
}

func (p *parser) collectUsedExports(root *gotreesitter.Node) {
	p.walkScoped(root, &treesitter.Scope{}, func(n *gotreesitter.Node, sc *treesitter.Scope) {
		// pkg.Name is a selector_expression in values and a qualified_type in types.
		var pkg, name *gotreesitter.Node
		switch n.Type(p.lang) {
		case "selector_expression":
			pkg, name = n.ChildByFieldName("operand", p.lang), n.ChildByFieldName("field", p.lang)
		case "qualified_type":
			pkg, name = n.ChildByFieldName("package", p.lang), n.ChildByFieldName("name", p.lang)
		}
		if name == nil || !p.isPackageName(pkg, sc) {
			return
		}
		if mod, ok := p.imports[pkg.Text(p.src)]; ok {
			p.f.UsedExports = append(p.f.UsedExports, vibekill.ExportRef{
				ModulePath: mod,
				Name:       name.Text(p.src),
				Span:       treesitter.Span(p.path, n),
			})
		}
	})
}

type packages map[string]string

func (ps packages) of(dir string) string {
	abs, _ := filepath.Abs(dir)
	return cmp.Or(ps.module(abs), filepath.ToSlash(abs))
}

func (ps packages) module(dir string) string {
	if p, ok := ps[dir]; ok {
		return p
	}
	p, _, _ := readGoMod(filepath.Join(dir, "go.mod"))
	if parent := filepath.Dir(dir); p == "" && parent != dir {
		if pp := ps.module(parent); pp != "" {
			p = pp + "/" + filepath.Base(dir)
		}
	}
	ps[dir] = p
	return p
}

// modules maps a directory to the modules that the go.mod file in it or
// above it names: its own module and the modules it requires.
type modules map[string][]string

func (ms modules) of(dir string) []string {
	abs, _ := filepath.Abs(dir)
	return ms.find(abs)
}

func (ms modules) find(dir string) []string {
	if m, ok := ms[dir]; ok {
		return m
	}
	module, requires, ok := readGoMod(filepath.Join(dir, "go.mod"))
	m := append([]string{module}, requires...)
	if parent := filepath.Dir(dir); !ok && parent != dir {
		m = ms.find(parent)
	}
	ms[dir] = m
	return m
}

func library(imp string, mods []string) string {
	if first, _, _ := strings.Cut(imp, "/"); !strings.Contains(first, ".") {
		return "std"
	}
	lib := ""
	for _, m := range mods {
		if (imp == m || strings.HasPrefix(imp, m+"/")) && len(m) > len(lib) {
			lib = m
		}
	}
	return cmp.Or(lib, imp)
}

func readGoMod(name string) (module string, requires []string, ok bool) {
	data, err := os.ReadFile(name)
	if err != nil {
		return "", nil, false
	}
	block := false
	for _, line := range strings.Split(string(data), "\n") {
		line, _, _ = strings.Cut(line, "//")
		fields := strings.Fields(line)
		switch {
		case len(fields) == 0:
		case block && fields[0] == ")":
			block = false
		case block:
			requires = append(requires, unquote(fields[0]))
		case len(fields) < 2:
		case fields[0] == "module":
			module = unquote(fields[1])
		case fields[0] == "require" && fields[1] == "(":
			block = true
		case fields[0] == "require":
			requires = append(requires, unquote(fields[1]))
		}
	}
	return module, requires, true
}

func unquote(s string) string {
	if u, err := strconv.Unquote(s); err == nil {
		return u
	}
	return s
}
