// Package golang adapts Go source files to vibekill's normalized IR using
// pure-Go Tree-sitter.
package golang

import (
	"cmp"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/odvcencio/gotreesitter"
	gogrammar "github.com/odvcencio/gotreesitter/grammars/go"

	"github.com/tsaarni/vibekill"
	"github.com/tsaarni/vibekill/lang/internal/ts"
)

// Language implements vibekill.Language for Go source files.
type Language struct{}

// New returns a Go language adapter.
func New() Language { return Language{} }

// Name returns "go".
func (Language) Name() string { return "go" }

// Aliases returns alternate CLI names for Go.
func (Language) Aliases() []string { return []string{"golang"} }

// MatchFile reports whether path is a Go source file.
func (Language) MatchFile(path string) bool { return strings.HasSuffix(path, ".go") }

// SkipDir reports whether directory name should be skipped for Go trees.
func (Language) SkipDir(name string) bool { return name == "testdata" || name == "vendor" }

// Caps returns Go's language capabilities and conventions.
func (Language) Caps() vibekill.Capabilities {
	return vibekill.Capabilities{
		HasPackageDoc:          true,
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
	lang    *gotreesitter.Language
	path    string
	src     []byte
	f       *vibekill.File
	imports map[string]string // import path by local package name
	docFor  func(*gotreesitter.Node) *vibekill.CommentGroup
	public  bool // whether exported names are exported from the module
}

// Parse parses a Go source file with Tree-sitter and returns its normalized IR.
func (Language) Parse(filePath string, src []byte, ctx *vibekill.ParseContext) (*vibekill.File, error) {
	tree, err := ts.Parse(filePath, src, ctx, "go.parser", goLang)
	if err != nil {
		return nil, err
	}
	defer tree.Release()
	root := tree.RootNode()

	f := &vibekill.File{
		Path:       filePath,
		Lang:       "go",
		ModulePath: getPackages(ctx).of(filepath.Dir(filePath)),
		Test:       strings.HasSuffix(filePath, "_test.go"),
		Span:       ts.Span(filePath, root),
		Idents:     map[string]int{},
	}
	p := &parser{lang: goLang, path: filePath, src: src, f: f, imports: map[string]string{}}
	p.collectComments(root)
	p.docFor = ts.DocIndex(src, f.Comments)

	for i := 0; i < root.ChildCount(); i++ {
		child := root.Child(i)
		switch child.Type(p.lang) {
		case "package_clause":
			if pkgID := ts.FindChild(child, p.lang, "package_identifier"); pkgID != nil {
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
	return f, nil
}

// collectComments collects the comments and identifier counts of the file.
func (p *parser) collectComments(root *gotreesitter.Node) {
	var comments []vibekill.Comment
	ts.Walk(root, func(n *gotreesitter.Node) bool {
		switch n.Type(p.lang) {
		case "comment":
			raw := n.Text(p.src)
			text, isLine := vibekill.StripCommentText(raw)
			comments = append(comments, vibekill.Comment{
				Span:        ts.Span(p.path, n),
				Raw:         raw,
				Text:        text,
				IsLine:      isLine,
				IsDirective: isGoDirective(raw),
			})
			return false
		case "identifier", "type_identifier", "field_identifier", "package_identifier":
			p.f.Idents[n.Text(p.src)]++
		}
		return true
	})
	p.f.Comments = vibekill.GroupComments(p.src, comments)
}

func (p *parser) addFunc(fn *vibekill.Func) {
	f := p.f
	f.Funcs = append(f.Funcs, fn)
	f.Decls = append(f.Decls, vibekill.DeclSpan{Name: fn.DeclName, Span: fn.Span})
	if fn.IsMethod {
		f.LocalKeys = append(f.LocalKeys, "."+fn.Name)
		return
	}
	f.LocalKeys = append(f.LocalKeys, f.ModulePath+"."+fn.Name)
	if p.public && isExported(fn.Name) {
		f.Exports = append(f.Exports, vibekill.Export{Name: fn.Name, Kind: "func", Span: fn.NameSpan})
	}
}

// collectFieldKeys records struct field names as local keys, so calls of
// function-typed fields are not taken for reuse of another package.
func (p *parser) collectFieldKeys(root *gotreesitter.Node) {
	ts.Walk(root, func(n *gotreesitter.Node) bool {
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

func isGoDirective(raw string) bool {
	if !strings.HasPrefix(raw, "//") {
		return false
	}
	rest := raw[2:]
	return strings.HasPrefix(rest, "go:") ||
		strings.HasPrefix(rest, "line ") ||
		strings.HasPrefix(rest, "export ") ||
		strings.HasPrefix(rest, "extern ") ||
		strings.HasPrefix(rest, "nolint") ||
		strings.HasPrefix(rest, "lint:")
}

func isExported(name string) bool {
	if name == "" {
		return false
	}
	r, _ := utf8.DecodeRuneInString(name)
	return unicode.IsUpper(r)
}

func (p *parser) extractImports(decl *gotreesitter.Node) {
	ts.Walk(decl, func(n *gotreesitter.Node) bool {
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
			Span:       ts.Span(p.path, n),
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
	ts.Walk(decl, func(n *gotreesitter.Node) bool {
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
		var fields []string
		var methods []string
		if typeNode != nil {
			switch typeNode.Type(p.lang) {
			case "struct_type":
				kind = "struct"
				fields = p.structFields(typeNode)
			case "interface_type":
				kind = "interface"
				methods = p.interfaceMethodNames(typeNode)
			}
		}
		typ := &vibekill.Type{
			Name:       name,
			Kind:       kind,
			Span:       ts.Span(p.path, n),
			NameSpan:   ts.Span(p.path, nameNode),
			Doc:        doc,
			Exported:   p.public && isExported(name),
			DeclIdents: goGrammar.Idents(n, p.src),
			Fields:     fields,
			Methods:    methods,
		}
		p.f.Types = append(p.f.Types, typ)
		if typ.Exported {
			p.f.Exports = append(p.f.Exports, vibekill.Export{Name: name, Kind: "type", Span: typ.NameSpan})
		}
		return false
	})
	if firstName != "" {
		p.f.Decls = append(p.f.Decls, vibekill.DeclSpan{Name: firstName, Span: ts.Span(p.path, decl)})
	}
}

func (p *parser) structFields(st *gotreesitter.Node) []string {
	var out []string
	ts.Walk(st, func(n *gotreesitter.Node) bool {
		if n.Type(p.lang) != "field_declaration" {
			return true
		}
		named := false
		for i := 0; i < n.ChildCount(); i++ {
			if n.FieldNameForChild(i, p.lang) == "name" {
				out = append(out, n.Child(i).Text(p.src))
				named = true
			}
		}
		if !named {
			if typ := n.ChildByFieldName("type", p.lang); typ != nil {
				out = append(out, typ.Text(p.src))
			}
		}
		return false
	})
	return out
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
	ts.Walk(decl, func(n *gotreesitter.Node) bool {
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
					p.f.Exports = append(p.f.Exports, vibekill.Export{Name: name, Kind: kind, Span: ts.Span(p.path, id)})
				}
			}
		}
		return false
	})
	if firstName != "" {
		p.f.Decls = append(p.f.Decls, vibekill.DeclSpan{Name: firstName, Span: ts.Span(p.path, decl)})
	}
}

func (p *parser) collectUsedExports(root *gotreesitter.Node) {
	p.walkScoped(root, &ts.Scope{}, func(n *gotreesitter.Node, sc *ts.Scope) {
		// pkg.Name is a selector_expression in values and a qualified_type in types.
		var pkg, name *gotreesitter.Node
		switch n.Type(p.lang) {
		case "selector_expression":
			pkg, name = n.ChildByFieldName("operand", p.lang), n.ChildByFieldName("field", p.lang)
		case "qualified_type":
			pkg, name = n.ChildByFieldName("package", p.lang), n.ChildByFieldName("name", p.lang)
		}
		if pkg == nil || name == nil || pkg.Type(p.lang) != "identifier" && pkg.Type(p.lang) != "package_identifier" || sc.Has(pkg.Text(p.src)) {
			return
		}
		if mod, ok := p.imports[pkg.Text(p.src)]; ok {
			p.f.UsedExports = append(p.f.UsedExports, vibekill.ExportRef{
				ModulePath: mod,
				Name:       name.Text(p.src),
				Span:       ts.Span(p.path, n),
			})
		}
	})
}

type packages map[string]string

func getPackages(ctx *vibekill.ParseContext) packages {
	if ctx == nil {
		return packages{}
	}
	if p, ok := ctx.Data["go.packages"].(packages); ok {
		return p
	}
	p := packages{}
	ctx.Data["go.packages"] = p
	return p
}

func (ps packages) of(dir string) string {
	abs, _ := filepath.Abs(dir)
	return cmp.Or(ps.module(abs), filepath.ToSlash(abs))
}

func (ps packages) module(dir string) string {
	if p, ok := ps[dir]; ok {
		return p
	}
	p := modulePath(filepath.Join(dir, "go.mod"))
	if parent := filepath.Dir(dir); p == "" && parent != dir {
		if pp := ps.module(parent); pp != "" {
			p = pp + "/" + filepath.Base(dir)
		}
	}
	ps[dir] = p
	return p
}

func modulePath(name string) string {
	data, err := os.ReadFile(name)
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(data), "\n") {
		if rest, ok := strings.CutPrefix(strings.TrimSpace(line), "module"); ok {
			rest, _, _ = strings.Cut(rest, "//")
			if p, err := strconv.Unquote(strings.TrimSpace(rest)); err == nil {
				return p
			}
			return strings.TrimSpace(rest)
		}
	}
	return ""
}
