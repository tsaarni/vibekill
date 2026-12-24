// This file checks the imports between directories against the import rules in
// the config file.

package deps

import (
	"cmp"
	"fmt"
	"maps"
	"path"
	"slices"
	"strings"

	"github.com/tsaarni/vibekill"
	"github.com/tsaarni/vibekill/internal/git"
)

// Rules holds the import rules of a project, one for each line of the config
// file. Without rules, the checks report nothing.
//
// A directory that a rule covers may import only the directories that the
// rule lists. A rule covers a directory with everything inside it, and the
// most specific rule for a directory decides: the one with the longest path,
// then the one with the fewest wildcards. Imports inside the directory of one
// rule are not checked, and neither are imports of external libraries.
type Rules []Rule

// Rule says what one directory may import.
type Rule struct {
	// Section is the directory that Dir and the paths in Imports are relative
	// to. It is relative to the repository root, and "." is the root. In
	// Section and Dir, * matches any one directory name, and each directory
	// that matches is on its own.
	Section string
	// Dir is the directory that the rule covers. "." covers only the files
	// directly in Section.
	Dir string
	// Imports holds the directories that Dir may import. A path that starts
	// with / is relative to the repository root. "." is the files directly in
	// Section, and "/." those in the root. "..." adds what the next less
	// specific rule for the same directory allows.
	Imports []string
	// At is where the rule is in the config file, which findings cite.
	At vibekill.Span
}

// inherit is the entry of Imports that adds the less specific rule.
const inherit = "..."

// Validate returns an error for the first rule with a path that is not valid
// or with the same directory as an earlier rule. The error starts with the
// line of the rule.
func (rs Rules) Validate() error {
	seen := map[string]Rule{}
	for _, r := range rs {
		if err := r.validate(); err != nil {
			return fmt.Errorf("line %d: %w", r.At.Start.Line, err)
		}
		t := r.covers()
		if first, ok := seen[t.String()]; ok {
			return fmt.Errorf("line %d: %s already has a rule at line %d", r.At.Start.Line, t, first.At.Start.Line)
		}
		seen[t.String()] = r
	}
	return nil
}

func (r Rule) validate() error {
	if !validPath(r.Section) {
		return fmt.Errorf("section %q is not a path relative to the repository root, such as src/web", r.Section)
	}
	if !validPath(r.Dir) {
		return fmt.Errorf("%q is not a path relative to %s, such as ui or ui/forms", r.Dir, r.Section)
	}
	for _, im := range r.Imports {
		if im != inherit && !validPath(strings.TrimPrefix(im, "/")) {
			return fmt.Errorf("%q is not a path relative to %s, or to the repository root with a / before it", im, r.Section)
		}
	}
	return nil
}

func validPath(p string) bool {
	if p == "." {
		return true
	}
	return !slices.ContainsFunc(strings.Split(p, "/"), func(name string) bool {
		_, err := path.Match(name, "")
		return err != nil || slices.Contains([]string{"", ".", "..", "...", "**"}, name)
	})
}

// tree is a directory pattern with everything inside the directories that it
// matches, or with only their own files.
type tree struct {
	names []string
	own   bool
}

func split(p string) []string {
	if p == "." {
		return nil
	}
	return strings.Split(p, "/")
}

func under(section []string, p string) tree {
	return tree{slices.Concat(section, split(p)), p == "."}
}

func (r Rule) covers() tree {
	return under(split(r.Section), r.Dir)
}

func (r Rule) target(im string, from []string) tree {
	if p, ok := strings.CutPrefix(im, "/"); ok {
		return under(nil, p)
	}
	section := split(r.Section)
	if from != nil {
		section = from[:len(section)]
	}
	return under(section, im)
}

func (t tree) contains(dir []string) bool {
	if len(dir) < len(t.names) || t.own && len(dir) > len(t.names) {
		return false
	}
	for i, name := range t.names {
		// Match fails only for a malformed pattern, which Validate rejects.
		if ok, _ := path.Match(name, dir[i]); !ok {
			return false
		}
	}
	return true
}

func (t tree) compare(u tree) int {
	literals := func(t tree) int {
		n := 0
		for _, name := range t.names {
			if !strings.ContainsAny(name, `*?[\`) {
				n++
			}
		}
		return n
	}
	return cmp.Or(
		cmp.Compare(len(u.names), len(t.names)),
		cmp.Compare(literals(u), literals(t)),
		trueFirst(t.own, u.own),
	)
}

func (t tree) String() string {
	switch {
	case len(t.names) == 0:
		return "."
	case t.own:
		return strings.Join(t.names, "/") + "/."
	}
	return strings.Join(t.names, "/")
}

func (rs Rules) of(dir []string) []Rule {
	var out []Rule
	for _, r := range rs {
		if r.covers().contains(dir) {
			out = append(out, r)
		}
	}
	slices.SortStableFunc(out, func(a, b Rule) int { return a.covers().compare(b.covers()) })
	return out
}

func (rs Rules) chain(dir []string) (rules, tied []Rule) {
	all := rs.of(dir)
	for i, r := range all {
		if i+1 < len(all) && r.covers().compare(all[i+1].covers()) == 0 {
			return nil, all[i : i+2]
		}
		if !slices.Contains(r.Imports, inherit) {
			return all[:i+1], nil
		}
	}
	return all, nil
}

// permission is a tree that a directory may import, and the rule that lists
// it.
type permission struct {
	tree
	by Rule
}

func allowed(rules []Rule, dir []string) []permission {
	var out []permission
	for _, r := range rules {
		for _, im := range r.Imports {
			if im != inherit {
				out = append(out, permission{r.target(im, dir), r})
			}
		}
	}
	return out
}

func (r Rule) place(dir []string) string {
	t := r.covers()
	return tree{dir[:len(t.names)], t.own}.String()
}

func (rs Rules) samePlace(r Rule, from, to []string) bool {
	other := rs.of(to)
	return len(other) > 0 && other[0].place(to) == r.place(from)
}

func (rs Rules) check(p *vibekill.Pass, root string) {
	if len(rs) == 0 {
		return
	}
	g := newGraph(p.Files, root)
	reported := map[string]bool{}
	for _, from := range slices.Sorted(maps.Keys(g.filesIn)) {
		dir := split(from)
		rules, tied := rs.chain(dir)
		if len(tied) > 0 {
			a, b, both := tied[0], tied[1], tied[0].place(dir)
			if !reported[both] {
				reported[both] = true
				p.ReportAbout(b.At, vibekill.Ref{Name: "rules for " + both},
					"%s and %s at line %d are both for %s: add a line for %s", b.covers(), a.covers(), a.At.Start.Line, both, both)
			}
			continue
		}
		if len(rules) == 0 {
			continue
		}
		may := allowed(rules, dir)
		for _, to := range g.targets(from) {
			target := split(to)
			if rs.samePlace(rules[0], dir, target) {
				continue
			}
			if !slices.ContainsFunc(may, func(m permission) bool { return m.contains(target) }) {
				report(p, g, rules[0], from, to, may)
			}
		}
	}
	rs.checkPaths(p, g, root)
}

func names(may []permission) string {
	if len(may) == 0 {
		return "nothing"
	}
	all := make([]string, len(may))
	for i, m := range may {
		all[i] = m.String()
	}
	return strings.Join(all, ", ")
}

func report(p *vibekill.Pass, g *graph, rule Rule, from, to string, may []permission) {
	sites := g.sites(from, to)
	at := sites[0]
	if p.Changed != nil {
		if i := slices.IndexFunc(sites, func(s site) bool { return p.Changed.Touches(s.imp.Span) }); i >= 0 {
			at = sites[i]
		}
	}
	d := dependency{from: from, to: to, uses: g.uses(from, to)}
	lines := []string{fmt.Sprintf("rule: %s: %s may import %s", rule.At.Start, rule.place(split(from)), names(may))}
	if len(d.uses) > 0 {
		lines = append(lines, "uses: "+list(d.uses, maxUses))
	}
	lines = append(lines, "fix: "+fix(d, fmt.Sprintf("a directory that %s may import", from)))
	p.ReportDetail(at.imp.Span, vibekill.Ref{Name: "import " + from + " " + to}, lines, "%s may not import %s", from, to)
}

func (rs Rules) checkPaths(p *vibekill.Pass, g *graph, root string) {
	dirs, inGit := gitDirs(root)
	if !inGit {
		return
	}
	dirs = slices.AppendSeq(dirs, maps.Keys(g.filesIn))
	missing := func(t tree) bool {
		return !slices.ContainsFunc(dirs, func(dir string) bool { return t.contains(split(dir)) })
	}
	for _, r := range rs {
		trees := []tree{r.covers()}
		for _, im := range r.Imports {
			if im != inherit {
				trees = append(trees, r.target(im, nil))
			}
		}
		for _, t := range trees {
			if missing(t) {
				p.ReportAbout(r.At, vibekill.Ref{Name: "path " + t.String()}, "%s matches no directory", t)
			}
		}
	}
}

func (rs Rules) unlisted(p *vibekill.Pass, root string) {
	if len(rs) == 0 {
		return
	}
	now := rs.withoutRule(newGraph(p.Files, root))
	before := map[string]map[string]*vibekill.File{}
	if p.Changed != nil {
		before = rs.withoutRule(newGraph(p.BaseFiles(), root))
	}
	for _, section := range slices.Sorted(maps.Keys(now)) {
		names := slices.DeleteFunc(slices.Sorted(maps.Keys(now[section])), func(name string) bool { return before[section][name] != nil })
		if len(names) == 0 {
			continue
		}
		at := now[section][names[0]].Span
		if p.Changed == nil {
			at = rs[slices.IndexFunc(rs, func(r Rule) bool { return r.Section == section })].At
		}
		line := "directories have no line"
		if len(names) == 1 {
			line = "directory has no line"
		}
		p.ReportAbout(at, vibekill.Ref{Name: "unlisted " + section},
			"%d %s in section %s of the import rules: %s", len(names), line, section, list(names, maxGroup))
	}
}

func (rs Rules) withoutRule(g *graph) map[string]map[string]*vibekill.File {
	out := map[string]map[string]*vibekill.File{}
	for _, name := range slices.Sorted(maps.Keys(g.filesIn)) {
		dir := split(name)
		section := ""
		var in tree
		for _, r := range rs {
			if t := (tree{names: split(r.Section)}); t.contains(dir) && (section == "" || t.compare(in) < 0) {
				section, in = r.Section, t
			}
		}
		depth := len(in.names)
		rules := rs.of(dir)
		if section == "" || len(rules) > 0 && (len(rules[0].covers().names) > depth || len(dir) == depth) {
			continue
		}
		if out[section] == nil {
			out[section] = map[string]*vibekill.File{}
		}
		top := rs.outermost(dir, depth)
		if out[section][top] == nil {
			out[section][top] = g.filesIn[name][0]
		}
	}
	return out
}

func (rs Rules) outermost(dir []string, n int) string {
	for i := n + 1; i < len(dir); i++ {
		if !slices.ContainsFunc(rs, func(r Rule) bool {
			names := r.covers().names
			return len(names) > i && (tree{names: names[:i]}).contains(dir[:i])
		}) {
			return strings.Join(dir[:i], "/")
		}
	}
	return cmp.Or(strings.Join(dir, "/"), ".")
}

func gitDirs(root string) ([]string, bool) {
	out, err := git.Run("-C", root, "ls-files", "--cached", "--others", "--exclude-standard", "-z")
	if err != nil {
		return nil, false
	}
	seen := map[string]bool{".": true}
	for _, name := range strings.Split(string(out), "\x00") {
		if name == "" {
			continue
		}
		for dir := path.Dir(name); !seen[dir]; dir = path.Dir(dir) {
			seen[dir] = true
		}
	}
	return slices.Sorted(maps.Keys(seen)), true
}
