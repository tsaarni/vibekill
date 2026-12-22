// This file explains the import rules for one directory, or for the imports
// from one directory to another.

package deps

import (
	"fmt"
	"io"
	"maps"
	"slices"

	"github.com/tsaarni/vibekill"
)

// Dirs returns a check that adds to dirs the directories that the dependency
// checks see, relative to root. The check reports no findings.
func Dirs(dirs map[string]bool, root string) vibekill.Check {
	return vibekill.Check{
		Name: "dependency-dirs",
		Repo: true,
		Run: func(p *vibekill.Pass) {
			for dir := range newGraph(p.Files, root).files {
				dirs[dir] = true
			}
		},
	}
}

// Explain writes to w what the files directly in dir may import, and which of
// dirs may import them, each with the rule that says so. The directories are
// relative to the repository root, with slashes, and dirs is from Dirs. dir
// need not be one of them. It returns an error if two rules are for dir and
// neither is more specific.
func (rs Rules) Explain(w io.Writer, dirs map[string]bool, dir string) error {
	names := split(dir)
	rules, err := rs.decide(names)
	if err != nil {
		return err
	}
	// The other directories of the same rule may import dir and be imported.
	var rest []string
	if len(rules) > 0 {
		for other := range dirs {
			if other != dir && rs.samePlace(rules[0], names, split(other)) {
				rest = []string{"  other directories in " + rules[0].place(names), rules[0].cite()}
				break
			}
		}
	}

	var t table
	may := allowed(rules, names)
	switch {
	case len(rules) == 0:
		t.row(dir + " may import any directory: no rule covers it")
	case len(may) == 0 && rest == nil:
		t.row(fmt.Sprintf("%s may import nothing: %s", dir, rules[0].cite()))
	default:
		t.row(dir + " may import")
		if rest != nil {
			t.row(rest...)
		}
		listed := map[string]bool{}
		for _, m := range may {
			if !listed[m.String()] {
				listed[m.String()] = true
				t.row("  "+m.String(), m.by.cite())
			}
		}
	}

	t.row("\n" + dir + " may be imported by")
	importers, free := rs.importers(names, rules, dirs)
	if rest != nil {
		t.row(rest...)
	}
	t = append(t, importers...)
	if len(free) > 0 {
		t.row("  directories that no rule covers: " + list(free, maxGroup))
	}
	if rest == nil && len(importers)+len(free) == 0 {
		t.row("  nothing")
	}

	var parts table
	for _, r := range rs {
		if c := r.covers(); len(c.names) > len(names) && (tree{names: c.names[:len(names)]}).contains(names) {
			parts.row("  "+c.String(), r.cite())
		}
	}
	if len(parts) > 0 {
		t.row("\nother rules cover these directories in " + dir)
		t = append(t, parts...)
	}
	t.write(w)
	return nil
}

// importers returns a row for each place of a rule that may import dir, and
// the other directories of dirs that no rule covers, which may import it too.
// rules decide for dir, and their own place is left out.
func (rs Rules) importers(dir []string, rules []Rule, dirs map[string]bool) (rows table, free []string) {
	listed := map[string]bool{}
	for _, name := range slices.Sorted(maps.Keys(dirs)) {
		from := split(name)
		theirs, tied := rs.chain(from)
		if len(tied) > 0 {
			continue
		}
		if len(theirs) == 0 {
			if !slices.Equal(from, dir) {
				free = append(free, name)
			}
			continue
		}
		place := theirs[0].place(from)
		if listed[place] || len(rules) > 0 && place == rules[0].place(dir) {
			continue
		}
		may := allowed(theirs, from)
		if i := slices.IndexFunc(may, func(m permission) bool { return m.contains(dir) }); i >= 0 {
			listed[place] = true
			rows.row("  "+place, may[i].by.cite())
		}
	}
	return rows, free
}

// ExplainImport writes to w whether files directly in from may import those
// directly in to, and the rule that decides. It returns whether they may, or
// an error if two rules are for from and neither is more specific. The
// directories are relative to the repository root and need not exist.
func (rs Rules) ExplainImport(w io.Writer, from, to string) (bool, error) {
	dir, target := split(from), split(to)
	rules, err := rs.decide(dir)
	if err != nil {
		return false, err
	}
	if len(rules) == 0 {
		fmt.Fprintf(w, "yes: no rule covers %s, so it may import any directory\n", from)
		return true, nil
	}
	if rs.samePlace(rules[0], dir, target) {
		fmt.Fprintf(w, "yes: %s covers both, and imports inside one rule are not checked\n", rules[0].cite())
		return true, nil
	}
	may := allowed(rules, dir)
	if i := slices.IndexFunc(may, func(m permission) bool { return m.contains(target) }); i >= 0 {
		fmt.Fprintf(w, "yes: %s lists %s\n", may[i].by.cite(), may[i])
		return true, nil
	}
	fmt.Fprintf(w, "no: %s may import %s\n    %s\n", rules[0].place(dir), names(may), rules[0].cite())
	return false, nil
}

// decide is chain with an error for tied rules.
func (rs Rules) decide(dir []string) ([]Rule, error) {
	rules, tied := rs.chain(dir)
	if len(tied) > 0 {
		both := tied[0].place(dir)
		return nil, fmt.Errorf("%s and %s are both for %s: add a line for %s", tied[0].cite(), tied[1].cite(), both, both)
	}
	return rules, nil
}

// cite formats r as its line in the config file and what it covers.
func (r Rule) cite() string {
	return fmt.Sprintf("%s:%d (%s)", r.At.Start.File, r.At.Start.Line, r.covers())
}
