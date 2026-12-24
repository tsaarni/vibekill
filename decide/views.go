// This file defines the views, which select the code that a question is about.

package decide

import (
	"strings"

	"github.com/tsaarni/vibekill"
)

// Subject is a piece of code that a question is asked about.
type Subject struct {
	// Pos is where a hint is printed.
	Pos vibekill.Pos
	// Span is the code that is sent. With -diff, one of its lines must have
	// changed.
	Span vibekill.Span
	// Name is the name of the declaration, such as Dial or T.Get, or the
	// title of a test.
	Name string
	// Text is the source at Span.
	Text string
	// Exported is whether the declaration is exported, in a view with
	// byExport.
	Exported bool
}

// view selects the subjects in a file. Text is left empty, as Cases sets it.
type view struct {
	subjects func(*vibekill.File) []Subject
	// byExport is whether a question can use the field exported.
	byExport bool
}

// views holds the views by the name that a question gives.
var views = map[string]view{
	"comment":  {subjects: comments, byExport: true},
	"function": {subjects: functions, byExport: true},
	"test":     {subjects: tests},
}

// comments returns the comments above functions, each with its function. One
// comment can be above several functions, such as the TypeScript declaration
// const a = () => 1, b = () => 2. They are one subject, which is exported if
// one of them is. It returns nothing for test files.
func comments(f *vibekill.File) []Subject {
	if f.Test {
		return nil
	}
	var out []Subject
	index := map[*vibekill.CommentGroup]int{}
	for _, fn := range f.Funcs {
		if !hasText(fn.Doc) || !fn.HasBody {
			continue
		}
		i, ok := index[fn.Doc]
		if !ok {
			i = len(out)
			index[fn.Doc] = i
			out = append(out, Subject{Pos: fn.Doc.Span.Start, Span: withDoc(fn.Doc, fn.Span), Name: fn.DeclName})
		}
		s := &out[i]
		if fn.Span.End.Offset > s.Span.End.Offset {
			s.Span.End = fn.Span.End
		}
		s.Exported = s.Exported || fn.Exported
	}
	return out
}

// functions returns the functions with their comments. It returns nothing for
// test files.
func functions(f *vibekill.File) []Subject {
	if f.Test {
		return nil
	}
	var out []Subject
	for _, fn := range f.Funcs {
		if fn.HasBody {
			out = append(out, Subject{Pos: fn.Span.Start, Span: withDoc(fn.Doc, fn.Span), Name: fn.DeclName, Exported: fn.Exported})
		}
	}
	return out
}

func tests(f *vibekill.File) []Subject {
	var out []Subject
	for _, t := range f.Tests {
		out = append(out, Subject{Pos: t.Span.Start, Span: withDoc(t.Doc, t.Span), Name: t.Name})
	}
	return out
}

func withDoc(doc *vibekill.CommentGroup, s vibekill.Span) vibekill.Span {
	if hasText(doc) {
		s.Start = doc.Span.Start
	}
	return s
}

func hasText(doc *vibekill.CommentGroup) bool {
	return doc != nil && strings.TrimSpace(doc.Text) != ""
}
