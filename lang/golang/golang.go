// Package golang adapts Go source files to vibekill's normalized IR using
// pure-Go Tree-sitter.
package golang

import (
	"cmp"
	"fmt"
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
)

// Language implements vibekill.Language for Go source files.
type Language struct{}

// New returns a Go language adapter.
func New() Language { return Language{} }

// Name returns "go".
func (Language) Name() string { return "go" }

// MatchFile reports whether path is a Go source file.
func (Language) MatchFile(path string) bool { return strings.HasSuffix(path, ".go") }

// SkipDir reports whether directory name should be skipped for Go trees.
func (Language) SkipDir(name string) bool { return name == "testdata" || name == "vendor" }

// Caps returns Go's language capabilities and conventions.
func (Language) Caps() vibekill.Capabilities {
	return vibekill.Capabilities{
		HasPackageDoc:         true,
		DocRequiresNamePrefix: true,
		InterfaceMethods:      interfaceMethods,
		GenericPackages:       genericPackages,
	}
}

var interfaceMethods = map[string]bool{
	"Close": true, "Error": true, "Format": true, "GoString": true, "Len": true, "Less": true,
	"MarshalJSON": true, "MarshalText": true, "MarshalYAML": true, "Read": true, "ServeHTTP": true,
	"String": true, "Swap": true, "UnmarshalJSON": true, "UnmarshalText": true, "UnmarshalYAML": true,
	"Unwrap": true, "Write": true,
}

var genericPackages = map[string]bool{
	"cmp": true, "errors": true, "fmt": true, "maps": true, "slices": true, "sort": true,
}

var goLang = gogrammar.Language()

func getParser(ctx *vibekill.ParseContext) *gotreesitter.Parser {
	if ctx != nil {
		if p, ok := ctx.Data["go.parser"].(*gotreesitter.Parser); ok {
			return p
		}
	}
	p := gotreesitter.NewParser(goLang)
	if ctx != nil {
		ctx.Data["go.parser"] = p
	}
	return p
}

// Parse parses a Go source file with Tree-sitter and returns its normalized IR.
func (Language) Parse(filePath string, src []byte, ctx *vibekill.ParseContext) (*vibekill.File, error) {
	lang := goLang
	parser := getParser(ctx)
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

	pkgs := getPackages(ctx)
	modPath := pkgs.of(filepath.Dir(filePath))
	f := &vibekill.File{
		Path:       filePath,
		Lang:       "go",
		ModulePath: modPath,
		Test:       strings.HasSuffix(filePath, "_test.go"),
		Span:       nodeSpan(filePath, root),
		Idents:     map[string]int{},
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
				IsDirective: isGoDirective(raw),
			})
			return false
		case "identifier", "type_identifier", "field_identifier", "package_identifier":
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

	importNames := map[string]string{}

	// Process top-level declarations.
	for i := 0; i < root.ChildCount(); i++ {
		child := root.Child(i)
		switch child.Type(lang) {
		case "package_clause":
			if pkgID := findChildByType(child, lang, "package_identifier"); pkgID != nil {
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
	walk(root, func(n *gotreesitter.Node) bool {
		if n.Type(lang) == "struct_type" {
			walk(n, func(fn *gotreesitter.Node) bool {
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

func nodeSpan(path string, n *gotreesitter.Node) vibekill.Span {
	sp := n.StartPoint()
	ep := n.EndPoint()
	return vibekill.Span{
		Start: vibekill.Pos{File: path, Line: int(sp.Row) + 1, Column: int(sp.Column) + 1, Offset: int(n.StartByte())},
		End:   vibekill.Pos{File: path, Line: int(ep.Row) + 1, Column: int(ep.Column) + 1, Offset: int(n.EndByte())},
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

func extractImports(decl *gotreesitter.Node, lang *gotreesitter.Language, filePath string, src []byte, f *vibekill.File, importNames map[string]string) {
	walk(decl, func(n *gotreesitter.Node) bool {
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
			Span:       nodeSpan(filePath, n),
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
	walk(decl, func(n *gotreesitter.Node) bool {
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
		fieldCount := 0
		var methods []string
		if typeNode != nil {
			switch typeNode.Type(lang) {
			case "struct_type":
				kind = "struct"
				fieldCount = countStructFields(typeNode, lang)
			case "interface_type":
				kind = "interface"
				methods = interfaceMethodNames(typeNode, lang, src)
			}
		}
		typ := &vibekill.Type{
			Name:       name,
			Kind:       kind,
			Span:       nodeSpan(path, n),
			NameSpan:   nodeSpan(path, nameNode),
			Doc:        doc,
			Exported:   public && isExported(name),
			DeclIdents: collectIdents(n, lang, src),
			FieldCount: fieldCount,
			Methods:    methods,
		}
		f.Types = append(f.Types, typ)
		if public && isExported(name) {
			f.Exports = append(f.Exports, vibekill.Export{Name: name, Kind: "type", Span: typ.NameSpan})
		}
		return false
	})
	if firstName != "" {
		f.Decls = append(f.Decls, vibekill.DeclSpan{Name: firstName, Span: nodeSpan(path, decl)})
	}
}

func countStructFields(st *gotreesitter.Node, lang *gotreesitter.Language) int {
	n := 0
	for i := 0; i < st.ChildCount(); i++ {
		c := st.Child(i)
		if c.Type(lang) == "field_declaration_list" {
			for j := 0; j < c.ChildCount(); j++ {
				if c.Child(j).Type(lang) == "field_declaration" {
					n++
				}
			}
		}
	}
	return n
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
	walk(decl, func(n *gotreesitter.Node) bool {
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
					f.Exports = append(f.Exports, vibekill.Export{Name: name, Kind: kind, Span: nodeSpan(path, id)})
				}
			}
		}
		return false
	})
	if firstName != "" {
		f.Decls = append(f.Decls, vibekill.DeclSpan{Name: firstName, Span: nodeSpan(path, decl)})
	}
}

func collectIdents(n *gotreesitter.Node, lang *gotreesitter.Language, src []byte) []string {
	var idents []string
	walk(n, func(c *gotreesitter.Node) bool {
		t := c.Type(lang)
		if t == "func_literal" {
			return false
		}
		switch t {
		case "identifier", "type_identifier", "field_identifier", "package_identifier":
			idents = append(idents, c.Text(src))
		}
		return true
	})
	return idents
}

func collectUsedExports(root *gotreesitter.Node, lang *gotreesitter.Language, filePath string, src []byte, importNames map[string]string, f *vibekill.File) {
	walkScoped(root, lang, src, &scope{}, func(n *gotreesitter.Node, sc *scope) {
		if n.Type(lang) != "selector_expression" {
			return
		}
		op := n.ChildByFieldName("operand", lang)
		field := n.ChildByFieldName("field", lang)
		if op != nil && field != nil && op.Type(lang) == "identifier" {
			pkgName := op.Text(src)
			if !sc.has(pkgName) {
				if mod, ok := importNames[pkgName]; ok {
					f.UsedExports = append(f.UsedExports, vibekill.ExportRef{
						ModulePath: mod,
						Name:       field.Text(src),
						Span:       nodeSpan(filePath, n),
					})
				}
			}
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
