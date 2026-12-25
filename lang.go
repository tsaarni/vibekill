// This file defines the Language interface that adapters implement, and the
// comment helpers they share.

package vibekill

import (
	"bytes"
	"slices"
	"strings"
)

// Capabilities describes language conventions that shared checks adapt to.
type Capabilities struct {
	HasPackageDoc           bool
	PackageScoped           bool
	DocRequiresNamePrefix   bool
	RequireExportedTypeDoc  bool
	FileScopedUnexported    bool
	SingleUsePrivateMethods bool
	RepoScopedInterfaces    bool
	InterfaceMethods        map[string]bool
	GenericPackages         map[string]bool
}

// ParseContext caches per-run discovery data such as module roots or tsconfig
// mappings across files of a language.
type ParseContext struct {
	Data map[string]any
}

// Language adapts one programming language's tree-sitter grammar to the
// normalized IR.
type Language interface {
	Name() string
	Aliases() []string
	MatchFile(path string) bool
	// Compiled reports whether path is the compiled form of another file in
	// siblings, the files of its directory that match. It is then not checked.
	Compiled(path string, siblings []string) bool
	SkipDir(name string) bool
	Parse(path string, src []byte, ctx *ParseContext) (*File, error)
	Caps() Capabilities
}

func dropCompiled(l Language, paths []string) []string {
	return slices.DeleteFunc(slices.Clone(paths), func(path string) bool { return l.Compiled(path, paths) })
}

// IsGenerated reports whether src begins with a standard generated-file header
// comment before any non-comment code.
func IsGenerated(src []byte) bool {
	inBlock := false
	for _, rawLine := range bytes.Split(src, []byte("\n")) {
		trimmed := strings.TrimSpace(string(rawLine))
		if trimmed == "" {
			continue
		}
		if inBlock {
			if strings.Contains(trimmed, "@generated") || (strings.Contains(trimmed, "Code generated") && strings.Contains(trimmed, "DO NOT EDIT.")) {
				return true
			}
			if strings.Contains(trimmed, "*/") {
				inBlock = false
			}
			continue
		}
		if strings.HasPrefix(trimmed, "//") {
			if strings.HasPrefix(trimmed, "// Code generated ") && strings.HasSuffix(trimmed, " DO NOT EDIT.") {
				return true
			}
			if trimmed == "// @generated" || strings.HasPrefix(trimmed, "// @generated ") {
				return true
			}
			continue
		}
		if strings.HasPrefix(trimmed, "/*") {
			if strings.Contains(trimmed, "@generated") || (strings.Contains(trimmed, "Code generated") && strings.Contains(trimmed, "DO NOT EDIT.")) {
				return true
			}
			if !strings.Contains(trimmed, "*/") {
				inBlock = true
			}
			continue
		}
		// The scan stops at the first non-comment line, so comments inside code
		// never count.
		return false
	}
	return false
}

// StripCommentText removes comment delimiters (//, /* */, and leading JSDoc *)
// and returns the prose text along with whether the raw token is a line comment.
func StripCommentText(raw string) (string, bool) {
	if text, ok := strings.CutPrefix(raw, "//"); ok {
		return strings.TrimPrefix(text, " "), true
	}
	if len(raw) >= 4 && strings.HasPrefix(raw, "/*") && strings.HasSuffix(raw, "*/") {
		body := raw[2 : len(raw)-2]
		isJSDoc := strings.HasPrefix(body, "*")
		if isJSDoc {
			body = body[1:]
		}
		lines := strings.Split(body, "\n")
		for i, line := range lines {
			t := strings.TrimSpace(line)
			if isJSDoc || strings.HasPrefix(t, "*") {
				t = strings.TrimPrefix(t, "*")
				t = strings.TrimPrefix(t, " ")
			}
			lines[i] = t
		}
		return strings.TrimSpace(strings.Join(lines, "\n")), false
	}
	return raw, false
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
