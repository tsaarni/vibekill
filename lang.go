// This file defines the Language interface that adapters implement, and the
// comment helpers they share.

package vibekill

import (
	"bytes"
	"slices"
	"strings"
)

// Fact is something that a language records about its files. A check names the
// one it needs, and does not run on languages without it.
type Fact int

// The facts that languages record.
const (
	// Code is functions, types, imports and comments. Every programming
	// language records them.
	Code Fact = iota
	// PackageDocs tells that a package has a comment of its own, which is
	// File.Doc in one of its files.
	PackageDocs
	// Interfaces are types of the kind interface.
	Interfaces
	// Getters are methods with Func.GetterField.
	Getters
	// LiteralConstructors are functions with Func.ReturnsLiteral.
	LiteralConstructors
	// DiscardedErrors are idioms of the kind DiscardedError.
	DiscardedErrors
	// EmptyCatches are idioms of the kind EmptyCatch.
	EmptyCatches
	// RecoveredPanics are idioms of the kind RecoveredPanic.
	RecoveredPanics
	// Sections are the File.Sections of a document.
	Sections
	// Links are the File.Links and File.Anchors of a document.
	Links
)

// Capabilities describes language conventions that shared checks adapt to.
type Capabilities struct {
	// Provides holds the facts that the language records.
	Provides []Fact
	// HiddenDirs tells that files in directories with a name that starts with a
	// dot are read too.
	HiddenDirs bool
	// PackageScoped tells that the files of a directory form one package, and
	// not a module each.
	PackageScoped bool
	// DocRequiresNamePrefix tells that a doc comment starts with the name of
	// what it documents.
	DocRequiresNamePrefix bool
	// RequireExportedTypeDoc tells that every exported type needs a comment.
	RequireExportedTypeDoc bool
	// FileScopedUnexported tells that only the same file can use a name that is
	// not exported.
	FileScopedUnexported bool
	// SingleUsePrivateMethods tells that Func.Private is known, so that private
	// methods can be checked for having one caller.
	SingleUsePrivateMethods bool
	// RepoScopedInterfaces tells that the implementations of an interface are
	// usually in other directories than the interface.
	RepoScopedInterfaces bool
	// InterfaceMethods holds the names of well-known methods, which need no
	// comment.
	InterfaceMethods map[string]bool
	// GenericPackages holds the packages that code of any kind uses, so that
	// calling them does not make two functions similar.
	GenericPackages map[string]bool
}

// ParseContext caches per-run discovery data such as the roots of modules
// across files of a language.
type ParseContext struct {
	Data map[string]any
}

// Language adapts the tree-sitter grammar of one language to the
// normalized IR.
type Language interface {
	Name() string
	Aliases() []string
	MatchFile(path string) bool
	// Compiled reports whether path is the compiled form of another file in
	// siblings, the files of its directory that match. It is then not checked.
	Compiled(path string, siblings []string) bool
	// Generated reports whether src starts with a comment that says that a tool
	// wrote the file. It is then not checked.
	Generated(src []byte) bool
	SkipDir(name string) bool
	Parse(path string, src []byte, ctx *ParseContext) (*File, error)
	Caps() Capabilities
}

// Provides reports whether l records what a check needs.
func Provides(l Language, need Fact) bool { return slices.Contains(l.Caps().Provides, need) }

func dropCompiled(l Language, paths []string) []string {
	return slices.DeleteFunc(slices.Clone(paths), func(path string) bool { return l.Compiled(path, paths) })
}

// IsStandaloneComment reports whether cg begins on a line with only whitespace
// before it, so trailing inline comments are not treated as doc comments.
func IsStandaloneComment(src []byte, cg *CommentGroup) bool {
	if cg == nil || cg.Span.Start.Offset < 0 || cg.Span.Start.Offset > len(src) {
		return false
	}
	lineStart := bytes.LastIndexByte(src[:cg.Span.Start.Offset], '\n') + 1
	return len(bytes.TrimSpace(src[lineStart:cg.Span.Start.Offset])) == 0
}

// GroupComments merges consecutive line comments separated only by whitespace
// on adjacent lines into groups, keeping each block comment as its own group.
func GroupComments(src []byte, comments []Comment) []*CommentGroup {
	var groups []*CommentGroup
	for _, c := range comments {
		if c.IsLine && len(groups) > 0 {
			prev := groups[len(groups)-1]
			last := prev.List[len(prev.List)-1]
			if last.IsLine && continues(src, last, c) {
				prev.List = append(prev.List, c)
				prev.Span.End = c.Span.End
				continue
			}
		}
		groups = append(groups, &CommentGroup{
			Span: c.Span,
			List: []Comment{c},
		})
	}
	for _, g := range groups {
		var lines []string
		for _, c := range g.List {
			if c.IsDirective {
				continue
			}
			lines = append(lines, c.Text)
		}
		g.Text = strings.TrimSpace(strings.Join(lines, "\n"))
	}
	return groups
}

func continues(src []byte, last, c Comment) bool {
	if c.Span.Start.Line != last.Span.End.Line+1 || last.Span.End.Offset > c.Span.Start.Offset || c.Span.Start.Offset > len(src) {
		return false
	}
	return len(bytes.TrimSpace(src[last.Span.End.Offset:c.Span.Start.Offset])) == 0
}
