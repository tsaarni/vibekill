package comments

import (
	"strings"

	"github.com/tsaarni/vibekill"
)

func restate(p *vibekill.Pass) {
	for _, f := range p.Files {
		for _, fn := range f.Funcs {
			if hasText(fn.Doc) {
				restateDoc(p, fn.Doc, fn.DeclIdents)
			}
			for _, cg := range fn.Comments {
				restateLine(p, cg, fn)
			}
		}
		for _, t := range f.Types {
			if hasText(t.Doc) {
				restateDoc(p, t.Doc, t.DeclIdents)
			}
		}
	}
}

var stopWords = map[string]bool{
	"a": true, "an": true, "and": true, "as": true, "at": true, "be": true, "by": true,
	"for": true, "from": true, "in": true, "into": true, "is": true, "it": true, "its": true,
	"of": true, "on": true, "or": true, "the": true, "then": true, "this": true, "to": true,
	"we": true, "with": true,
}

var docStopWords = map[string]bool{
	"are": true, "builds": true, "class": true, "constructs": true, "contains": true, "creates": true,
	"defines": true, "describes": true, "function": true, "given": true, "gets": true,
	"handles": true, "holds": true, "implements": true, "initializes": true, "instance": true,
	"interface": true, "makes": true, "method": true, "object": true, "provided": true, "represents": true,
	"returns": true, "sets": true, "specified": true, "stores": true, "struct": true,
	"that": true, "type": true, "value": true, "which": true,
}

var stmtWords = map[string][]string{
	"return": {"return", "returns"},
	"defer":  {"defer", "defers"},
	"go":     {"start", "starts", "goroutine", "spawn", "launch"},
	"loop":   {"loop", "loops", "iterate", "iterates", "each", "over", "every", "all"},
	"if":     {"check", "checks", "if", "whether"},
	"assign": {"set", "sets", "assign", "store", "save"},
	"inc":    {"increment", "increments", "increase", "add", "one"},
	"dec":    {"decrement", "decrements", "decrease", "subtract", "one"},
	"call":   {"call", "calls", "invoke"},
	"throw":  {"throw", "throws", "raise", "raises"},
	"await":  {"wait", "waits", "await", "awaits"},
}

func restateLine(p *vibekill.Pass, cg *vibekill.CommentGroup, fn *vibekill.Func) {
	line := cg.Span.End.Line
	if len(cg.List) != 1 || !cg.List[0].IsLine || cg.List[0].IsDirective || fn.CodeLines[line] {
		return
	}
	info, ok := fn.StmtsByLine[line+1]
	if !ok {
		return
	}
	text := cg.Text
	if len(strings.Fields(text)) < 2 || strings.ContainsAny(text, "<>=") {
		return
	}
	words := contentWords(text, nil)
	if len(words) == 0 || len(words) > 5 {
		return
	}
	parts := identParts(info.HeadIdents)
	for _, kind := range info.KindWords {
		for _, w := range stmtWords[kind] {
			parts[w] = true
		}
	}
	if allMatch(words, parts) {
		p.Report(cg.Span, "comment repeats the code on the next line")
	}
}

func restateDoc(p *vibekill.Pass, doc *vibekill.CommentGroup, idents []string) {
	parts := identParts(idents)
	if allMatch(contentWords(doc.Text, docStopWords), parts) {
		p.Report(doc.Span, "doc comment repeats the names in the declaration: say what it is for")
	}
}

func contentWords(text string, extra map[string]bool) []string {
	var words []string
	for _, w := range splitWords(text) {
		if !stopWords[w] && !extra[w] {
			words = append(words, w)
		}
	}
	return words
}

func identParts(idents []string) map[string]bool {
	parts := map[string]bool{}
	for _, id := range idents {
		for _, p := range splitIdent(id) {
			if p != "" {
				parts[p] = true
			}
		}
	}
	return parts
}

func allMatch(words []string, parts map[string]bool) bool {
	for _, w := range words {
		if !matchesAny(w, parts) {
			return false
		}
	}
	return true
}

func matchesAny(w string, parts map[string]bool) bool {
	w = strings.TrimSuffix(w, "s")
	for p := range parts {
		p = strings.TrimSuffix(p, "s")
		if w == p || len(p) >= 3 && strings.HasPrefix(w, p) || len(w) >= 3 && strings.HasPrefix(p, w) {
			return true
		}
	}
	return false
}

func splitWords(s string) []string {
	return strings.FieldsFunc(strings.ToLower(s), func(r rune) bool {
		return (r < 'a' || r > 'z') && (r < '0' || r > '9')
	})
}

func splitIdent(name string) []string {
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
