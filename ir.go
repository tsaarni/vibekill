// Package vibekill runs tree-sitter backed checks over multi-language source
// trees. A check receives normalized syntax facts for one directory at a time,
// or for all files of one language in the run, and reports findings.
package vibekill

import (
	"fmt"
	"strings"
)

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

// Cover returns the smallest span that holds both s and other, which are in the
// same file.
func (s Span) Cover(other Span) Span {
	if other.Start.Offset < s.Start.Offset {
		s.Start = other.Start
	}
	if other.End.Offset > s.End.Offset {
		s.End = other.End
	}
	return s
}

// Comment is a single source comment token.
type Comment struct {
	Span Span
	// Text is the comment without its delimiters.
	Text string
	// Tags is the end of Text from the first tag on, such as @param in Java. It
	// is empty for a comment without tags.
	Tags string
	// IsLine tells that the comment ends with its line, so that adjacent ones
	// belong together.
	IsLine bool
	// IsDoc tells that the syntax marks the comment as documentation, as
	// /** does in Java. Its text can have markup, such as headings. The Doc of
	// a declaration can be any comment, also one without this syntax.
	IsDoc bool
	// IsDirective tells that the comment is for a tool and not for people.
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
	ModulePath string
	// Library is the library of the module, as a rule about external
	// imports names it: the Go module, such as
	// github.com/odvcencio/gotreesitter, or std for the Go standard library;
	// the npm package, such as react or @scope/pkg; or the first two names of
	// a Java package, such as org.keycloak. It is empty for an import of a
	// file by its path.
	Library      string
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
	// Args is the number of arguments passed.
	Args int
	// EmptyArgs is the number of arguments that are nil, null or undefined
	// literals.
	EmptyArgs int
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

// IdiomKind is what an Idiom is.
type IdiomKind int

// The idioms that languages record.
const (
	// SilencedLinter is a comment or an annotation that turns off a linter or
	// typechecker.
	SilencedLinter IdiomKind = iota
	SkippedTest
	// DiscardedError is an error that is assigned to nothing, as in _ = err.
	DiscardedError
	EmptyCatch
	// LoggedAndPassedOn is an error that is logged and also returned or
	// rethrown.
	LoggedAndPassedOn
	// FailedToMessage is an error message that starts with "failed to".
	FailedToMessage
	RecoveredPanic
)

// Idiom is a pattern that is written differently in each language, such as a
// skipped test. Languages record where they see one, and checks report it.
type Idiom struct {
	Kind IdiomKind
	Span Span
}

// Func is a normalized function or method declaration with precomputed facts.
type Func struct {
	Name string
	// Unnamed tells that the code gives the function no name, as in the
	// TypeScript export default () => 1. Name is then a word of the language.
	Unnamed bool
	// Entry tells that the language calls the function by its name, such as
	// main in Go.
	Entry bool
	// DeclName is the declaration name, such as Dial or T.Get.
	DeclName string
	Receiver string
	Span     Span
	NameSpan Span
	SigSpan  Span
	Doc      *CommentGroup
	Exported bool
	Private  bool
	// Required tells that something else decides the name and the parameters,
	// such as the method that this one overrides, or the language for __eq__
	// in Python.
	Required   bool
	HasBody    bool
	IsMethod   bool
	IsStatic   bool
	Lines      int
	Complexity int
	// OwnComplexity is the complexity without nested functions and classes.
	OwnComplexity int
	StmtCount     int
	Params        []string
	// ParamTypes holds the type of each of Params as written, or "" for a type
	// not written.
	ParamTypes []string
	// DeclIdents holds the identifiers in the signature, for the check
	// comment/adds-nothing.
	DeclIdents     []string
	Comments       []*CommentGroup
	CodeLines      map[int]bool
	Calls          []Call
	Blocks         []Block
	StmtsByLine    map[int]StmtInfo
	PassThrough    bool
	GetterField    string
	ReturnsLiteral bool
	// Tokens holds the tokens of the parameters and body without comments,
	// with parameter names as $0, $1, and so on.
	Tokens []string
	// Code holds the tokens of the body without comments, for finding copied
	// blocks.
	Code       []Token
	Conditions []Condition
}

// Condition is a boolean expression of at least three terms joined by
// logical operators.
type Condition struct {
	Span  Span
	Terms int
}

// Token is a token of a function body. Ident marks names, which copies tend
// to rename; string literals are all "$str". Flow marks the tokens that branch,
// loop, return or join conditions.
type Token struct {
	Text   string
	Line   int
	Offset int
	Ident  bool
	Flow   bool
}

// Type is a normalized type, struct, interface, class or enum declaration.
type Type struct {
	Name string
	// Kind is struct, interface, class, type or enum.
	Kind     string
	Span     Span
	NameSpan Span
	// Header holds what a class says about all its methods: the declaration up to
	// the body with its annotations or decorators, and in Python the values of
	// its attributes. It is empty in Go, where methods are outside the type.
	Header   []Span
	Doc      *CommentGroup
	Exported bool
	// DeclIdents holds the identifiers in the declaration, for the check
	// comment/adds-nothing.
	DeclIdents []string
	// Fields holds the fields of a struct or class.
	Fields  []Field
	Methods []string
	// Implements holds the interfaces that the declaration names. A Python class
	// implements a protocol by its special methods, so it has those, such as
	// __enter__.
	Implements []string
	// Bases holds the names of the types that this one builds on, without their
	// package or type arguments: superclasses, and embedded types in Go.
	Bases []string
}

// Field is a variable declared in a struct or class, with what is written
// about it.
type Field struct {
	// Name is the field name, or the type name of an embedded field.
	Name     string
	Exported bool
	// Comments holds the comment above the field and the one at the end of its
	// line. Fields declared together, such as a, b int, share them.
	Comments []*CommentGroup
}

// Test is a test function or, in TypeScript, a call such as it("...", fn).
type Test struct {
	// Name is the name of the function or the title of the call.
	Name string
	Span Span
	// Doc is the comment above the test, or nil.
	Doc *CommentGroup
}

// Handler is a statement outside any function that passes a function to a call,
// such as app.get("/users", (req, res) => ...) in TypeScript. The function is not
// one of the Funcs of the file.
type Handler struct {
	// Name is the variable that holds the result, or the call with its first
	// argument if that is a string, such as app.get("/users").
	Name string
	Span Span
	// Doc is the comment above the statement, or nil.
	Doc      *CommentGroup
	Exported bool
}

// Section is a heading of a document with the text up to the next heading, or the
// text before the first heading.
type Section struct {
	// Title is the text of the heading as written, on one line. The text before
	// the first heading has the name of the file.
	Title string
	Span  Span
	// Above holds the headings that the section is under, with the highest
	// first.
	Above []Span
	// HasBody is false for a heading without text of its own.
	HasBody bool
}

// Link is a link of a document to a file, or to a place in one. Links to other
// addresses, such as web pages, are not recorded.
type Link struct {
	// Path is the target without the anchor. It is relative to the directory of
	// the document, or to the root of the repository if it starts with a slash.
	// It is empty for a link to the document itself.
	Path string
	// Anchor is the place in the target, such as a heading, in lower case. It is
	// empty if the link names none.
	Anchor string
	// Empty tells that the link has no target at all.
	Empty bool
	Span  Span
}

// File is a parsed source file with normalized facts shared across checks.
type File struct {
	Path        string
	PackageName string
	ModulePath  string
	Test        bool
	Span        Span
	Doc         *CommentGroup
	Comments    []*CommentGroup
	Decls       []DeclSpan
	Imports     []Import
	Exports     []Export
	UsedExports []ExportRef
	Funcs       []*Func
	Types       []*Type
	Tests       []Test
	Handlers    []Handler
	Sections    []Section
	Links       []Link
	// Anchors holds the places in a document that a link can name, in lower case.
	// It is nil if they are not known.
	Anchors   map[string]bool
	Idents    map[string]int
	LocalKeys []string
	Idioms    []Idiom

	src []byte
}

// Text returns the source code between two positions of the file.
func (f *File) Text(s Span) string {
	return string(f.src[s.Start.Offset:s.End.Offset])
}

// AddIdiom records that the code at s has a pattern that a check may report,
// such as a skipped test or an ignored error.
func (f *File) AddIdiom(kind IdiomKind, s Span) {
	f.Idioms = append(f.Idioms, Idiom{kind, s})
}

// MethodSets returns the method names of each non-interface type in files,
// by type name, from both type declarations and methods declared outside them.
func MethodSets(files []*File) map[string]map[string]bool {
	sets := map[string]map[string]bool{}
	add := func(typ, m string) {
		if sets[typ] == nil {
			sets[typ] = map[string]bool{}
		}
		sets[typ][m] = true
	}
	for _, f := range files {
		for _, fn := range f.Funcs {
			if fn.IsMethod && fn.Receiver != "" {
				add(fn.Receiver, fn.Name)
			}
		}
		for _, t := range f.Types {
			if t.Kind != "interface" {
				for _, m := range t.Methods {
					add(t.Name, m)
				}
			}
		}
	}
	return sets
}

// IdentWords splits an identifier into lowercase words at camelCase humps
// and underscores.
func IdentWords(name string) []string {
	var parts []string
	start := 0
	for i := 1; i < len(name); i++ {
		lower := name[i-1] >= 'a' && name[i-1] <= 'z'
		if lower && name[i] >= 'A' && name[i] <= 'Z' || name[i] == '_' {
			parts = append(parts, name[start:i])
			start = i
		}
	}
	parts = append(parts, name[start:])
	for i, p := range parts {
		parts[i] = strings.ToLower(strings.Trim(p, "_"))
	}
	return parts
}
