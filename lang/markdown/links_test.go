package markdown_test

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
)

// TestLinks checks which links are recorded, where, and what they point to.
func TestLinks(t *testing.T) {
	src := `# To [a](../a.md "A")

![](/img/b%20c.png?raw=true) [d](<d e.md#F-g>) **[h](#H)** [i]()
> quote
> [j](j\_k.md)

| [l](l/) |
|---|
| [m](m.go#L10-L12) [n](n.md#:~:text=x) |

[o]: o.md

[web](https://a.b/c.md) [mail](mailto:a@b.c) <https://a.b> [host](//a.b/c) [[wiki]]
[t]({{site.url}}/x.md) [u]({{< ref "x.md" >}}) ` + "`[code](x.md)`" + ` \[no](x.md) [ref][o]

` + "```md\n[code](x.md)\n```\n"
	var got []string
	for _, l := range parse(t, "docs/a.md", src).Links {
		got = append(got, fmt.Sprintf("%d:%d-%d:%d %q %q %t", l.Span.Start.Line, l.Span.Start.Column, l.Span.End.Line, l.Span.End.Column, l.Path, l.Anchor, l.Empty))
		if text := src[l.Span.Start.Offset:l.Span.End.Offset]; !strings.HasPrefix(text, "[") && !strings.HasPrefix(text, "![") {
			t.Errorf("the text of a link is %q", text)
		}
	}
	want := []string{
		`1:6-1:22 "../a.md" "" false`,
		`3:1-3:29 "/img/b c.png" "" false`,
		`3:30-3:47 "d e.md" "f-g" false`,
		`3:50-3:57 "" "h" false`,
		`3:60-3:65 "" "" true`,
		`5:3-5:15 "j_k.md" "" false`,
		`7:3-7:10 "l/" "" false`,
		`9:3-9:20 "m.go" "" false`,
		`9:21-9:40 "n.md" "" false`,
		`11:1-11:10 "o.md" "" false`,
	}
	if !slices.Equal(got, want) {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if f := parse(t, "a.mdx", src); f.Links != nil || f.Anchors != nil {
		t.Errorf("MDX has links %v and anchors %v, want none", f.Links, f.Anchors)
	}
}

// TestAnchors compares the anchors with those that GitHub gives to the same
// headings.
func TestAnchors(t *testing.T) {
	for src, want := range map[string][]string{
		"# Exit codes\n## Exit codes\n# Exit-codes 1\n": {"exit-codes", "exit-codes-1", "exit-codes-1-1"},
		"# What's *new* in `a_b.go`? #\n":               {"whats-new-in-a_bgo"},
		"# :rocket: Go 🚀 & C++\n":                       {"rocket-go---c"},
		"# Über 安装\n":                                   {"über-安装"},
		"# See [the *docs*](a.md \"b\") ![x](y.png)\n":  {"see-the-docs-"},
		"# Clone <!-- not in the contents -->\n":        {"clone-"},
		"Two\n===\n\n- # In a list\n\n> # In a quote\n": {"in-a-list", "in-a-quote", "two"},
		"<h2 align=\"center\">Foo &amp; <b>Bar</b></h2>\n\ntext <a name='Here'></a>\n\n<div id=top2>\n</div>\n": {"foo--bar", "here", "top2"},
	} {
		if got := slices.Sorted(maps.Keys(parse(t, "a.md", src).Anchors)); !slices.Equal(got, want) {
			t.Errorf("anchors of %q = %q, want %q", src, got, want)
		}
	}
}
