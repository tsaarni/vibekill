// This file defines the views, which select the code that a question is about.

package decision

import (
	"path/filepath"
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
	// Above holds the headings that a section is under, or the header of the class
	// of a method. It is sent before the code.
	Above []vibekill.Span
	// Text is the source at Above and Span.
	Text string
	// Exported is whether the declaration is exported, in a view with
	// byExport.
	Exported bool
}

// view selects the subjects in a file. Text is left empty, as Cases sets it.
type view struct {
	reads    vibekill.Fact
	subjects func(*vibekill.File) []Subject
	byExport bool
}

// views holds the views by the name that a question gives.
var views = map[string]view{
	"comment":  {subjects: comments, byExport: true},
	"file":     {subjects: wholeFile},
	"function": {subjects: functions, byExport: true},
	"section":  {subjects: sections, reads: vibekill.Sections},
	"test":     {subjects: tests},
}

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
			out = append(out, Subject{Pos: fn.Doc.Span.Start, Span: withDoc(fn.Doc, fn.Span), Name: fn.DeclName, Above: classHeader(f, fn)})
		}
		s := &out[i]
		if fn.Span.End.Offset > s.Span.End.Offset {
			s.Span.End = fn.Span.End
		}
		s.Exported = s.Exported || fn.Exported
	}
	return out
}

func functions(f *vibekill.File) []Subject {
	if f.Test {
		return nil
	}
	var out []Subject
	for _, fn := range f.Funcs {
		if fn.HasBody {
			out = append(out, Subject{Pos: fn.Span.Start, Span: withDoc(fn.Doc, fn.Span), Name: fn.DeclName, Above: classHeader(f, fn), Exported: fn.Exported})
		}
	}
	for _, h := range f.Handlers {
		out = append(out, Subject{Pos: h.Span.Start, Span: withDoc(h.Doc, h.Span), Name: h.Name, Exported: h.Exported})
	}
	return out
}

func classHeader(f *vibekill.File, fn *vibekill.Func) []vibekill.Span {
	// Several types of a file can have the same name.
	for _, t := range f.Types {
		if fn.IsMethod && t.Name == fn.Receiver && t.Span.Contains(fn.Span) {
			return t.Header
		}
	}
	return nil
}

func wholeFile(f *vibekill.File) []Subject {
	if f.Test {
		return nil
	}
	at := vibekill.Pos{File: f.Path, Line: 1, Column: 1}
	return []Subject{{Pos: at, Span: vibekill.Span{Start: at, End: f.Span.End}, Name: filepath.Base(f.Path)}}
}

func tests(f *vibekill.File) []Subject {
	var out []Subject
	for _, t := range f.Tests {
		out = append(out, Subject{Pos: t.Span.Start, Span: withDoc(t.Doc, t.Span), Name: t.Name})
	}
	return out
}

func sections(f *vibekill.File) []Subject {
	var out []Subject
	for _, s := range f.Sections {
		if s.HasBody {
			out = append(out, Subject{Pos: s.Span.Start, Span: s.Span, Name: s.Title, Above: s.Above})
		}
	}
	return out
}

func withDoc(doc *vibekill.CommentGroup, s vibekill.Span) vibekill.Span {
	if hasText(doc) {
		return s.Cover(doc.Span)
	}
	return s
}

func hasText(doc *vibekill.CommentGroup) bool {
	return doc != nil && strings.TrimSpace(doc.Text) != ""
}
