// This file explains the import rules for one directory, or for the imports
// from one directory to another.

package deps

import (
	"fmt"
	"io"
	"maps"
	"slices"
)

// Explain writes to w what the files directly in dir may import, and which
// directories may import them, each with the rule that says so. It uses only
// the rules, so dir need not exist. dir is relative to root, the root of the
// repository, and has slashes. Outside git, the directories that may import
// dir are not known. It returns an error if two rules are for dir and neither
// is more specific.
func (rs Rules) Explain(w io.Writer, root, dir string) error {
	names := split(dir)
	rules, err := rs.decide(names)
	if err != nil {
		return err
	}
	var t table
	may := allowed(rules, names)
	switch {
	case len(rules) == 0:
		t.row(dir + " may import any directory: no rule covers it")
	case len(may) == 0:
		t.row(fmt.Sprintf("%s may import nothing: %s", dir, rules[0].cite()))
	default:
		t.row(dir + " may import")
		listed := map[string]bool{}
		for _, m := range may {
			if !listed[m.String()] {
				listed[m.String()] = true
				t.row("  "+m.String(), m.by.cite())
			}
		}
	}

	t.row("\n" + dir + " may be imported by")
	dirs, inGit := gitDirs(root)
	if !inGit {
		t.row("  not known outside a git repository")
	} else {
		rs.importers(&t, names, rules, dirs)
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

// importers adds to t the directories that may import dir, one row for each
// place of a rule. rules decide for dir, and dirs is from gitDirs.
func (rs Rules) importers(t *table, dir []string, rules []Rule, dirs map[string]bool) {
	listed := map[string]bool{}
	free := false
	for _, name := range slices.Sorted(maps.Keys(dirs)) {
		if !dirs[name] {
			continue
		}
		from := split(name)
		theirs, tied := rs.chain(from)
		if len(tied) > 0 {
			continue
		}
		if len(theirs) == 0 {
			free = true
			continue
		}
		place := theirs[0].place(from)
		if listed[place] || len(rules) > 0 && place == rules[0].place(dir) {
			continue
		}
		may := allowed(theirs, from)
		if i := slices.IndexFunc(may, func(m permission) bool { return m.contains(dir) }); i >= 0 {
			listed[place] = true
			t.row("  "+place, may[i].by.cite())
		}
	}
	switch {
	case free:
		t.row("  any directory that no rule covers")
	case len(listed) == 0:
		t.row("  nothing")
	}
}

// ExplainImport writes to w whether files directly in from may import those
// directly in to, and the rule that decides. It returns whether they may, or
// an error if two rules are for from and neither is more specific. The
// directories are as in Explain.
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
