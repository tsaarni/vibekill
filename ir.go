// Package vibekill runs tree-sitter backed checks over multi-language source
// trees. A check receives normalized syntax facts for one directory at a time,
// or for all files of one language in the run, and reports findings.
package vibekill

import "fmt"

// Pos is a 1-based source location.
type Pos struct {
	File   string
	Line   int
	Column int
	Offset int
}

// String formats Pos as file:line:column.
func (p Pos) String() string {
	if p.Column > 0 {
		return fmt.Sprintf("%s:%d:%d", p.File, p.Line, p.Column)
	}
	return fmt.Sprintf("%s:%d", p.File, p.Line)
}

// Span is a half-open source range from Start to End.
type Span struct {
	Start Pos
	End   Pos
}

// Contains reports whether other starts within s.
func (s Span) Contains(other Span) bool {
	if s.Start.File != other.Start.File {
		return false
	}
	return other.Start.Offset >= s.Start.Offset && other.Start.Offset < s.End.Offset
}

// Comment is a single source comment token.
type Comment struct {
	Span        Span
	Raw         string
	Text        string
	IsLine      bool
	IsDirective bool
}

// CommentGroup is a sequence of adjacent line comments or a single block
// comment. Text holds the joined prose with markers and directives stripped.
type CommentGroup struct {
	Span Span
	List []Comment
	Text string
}

// DeclSpan records the span of a top-level declaration for Finding.Decl.
type DeclSpan struct {
	Name string
	Span Span
}

// Import is a module or package import in a file.
type Import struct {
	ModulePath   string
	LocalName    string
	ImportedName string
	IsNamespace  bool
	IsDefault    bool
	Span         Span
}

// Export is a symbol exported by a file or package.
type Export struct {
	Name string
	Kind string
	Span Span
}

// ExportRef is a reference to a symbol imported from another module.
type ExportRef struct {
	ModulePath string
	Name       string
	Span       Span
}

// Call is a call expression inside a function body.
type Call struct {
	CalleeKey string
	Span      Span
}

// StmtUses holds the external callee keys referenced by one statement.
type StmtUses struct {
	Span Span
	Uses []string
}

// Block is a statement sequence (function body, branch, switch case) indexed
// for reuse matching.
type Block struct {
	Span   Span
	IsBody bool
	Stmts  []StmtUses
}

// StmtInfo holds the head identifiers and kind words of a statement for
// restatement detection.
type StmtInfo struct {
	HeadIdents []string
	KindWords  []string
}

// LangFinding is a purely syntactic finding emitted by a language adapter for
// language-specific idioms such as nolint, skip-test or blank-err.
type LangFinding struct {
	Check string
	Span  Span
	Msg   string
}

// Func is a normalized function or method declaration with precomputed facts.
type Func struct {
	Name           string
	DeclName       string // such as Dial or T.Get
	Receiver       string
	Span           Span
	NameSpan       Span
	SigSpan        Span
	Doc             *CommentGroup
	Exported        bool
	Private         bool
	SkipExportedDoc bool
	HasBody         bool
	IsMethod        bool
	IsStatic        bool
	Lines          int
	Complexity     int
	StmtCount      int
	Params         []string
	DeclIdents     []string // identifiers in signature for restateDoc
	Comments       []*CommentGroup
	CodeLines      map[int]bool
	Calls          []Call
	Blocks         []Block
	StmtsByLine    map[int]StmtInfo
	PassThrough    bool
	GetterField    string
	ReturnsLiteral bool
	Tokens         []string // parameters and body without comments, parameter names as $0, $1, ...
}

// Type is a normalized type, struct, interface, class or enum declaration.
type Type struct {
	Name       string
	Kind       string // struct, interface, class, type, enum
	Span       Span
	NameSpan   Span
	Doc        *CommentGroup
	Exported   bool
	DeclIdents []string // identifiers in declaration for restateDoc
	FieldCount    int
	Methods       []string
	Implements    []string
	HasSuperclass bool
}

// File is a parsed source file with normalized facts shared across checks.
type File struct {
	Path         string
	Lang         string
	PackageName  string
	ModulePath   string
	Test         bool
	Span         Span
	Doc          *CommentGroup
	Comments     []*CommentGroup
	Decls        []DeclSpan
	Imports      []Import
	Exports      []Export
	UsedExports  []ExportRef
	Funcs        []*Func
	Types        []*Type
	Idents       map[string]int
	LocalKeys    []string
	LangFindings []LangFinding
}
