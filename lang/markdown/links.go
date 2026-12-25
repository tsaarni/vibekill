// This file records the links of a Markdown file and the anchors that links can
// point to.

package markdown

import (
	"fmt"
	"html"
	"net/url"
	"regexp"
	"strings"
	"unicode"

	"github.com/odvcencio/gotreesitter"
	inlinegrammar "github.com/odvcencio/gotreesitter/grammars/markdown_inline"

	"github.com/tsaarni/vibekill"
	"github.com/tsaarni/vibekill/lang/internal/treesitter"
)

var inlineLang = inlinegrammar.Language()

func (p *parser) linksAndAnchors(root *gotreesitter.Node) {
	p.f.Anchors = map[string]bool{}
	treesitter.Walk(root, func(n *gotreesitter.Node) bool {
		switch n.Type(blockLang) {
		case "atx_heading", "setext_heading":
			p.addAnchor(slug(p.rendered(p.title(n))))
		case "html_block":
			p.htmlAnchors(n.Text(p.src))
		case "link_reference_definition":
			if to := treesitter.FindChild(n, blockLang, "link_destination"); to != nil {
				p.addLink(to.Text(p.src), p.span(n))
			}
		case "inline", "pipe_table_cell":
			p.inlineLinks(n)
			return false
		}
		return true
	})
}

func (p *parser) inlineLinks(n *gotreesitter.Node) {
	text := n.Text(p.src)
	if strings.Contains(text, "<") {
		p.htmlAnchors(text)
	}
	if !strings.Contains(text, "](") {
		return
	}
	tree, err := p.inline.Parse([]byte(text))
	if err != nil {
		return
	}
	defer tree.Release()
	start := treesitter.Span(p.path, n).Start
	treesitter.Walk(tree.RootNode(), func(link *gotreesitter.Node) bool {
		if typ := link.Type(inlineLang); typ == "inline_link" || typ == "image" {
			target := ""
			if to := treesitter.FindChild(link, inlineLang, "link_destination"); to != nil {
				target = to.Text([]byte(text))
			}
			s := treesitter.Span(p.path, link)
			p.addLink(target, vibekill.Span{Start: add(start, s.Start), End: add(start, s.End)})
		}
		return true
	})
}

func add(start, pos vibekill.Pos) vibekill.Pos {
	if pos.Line == 1 {
		pos.Column += start.Column - 1
	}
	pos.Line += start.Line - 1
	pos.Offset += start.Offset
	return pos
}

var (
	scheme = regexp.MustCompile(`^([a-zA-Z][a-zA-Z0-9+.-]*:|//)`)
	// A fragment such as L10 names a line, and one that starts with :~: a text.
	noHeading = regexp.MustCompile(`^(L\d+.*|:~:.*|top)$`)
	escaped   = regexp.MustCompile(`\\([[:punct:]])`)
)

func (p *parser) addLink(target string, s vibekill.Span) {
	target = strings.TrimSuffix(strings.TrimPrefix(target, "<"), ">")
	target = html.UnescapeString(escaped.ReplaceAllString(target, "$1"))
	// A site generator fills in the templates {{...}} and {%...%}.
	if scheme.MatchString(target) || strings.Contains(target, "{{") || strings.Contains(target, "{%") {
		return
	}
	path, fragment, _ := strings.Cut(target, "#")
	path, _, _ = strings.Cut(path, "?")
	link := vibekill.Link{Path: decoded(path), Empty: target == "", Span: s}
	if !noHeading.MatchString(fragment) {
		link.Anchor = strings.ToLower(decoded(fragment))
	}
	p.f.Links = append(p.f.Links, link)
}

func decoded(s string) string {
	if out, err := url.PathUnescape(s); err == nil {
		return out
	}
	return s
}

var (
	htmlID      = regexp.MustCompile(`(?i)<[a-z][^>]*?\s(?:id|name)\s*=\s*["']?([^"'\s>]+)`)
	htmlHeading = regexp.MustCompile(`(?is)<h[1-6][^>]*>(.*?)</h[1-6]>`)
	htmlTag     = regexp.MustCompile(`<[^>]*>`)
)

func (p *parser) htmlAnchors(text string) {
	for _, m := range htmlID.FindAllStringSubmatch(text, -1) {
		p.f.Anchors[strings.ToLower(m[1])] = true
	}
	for _, m := range htmlHeading.FindAllStringSubmatch(text, -1) {
		p.addAnchor(slug(strings.TrimSpace(html.UnescapeString(htmlTag.ReplaceAllString(m[1], "")))))
	}
}

func (p *parser) addAnchor(slug string) {
	anchor := slug
	for i := 1; p.f.Anchors[anchor]; i++ {
		anchor = fmt.Sprintf("%s-%d", slug, i)
	}
	p.f.Anchors[anchor] = true
}

func slug(title string) string {
	// These are the rules of GitHub.
	return strings.Map(func(r rune) rune {
		switch {
		case r == ' ':
			return '-'
		case r == '-' || r == '_' || unicode.In(r, unicode.L, unicode.M, unicode.N):
			return unicode.ToLower(r)
		}
		return -1
	}, title)
}

func (p *parser) rendered(text string) string {
	if !strings.ContainsAny(text, "*_`[]<&\\") {
		return text
	}
	tree, err := p.inline.Parse([]byte(text))
	if err != nil {
		return text
	}
	defer tree.Release()
	var out strings.Builder
	var write func(n *gotreesitter.Node)
	write = func(n *gotreesitter.Node) {
		switch n.Type(inlineLang) {
		// A reader sees no text for these, and only the text of a link.
		case "image", "html_tag", "emphasis_delimiter", "code_span_delimiter":
			return
		case "inline_link", "full_reference_link", "collapsed_reference_link", "shortcut_link":
			if n = treesitter.FindChild(n, inlineLang, "link_text"); n == nil {
				return
			}
		}
		at := n.StartByte()
		for i := 0; i < n.ChildCount(); i++ {
			c := n.Child(i)
			out.WriteString(text[at:c.StartByte()])
			write(c)
			at = c.EndByte()
		}
		out.WriteString(text[at:n.EndByte()])
	}
	write(tree.RootNode())
	return html.UnescapeString(out.String())
}
