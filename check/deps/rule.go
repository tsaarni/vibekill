// This file checks the dependencies between directories against the layers
// and rules in the settings of dependency-rule.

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

// Config holds the settings of the dependency checks, by check name.
type Config struct {
	Rule RuleConfig `yaml:"dependency-rule"`
}

// RuleConfig holds the layers and rules that dependency-rule checks. Without
// layers and rules, the check reports nothing.
//
// Paths are directories relative to the repository root with slashes, or "."
// for the root. In a path, * matches within one directory name and ** matches
// any number of directories. A path matches only the directories it names,
// not their subdirectories. A path that matches no directory is matched
// against the import paths of external imports, with Java packages written
// with slashes, such as java/sql/**.
type RuleConfig struct {
	// Layers holds the layers, the highest first. A directory belongs to the
	// first layer with a path that matches it. A directory in a layer may
	// depend on directories in its own layer and in lower layers, also through
	// directories in no layer.
	Layers []Layer `yaml:"layers"`
	// Rules holds more limits on direct dependencies. A dependency must pass
	// the layers and all rules.
	Rules []Rule `yaml:"rules"`
}

// Layer is a group of directories in the order of the layers.
type Layer struct {
	Name  string   `yaml:"name"`
	Paths []string `yaml:"paths"`
	// Independent forbids the directories of the layer to depend on each
	// other.
	Independent bool `yaml:"independent"`
	// Closed forbids higher layers to depend on the layers below this one, so
	// that they go through this one.
	Closed bool `yaml:"closed"`
	Note   `yaml:",inline"`
}

// Rule limits the direct dependencies of the directories that match From, or
// what may depend on the directories and imports that match To. A rule has
// From with DependsOnlyOn or MustNotDependOn, or To with UsedOnlyBy.
type Rule struct {
	From []string `yaml:"from"`
	// DependsOnlyOn holds the directories that From may depend on. It does
	// not limit external imports.
	DependsOnlyOn   []string `yaml:"depends-only-on"`
	MustNotDependOn []string `yaml:"must-not-depend-on"`
	To              []string `yaml:"to"`
	UsedOnlyBy      []string `yaml:"used-only-by"`
	Note            `yaml:",inline"`
}

// Note says why a layer or rule exists, and how to fix a dependency that
// breaks it. Findings show both.
type Note struct {
	Reason string `yaml:"reason"`
	// Fix replaces the fix that the finding suggests.
	Fix string `yaml:"fix"`
	// At is where the layer or rule is in the config file, from its first
	// line to its last. Findings cite its start, and a finding about its
	// paths is at At, so that -diff shows it when a line of At changed. The
	// zero At is not cited.
	At vibekill.Span `yaml:"-"`
}

// Validate returns an error for the first layer or rule that misses a part
// or has a path that is not a valid pattern. The error starts with the line
// of At.
func (c RuleConfig) Validate() error {
	names := map[string]bool{}
	for _, l := range c.Layers {
		var err error
		switch {
		case l.Name == "":
			err = fmt.Errorf("a layer needs a name")
		case names[l.Name]:
			err = fmt.Errorf("layer %s is defined twice", l.Name)
		case len(l.Paths) == 0:
			err = fmt.Errorf("layer %s needs paths", l.Name)
		default:
			err = validPaths(l.Paths)
		}
		if err != nil {
			return fmt.Errorf("line %d: %w", l.At.Start.Line, err)
		}
		names[l.Name] = true
	}
	for _, r := range c.Rules {
		if err := r.validate(); err != nil {
			return fmt.Errorf("line %d: %w", r.At.Start.Line, err)
		}
	}
	return nil
}

func (r Rule) validate() error {
	from, to := len(r.From) > 0, len(r.To) > 0
	only, not, by := len(r.DependsOnlyOn) > 0, len(r.MustNotDependOn) > 0, len(r.UsedOnlyBy) > 0
	switch {
	case from == to:
		return fmt.Errorf("a rule needs either from or to")
	case from && (only == not || by):
		return fmt.Errorf("a rule with from needs either depends-only-on or must-not-depend-on")
	case to && (!by || only || not):
		return fmt.Errorf("a rule with to needs used-only-by and no other list")
	}
	return validPaths(slices.Concat(r.From, r.DependsOnlyOn, r.MustNotDependOn, r.To, r.UsedOnlyBy))
}

func validPaths(paths []string) error {
	for _, p := range paths {
		if p == "." {
			continue
		}
		for _, part := range strings.Split(p, "/") {
			_, err := path.Match(part, "")
			if part == "" || part == "." || part == ".." || err != nil {
				return fmt.Errorf("path %q is not a slash-separated pattern relative to the repository root", p)
			}
		}
	}
	return nil
}

// match reports whether name, a directory or an import path, matches the
// path pattern.
func match(pattern, name string) bool {
	return matchParts(strings.Split(pattern, "/"), strings.Split(name, "/"))
}

func matchParts(pattern, name []string) bool {
	for len(pattern) > 0 {
		if pattern[0] == "**" {
			for i := range len(name) + 1 {
				if matchParts(pattern[1:], name[i:]) {
					return true
				}
			}
			return false
		}
		if len(name) == 0 {
			return false
		}
		if ok, _ := path.Match(pattern[0], name[0]); !ok {
			return false
		}
		pattern, name = pattern[1:], name[1:]
	}
	return len(name) == 0
}

func matchAny(patterns []string, name string) bool {
	return slices.ContainsFunc(patterns, func(p string) bool { return match(p, name) })
}

// ruleCheck is one run of dependency-rule over the files of a pass.
type ruleCheck struct {
	RuleConfig
	g *graph
	p *vibekill.Pass
	// layer holds the index of the layer of each directory that is in one.
	layer map[string]int
	// reported holds the Ref names of the findings so far, so that a
	// dependency that breaks two rules of one kind is reported once.
	reported map[string]bool
}

// breach is a dependency that breaks a layer or rule.
type breach struct {
	// path holds the directory that depends, the directories in no layer
	// that it depends through, and the directory or external import path
	// that it depends on.
	path []string
	// kind names what the dependency breaks, for the Ref of the finding.
	kind string
	msg  string
	note Note
	// dest is where the suggested fix moves the names that are used. Without
	// dest, the suggested fix is fix.
	dest, fix string
	// allowed holds the paths that the directory may depend on.
	allowed []string
}

// check reports the dependencies of the files of p that break the layers or
// rules, and the paths that match nothing.
func (c RuleConfig) check(p *vibekill.Pass, root string) {
	if len(c.Layers)+len(c.Rules) == 0 {
		return
	}
	r := &ruleCheck{RuleConfig: c, g: newGraph(p.Files, root), p: p, layer: map[string]int{}, reported: map[string]bool{}}
	for dir := range r.g.files {
		if i := slices.IndexFunc(c.Layers, func(l Layer) bool { return matchAny(l.Paths, dir) }); i >= 0 {
			r.layer[dir] = i
		}
	}
	r.checkLayers()
	r.checkRules()
	r.checkPaths(root)
}

// checkLayers reports each directory in a layer that depends on a directory
// in a higher layer, on another directory of its independent layer, or on a
// layer below a closed layer below it.
func (r *ruleCheck) checkLayers() {
	for _, from := range slices.Sorted(maps.Keys(r.layer)) {
		i := r.layer[from]
		l := r.Layers[i]
		for _, path := range r.reach(from) {
			to := path[len(path)-1]
			j := r.layer[to]
			switch k := r.closedBetween(i, j); {
			case j < i:
				r.report(breach{path: path, kind: "higher", note: l.Note, dest: fmt.Sprintf("layer %s or lower", l.Name), allowed: r.below(i),
					msg: fmt.Sprintf("%s (layer %s) depends on %s in the higher layer %s%s", from, l.Name, to, r.Layers[j].Name, through(path))})
			case j == i && l.Independent:
				r.report(breach{path: path, kind: "independent", note: l.Note, dest: "a lower layer", allowed: r.below(i),
					msg: fmt.Sprintf("%s depends on %s%s, and both are in the independent layer %s", from, to, through(path), l.Name)})
			case k >= 0:
				closed := r.Layers[k]
				r.report(breach{path: path, kind: "closed", note: closed.Note, dest: "layer " + closed.Name, allowed: r.below(i),
					msg: fmt.Sprintf("%s (layer %s) depends on %s (layer %s)%s and skips the closed layer %s", from, l.Name, to, r.Layers[j].Name, through(path), closed.Name)})
			}
		}
	}
}

// reach returns the shortest path from from to each directory in a layer
// that it depends on, directly or through directories in no layer, sorted
// by that directory.
func (r *ruleCheck) reach(from string) [][]string {
	listed := func(dir string) bool {
		_, ok := r.layer[dir]
		return ok
	}
	prev := r.g.search(from, func(dir string) bool { return !listed(dir) })
	var paths [][]string
	for _, to := range slices.Sorted(maps.Keys(prev)) {
		if to != from && listed(to) {
			paths = append(paths, trace(prev, to))
		}
	}
	return paths
}

// closedBetween returns the index of the first closed layer below layer i
// and above layer j, or -1.
func (r *ruleCheck) closedBetween(i, j int) int {
	for k := i + 1; k < j; k++ {
		if r.Layers[k].Closed {
			return k
		}
	}
	return -1
}

// below returns the paths of the layers that layer i may depend on: the
// layers below it, down to the first closed one.
func (r *ruleCheck) below(i int) []string {
	var out []string
	for _, l := range r.Layers[i+1:] {
		out = append(out, l.Paths...)
		if l.Closed {
			break
		}
	}
	return out
}

// through formats the directories between the ends of path, such as
// " through a, b", or "" if there are none.
func through(path []string) string {
	if len(path) < 3 {
		return ""
	}
	return " through " + strings.Join(path[1:len(path)-1], ", ")
}

// checkRules reports the direct dependencies that break a rule.
func (r *ruleCheck) checkRules() {
	for _, from := range slices.Sorted(maps.Keys(r.g.files)) {
		for _, to := range r.g.targets(from) {
			r.checkRule(from, to, false)
		}
		for _, to := range slices.Sorted(maps.Keys(r.g.external[from])) {
			r.checkRule(from, to, true)
		}
	}
}

// checkRule reports the rules that the dependency of from on to breaks. With
// external, to is the import path of an external import.
func (r *ruleCheck) checkRule(from, to string, external bool) {
	name := to
	if external {
		name = r.g.names[to]
	}
	path := []string{from, to}
	for _, rule := range r.Rules {
		inFrom := matchAny(rule.From, from)
		notOnly := len(rule.DependsOnlyOn) > 0 && !matchAny(rule.DependsOnlyOn, to)
		switch {
		case inFrom && notOnly && !external:
			r.report(breach{path: path, kind: "depends-only-on", note: rule.Note, dest: fmt.Sprintf("a directory that %s may depend on", from), allowed: rule.DependsOnlyOn,
				msg: fmt.Sprintf("%s depends on %s, which is not one of the directories it may depend on", from, to)})
		case inFrom && matchAny(rule.MustNotDependOn, to):
			b := breach{path: path, kind: "must-not-depend-on", note: rule.Note, dest: fmt.Sprintf("a directory that %s may depend on", from),
				msg: fmt.Sprintf("%s depends on %s, which it must not depend on", from, name)}
			if external {
				b.dest, b.fix = "", fmt.Sprintf("stop using %s in %s, or move that code to a directory that may depend on it", name, from)
			}
			r.report(b)
		case matchAny(rule.To, to) && !matchAny(rule.UsedOnlyBy, from):
			used := strings.Join(rule.UsedOnlyBy, ", ")
			r.report(breach{path: path, kind: "used-only-by", note: rule.Note, fix: fmt.Sprintf("move the code that uses %s to %s", name, used),
				msg: fmt.Sprintf("%s depends on %s, which is used only by %s", from, name, used)})
		}
	}
}

// checkPaths reports the paths that match nothing. Layer paths, from,
// depends-only-on and used-only-by name only directories, so it reports
// those that match no directory in git under root, whatever part of the
// tree the run checks, and no directory of the run, which can be one that
// git ignores. Outside git it does not check them. To and
// must-not-depend-on may name external imports, so it reports only those
// that match nothing but would with slashes for their dots, as the code
// writes Java packages.
func (r *ruleCheck) checkPaths(root string) {
	dirs, inGit := gitDirs(root)
	dirs = slices.AppendSeq(dirs, maps.Keys(r.g.files))
	names := slices.Clone(dirs)
	for dir := range r.g.files {
		names = slices.AppendSeq(names, maps.Keys(r.g.external[dir]))
	}
	matches := func(p string, names []string) bool {
		return slices.ContainsFunc(names, func(name string) bool { return match(p, name) })
	}
	for _, f := range r.fields() {
		for _, p := range f.paths {
			report := func(format string, args ...any) {
				r.p.ReportAbout(f.note.At, vibekill.Ref{Name: "path " + p}, format, args...)
			}
			slashed := strings.ReplaceAll(p, ".", "/")
			switch {
			case f.key == "to" || f.key == "must-not-depend-on":
				if slashed != p && !matches(p, names) && matches(slashed, names) {
					report("%s matches no directory or import: write Java packages with slashes, such as %s", p, slashed)
				}
			case !inGit || matches(p, dirs):
			case f.key == "depends-only-on" || f.key == "used-only-by":
				report("%s matches no directory: correct the path, or remove the entry if it names a package, because %s takes only directories", p, f.key)
			default:
				report("%s matches no directory", p)
			}
		}
	}
}

// field is the paths of a layer or rule under one key, such as
// depends-only-on.
type field struct {
	note  Note
	key   string
	paths []string
}

// fields returns the fields of the layers and rules that hold paths.
func (r *ruleCheck) fields() []field {
	var out []field
	for _, l := range r.Layers {
		out = append(out, field{l.Note, "paths", l.Paths})
	}
	for _, rule := range r.Rules {
		out = append(out,
			field{rule.Note, "from", rule.From},
			field{rule.Note, "depends-only-on", rule.DependsOnlyOn},
			field{rule.Note, "must-not-depend-on", rule.MustNotDependOn},
			field{rule.Note, "to", rule.To},
			field{rule.Note, "used-only-by", rule.UsedOnlyBy},
		)
	}
	return out
}

// gitDirs returns the directories under root of the files that git tracks or
// would add, relative to root with slashes, with "." for root. It reports
// false if root is not in a git work tree.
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

// report adds the finding about b, at the import that the change touched,
// or else the first import of its first dependency.
func (r *ruleCheck) report(b breach) {
	from, to := b.path[0], b.path[len(b.path)-1]
	ref := b.kind + " " + from + " " + to
	if r.reported[ref] {
		return
	}
	r.reported[ref] = true
	d := dependency{from: from, to: b.path[1], uses: r.g.uses(from, b.path[1])}
	var lines []string
	if cite := b.note.cite(); cite != "" {
		lines = append(lines, "rule: "+cite)
	}
	if len(b.path) > 2 {
		lines = append(lines, "path: "+r.g.chain(b.path))
	}
	if len(d.uses) > 0 {
		lines = append(lines, "uses: "+list(d.uses, maxUses))
	}
	suggested := b.fix
	if b.dest != "" {
		suggested = fix(d, b.dest)
	}
	lines = append(lines, "fix: "+cmp.Or(b.note.Fix, suggested))
	if len(b.allowed) > 0 {
		lines = append(lines, fmt.Sprintf("allowed: %s may depend on %s", from, strings.Join(b.allowed, ", ")))
	}
	r.p.ReportDetail(r.site(b.path).imp.Span, vibekill.Ref{Name: ref}, lines, "%s", b.msg)
}

// site returns the import to report the dependency along path at: the first
// one that the change touched, or else the first one of the first
// dependency.
func (r *ruleCheck) site(path []string) site {
	if r.p.Changed != nil {
		for i := 1; i < len(path); i++ {
			for _, s := range r.g.sites(path[i-1], path[i]) {
				if r.p.Changed.Touches(s.imp.Span) {
					return s
				}
			}
		}
	}
	return r.g.sites(path[0], path[1])[0]
}

// cite returns where the note is in the config file and its reason, or ""
// if it has neither.
func (n Note) cite() string {
	switch {
	case n.At.Start.File == "":
		return n.Reason
	case n.Reason == "":
		return n.At.Start.String()
	}
	return n.At.Start.String() + ": " + n.Reason
}
