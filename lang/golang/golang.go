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

// Parse parses a Go source file with Tree-sitter and returns its normalized IR.
func (Language) Parse(filePath string, src []byte, ctx *vibekill.ParseContext) (*vibekill.File, error) {
	lang := goLang
	tree, err := ts.Parse(filePath, src, ctx, "go.parser", lang)
	if err != nil {
		return nil, err
	}
	defer tree.Release()
	root := tree.RootNode()

	pkgs := getPackages(ctx)
	modPath := pkgs.of(filepath.Dir(filePath))
	f := &vibekill.File{
		Path:       filePath,
		Lang:       "go",
		ModulePath: modPath,
		Test:       strings.HasSuffix(filePath, "_test.go"),
		Span:       ts.Span(filePath, root),
		Idents:     map[string]int{},
	}

	// Collect all comments and identifier counts in one walk.
	var rawComments []vibekill.Comment
	ts.Walk(root, func(n *gotreesitter.Node) bool {
		t := n.Type(lang)
		switch t {
		case "comment":
			raw := n.Text(src)
			text, isLine := vibekill.StripCommentText(raw)
			rawComments = append(rawComments, vibekill.Comment{
				Span:        ts.Span(filePath, n),
				Raw:         raw,
				Text:        text,
				IsLine:      isLine,
				IsDirective: isGoDirective(raw),
			})
			return false
		case "identifier", "type_identifier", "field_identifier", "package_identifier":
			f.Idents[n.Text(src)]++
		}
		return true
	})
	f.Comments = vibekill.GroupComments(src, rawComments)
	docFor := ts.DocIndex(src, f.Comments)

	importNames := map[string]string{}

	// Process top-level declarations.
	for i := 0; i < root.ChildCount(); i++ {
		child := root.Child(i)
		switch child.Type(lang) {
		case "package_clause":
			if pkgID := ts.FindChild(child, lang, "package_identifier"); pkgID != nil {
				f.PackageName = pkgID.Text(src)
			}
			f.Doc = docFor(child)
		case "import_declaration":
			extractImports(child, lang, filePath, src, f, importNames)
		}
	}

	public := !f.Test && f.PackageName != "main"

	for i := 0; i < root.ChildCount(); i++ {
		child := root.Child(i)
		switch child.Type(lang) {
		case "function_declaration", "method_declaration":
			fn := extractFunc(child, lang, filePath, src, f, importNames, docFor(child), public)
			f.Funcs = append(f.Funcs, fn)
			f.Decls = append(f.Decls, vibekill.DeclSpan{Name: fn.DeclName, Span: fn.Span})
			if fn.IsMethod {
				f.LocalKeys = append(f.LocalKeys, "."+fn.Name)
			} else {
				f.LocalKeys = append(f.LocalKeys, modPath+"."+fn.Name)
				if public && isExported(fn.Name) {
					f.Exports = append(f.Exports, vibekill.Export{Name: fn.Name, Kind: "func", Span: fn.NameSpan})
				}
			}
		case "type_declaration":
			extractTypes(child, lang, filePath, src, f, docFor, public)
		case "var_declaration", "const_declaration":
			extractValues(child, lang, filePath, src, f, public)
		}
	}

	// Collect struct field names as local keys for reuse exclusion.
	ts.Walk(root, func(n *gotreesitter.Node) bool {
		if n.Type(lang) == "struct_type" {
			ts.Walk(n, func(fn *gotreesitter.Node) bool {
				if fn.Type(lang) == "field_declaration" {
					for i := 0; i < fn.ChildCount(); i++ {
						c := fn.Child(i)
						if c.Type(lang) == "field_identifier" {
							f.LocalKeys = append(f.LocalKeys, "."+c.Text(src))
						}
					}
				}
				return true
			})
		}
		return true
	})

	// Collect cross-package export references (with lexical scope tracking).
	collectUsedExports(root, lang, filePath, src, importNames, f)

	// Collect Go-specific syntactic idiom findings.
	collectIdioms(root, lang, filePath, src, f)

	return f, nil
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

func extractImports(decl *gotreesitter.Node, lang *gotreesitter.Language, filePath string, src []byte, f *vibekill.File, importNames map[string]string) {
	ts.Walk(decl, func(n *gotreesitter.Node) bool {
		if n.Type(lang) != "import_spec" {
			return true
		}
		pathNode := n.ChildByFieldName("path", lang)
		if pathNode == nil {
			return false
		}
		p, err := strconv.Unquote(pathNode.Text(src))
		if err != nil {
			return false
		}
		local := path.Base(p)
		if nameNode := n.ChildByFieldName("name", lang); nameNode != nil {
			local = nameNode.Text(src)
		}
		importNames[local] = p
		f.Imports = append(f.Imports, vibekill.Import{
			ModulePath: p,
			LocalName:  local,
			Span:       ts.Span(filePath, n),
		})
		return false
	})
}

func extractTypes(decl *gotreesitter.Node, lang *gotreesitter.Language, path string, src []byte, f *vibekill.File, docFor func(*gotreesitter.Node) *vibekill.CommentGroup, public bool) {
	grouped := false
	for i := 0; i < decl.ChildCount(); i++ {
		if decl.Child(i).Text(src) == "(" {
			grouped = true
			break
		}
	}
	declDoc := docFor(decl)
	firstName := ""
	ts.Walk(decl, func(n *gotreesitter.Node) bool {
		t := n.Type(lang)
		if t != "type_spec" && t != "type_alias" {
			return true
		}
		nameNode := n.ChildByFieldName("name", lang)
		if nameNode == nil {
			return false
		}
		name := nameNode.Text(src)
		if firstName == "" {
			firstName = name
		}
		doc := docFor(n)
		if doc == nil && !grouped {
			doc = declDoc
		}
		typeNode := n.ChildByFieldName("type", lang)
		kind := "type"
		var fields []string
		var methods []string
		if typeNode != nil {
			switch typeNode.Type(lang) {
			case "struct_type":
				kind = "struct"
				fields = structFields(typeNode, lang, src)
			case "interface_type":
				kind = "interface"
				methods = interfaceMethodNames(typeNode, lang, src)
			}
		}
		typ := &vibekill.Type{
			Name:       name,
			Kind:       kind,
			Span:       ts.Span(path, n),
			NameSpan:   ts.Span(path, nameNode),
			Doc:        doc,
			Exported:   public && isExported(name),
			DeclIdents: goGrammar.Idents(n, src),
			Fields:     fields,
			Methods:    methods,
		}
		f.Types = append(f.Types, typ)
		if public && isExported(name) {
			f.Exports = append(f.Exports, vibekill.Export{Name: name, Kind: "type", Span: typ.NameSpan})
		}
		return false
	})
	if firstName != "" {
		f.Decls = append(f.Decls, vibekill.DeclSpan{Name: firstName, Span: ts.Span(path, decl)})
	}
}

func structFields(st *gotreesitter.Node, lang *gotreesitter.Language, src []byte) []string {
	var out []string
	ts.Walk(st, func(n *gotreesitter.Node) bool {
		if n.Type(lang) != "field_declaration" {
			return true
		}
		named := false
		for i := 0; i < n.ChildCount(); i++ {
			if n.FieldNameForChild(i, lang) == "name" {
				out = append(out, n.Child(i).Text(src))
				named = true
			}
		}
		if !named {
			if typ := n.ChildByFieldName("type", lang); typ != nil {
				out = append(out, typ.Text(src))
			}
		}
		return false
	})
	return out
}

func interfaceMethodNames(it *gotreesitter.Node, lang *gotreesitter.Language, src []byte) []string {
	var methods []string
	for i := 0; i < it.ChildCount(); i++ {
		c := it.Child(i)
		if c.Type(lang) == "method_elem" || c.Type(lang) == "method_spec" {
			if name := c.ChildByFieldName("name", lang); name != nil {
				methods = append(methods, name.Text(src))
			}
		}
	}
	return methods
}

func extractValues(decl *gotreesitter.Node, lang *gotreesitter.Language, path string, src []byte, f *vibekill.File, public bool) {
	firstName := ""
	kind := "var"
	if decl.Type(lang) == "const_declaration" {
		kind = "const"
	}
	ts.Walk(decl, func(n *gotreesitter.Node) bool {
		t := n.Type(lang)
		if t != "var_spec" && t != "const_spec" {
			return true
		}
		for i := 0; i < n.ChildCount(); i++ {
			if n.FieldNameForChild(i, lang) == "name" {
				id := n.Child(i)
				name := id.Text(src)
				if firstName == "" {
					firstName = name
				}
				if public && isExported(name) {
					f.Exports = append(f.Exports, vibekill.Export{Name: name, Kind: kind, Span: ts.Span(path, id)})
				}
			}
		}
		return false
	})
	if firstName != "" {
		f.Decls = append(f.Decls, vibekill.DeclSpan{Name: firstName, Span: ts.Span(path, decl)})
	}
}

func collectUsedExports(root *gotreesitter.Node, lang *gotreesitter.Language, filePath string, src []byte, importNames map[string]string, f *vibekill.File) {
	walkScoped(root, lang, src, &ts.Scope{}, func(n *gotreesitter.Node, sc *ts.Scope) {
		// pkg.Name is a selector_expression in values and a qualified_type in types.
		var pkg, name *gotreesitter.Node
		switch n.Type(lang) {
		case "selector_expression":
			pkg, name = n.ChildByFieldName("operand", lang), n.ChildByFieldName("field", lang)
		case "qualified_type":
			pkg, name = n.ChildByFieldName("package", lang), n.ChildByFieldName("name", lang)
		}
		if pkg == nil || name == nil || pkg.Type(lang) != "identifier" && pkg.Type(lang) != "package_identifier" || sc.Has(pkg.Text(src)) {
			return
		}
		if mod, ok := importNames[pkg.Text(src)]; ok {
			f.UsedExports = append(f.UsedExports, vibekill.ExportRef{
				ModulePath: mod,
				Name:       name.Text(src),
				Span:       ts.Span(filePath, n),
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
