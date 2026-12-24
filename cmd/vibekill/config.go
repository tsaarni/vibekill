// This file loads .vibekill.yaml over the defaults, chooses the enabled checks,
// and applies the overrides for each language and directory.

package main

import (
	"bytes"
	_ "embed"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/bmatcuk/doublestar/v4"
	"go.yaml.in/yaml/v3"

	"github.com/tsaarni/vibekill"
	"github.com/tsaarni/vibekill/check/api"
	"github.com/tsaarni/vibekill/check/comments"
	"github.com/tsaarni/vibekill/check/deps"
	"github.com/tsaarni/vibekill/check/patterns"
	"github.com/tsaarni/vibekill/check/reuse"
	"github.com/tsaarni/vibekill/check/size"
	"github.com/tsaarni/vibekill/decide"
)

//go:embed default.yaml
var defaultConfig []byte

type config struct {
	Checks   map[string]string `yaml:"checks"`
	Settings settings          `yaml:"settings"`
	// Prompt is printed after the findings, for the agent.
	Prompt    string     `yaml:"prompt"`
	Overrides []override `yaml:"overrides"`
	// Questions is for the decide command, which decodes it with the questions
	// method. The checks do not use it.
	Questions yaml.Node `yaml:"questions"`

	// overlays holds the defaults and the config files, decoded in order.
	overlays []overlayFile
	// root is the repository root, which paths in settings are relative to.
	root string
	// disabled holds the checks that -only and -skip turn off everywhere.
	disabled []string
	// cache holds the configs by the indexes of the matching overrides.
	cache map[string]*config
	// on holds the enabled checks, which dirChecks makes once.
	on []vibekill.Check
}

// overlayFile is a config file. Its name is as the user would write it.
type overlayFile struct {
	name string
	data []byte
}

// settings holds the check settings of each package, side by side in YAML.
type settings struct {
	Comments comments.Config `yaml:",inline"`
	Deps     depsConfig      `yaml:"dependency/rule"`
	Patterns patterns.Config `yaml:",inline"`
	Reuse    reuse.Config    `yaml:",inline"`
	Size     size.Config     `yaml:",inline"`
}

// depsConfig holds the settings of dependency/rule, which dependency/unlisted-dir uses too.
type depsConfig struct {
	// Imports says which directories may import which.
	Imports importRules `yaml:"imports"`
}

// override is one more overlay of checks and settings over the top level, for
// the directories that match Paths and the languages in Langs. A directory
// matches if it or a parent matches a pattern. Without Paths, all directories
// match.
type override struct {
	Paths []string
	// Langs holds the names of the languages. Without Langs, all languages
	// match.
	Langs []string
	// body holds the checks and settings as YAML.
	body []byte
}

// overlay is the part of a config that an override changes.
type overlay struct {
	Checks   *map[string]string `yaml:"checks"`
	Settings *settings          `yaml:"settings"`
}

// overrideFields are the fields of an override in the config file.
type overrideFields struct {
	Paths    []string          `yaml:"paths"`
	Langs    []string          `yaml:"langs"`
	Checks   map[string]string `yaml:"checks"`
	Settings settings          `yaml:"settings"`
}

// UnmarshalYAML decodes an override with the decoder of the config file, so
// that errors are reported at their lines in the file.
func (o *override) UnmarshalYAML(unmarshal func(any) error) error {
	var typed overrideFields
	if err := unmarshal(&typed); err != nil {
		return err
	}
	var raw struct{ Paths, Langs, Checks, Settings yaml.Node }
	if err := unmarshal(&raw); err != nil {
		return err
	}
	if len(typed.Paths)+len(typed.Langs) == 0 {
		return fmt.Errorf("line %d: an override needs paths or langs; settings for all files go at the top level", max(raw.Checks.Line, raw.Settings.Line))
	}
	for _, p := range typed.Paths {
		if p == "" || path.IsAbs(p) || !doublestar.ValidatePattern(p) {
			return fmt.Errorf("line %d: path %q is not a slash-separated pattern relative to the repository root", raw.Paths.Line, p)
		}
	}
	langs, err := selectLangs(allLangs(), strings.Join(typed.Langs, ","))
	if err != nil {
		return fmt.Errorf("line %d: %w", raw.Langs.Line, err)
	}
	if err := checkOverlay(&raw.Checks, &raw.Settings); err != nil {
		return err
	}
	o.Paths = typed.Paths
	for _, l := range langs {
		o.Langs = append(o.Langs, l.Name())
	}
	body := map[string]*yaml.Node{}
	if raw.Checks.Kind != 0 {
		body["checks"] = &raw.Checks
	}
	if raw.Settings.Kind != 0 {
		body["settings"] = &raw.Settings
	}
	o.body, err = yaml.Marshal(body)
	return err
}

// checkOverlay rejects unknown checks and levels, and settings of Repo checks,
// which compare files across directories and so take one setting for all.
func checkOverlay(checks, settings *yaml.Node) error {
	all := allChecks(&config{})
	for i := 0; i+1 < len(checks.Content); i += 2 {
		k, v := checks.Content[i], checks.Content[i+1]
		if _, err := enabled(all, map[string]string{k.Value: v.Value}); err != nil {
			return fmt.Errorf("line %d: %w", k.Line, err)
		}
	}
	for i := 0; i < len(settings.Content); i += 2 {
		k := settings.Content[i]
		if slices.ContainsFunc(all, func(c vibekill.Check) bool { return c.Name == k.Value && c.Repo }) {
			return fmt.Errorf("line %d: %s compares files across directories, so its settings go at the top level", k.Line, k.Value)
		}
	}
	return nil
}

// matches reports whether o applies to the files of lang in dir, which is
// relative to the repository root with slashes.
func (o override) matches(lang vibekill.Language, dir string) bool {
	if !slices.Contains(o.Langs, lang.Name()) {
		return false
	}
	if len(o.Paths) == 0 {
		return true
	}
	if dir == ".." || strings.HasPrefix(dir, "../") {
		return false
	}
	for d := dir; ; d = path.Dir(d) {
		for _, p := range o.Paths {
			// Match fails only for a malformed pattern, which UnmarshalYAML rejects.
			if ok, _ := doublestar.Match(p, d); ok {
				return true
			}
		}
		if d == "." || d == "/" {
			return false
		}
	}
}

// decodeOverlay decodes data over v entry by entry, rejecting unknown fields.
func decodeOverlay(v any, data []byte) error {
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(v); err != nil && !errors.Is(err, io.EOF) {
		return err
	}
	return nil
}

// load reads the config files at paths over the defaults, where a later file
// changes the entries of an earlier one. Without paths it reads .vibekill.yaml
// at root, if there is one.
func load(paths []string, root string) (*config, error) {
	cfg := &config{overlays: []overlayFile{{"default.yaml", defaultConfig}}, root: root, cache: map[string]*config{}}
	for _, name := range paths {
		data, err := os.ReadFile(name)
		if err != nil {
			return nil, err
		}
		cfg.overlays = append(cfg.overlays, overlayFile{name, data})
	}
	if len(paths) == 0 {
		name := filepath.Join(root, ".vibekill.yaml")
		data, err := os.ReadFile(name)
		if err == nil {
			cfg.overlays = append(cfg.overlays, overlayFile{fromWorkDir(name), data})
		} else if !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
	}
	for _, o := range cfg.overlays {
		if err := decodeOverlay(cfg, o.data); err != nil {
			return nil, fmt.Errorf("%s: %w", o.name, err)
		}
		rules := cfg.Settings.Deps.Imports
		for i := range rules {
			// The rules of an earlier file have its name already.
			if at := &rules[i].At; at.Start.File == "" {
				at.Start.File, at.End.File = o.name, o.name
			}
		}
		if err := deps.Rules(rules).Validate(); err != nil {
			return nil, fmt.Errorf("%s: %w", o.name, err)
		}
	}
	return cfg, nil
}

func (c *config) questions() ([]decide.Question, error) {
	byName := map[string]decide.Question{}
	for _, o := range c.overlays {
		// Rest takes the other sections, which load has checked.
		var file struct {
			Questions map[string]decide.Question `yaml:"questions"`
			Rest      map[string]yaml.Node       `yaml:",inline"`
		}
		err := decodeOverlay(&file, o.data)
		if err == nil {
			_, err = decide.Questions(file.Questions)
		}
		if err != nil {
			return nil, fmt.Errorf("%s: %w", o.name, err)
		}
		maps.Copy(byName, file.Questions)
	}
	return decide.Questions(byName)
}

// importRules is the import rules in the order of the config file.
type importRules deps.Rules

// UnmarshalYAML decodes the sections, with the lines of each rule, which
// findings cite.
func (rs *importRules) UnmarshalYAML(n *yaml.Node) error {
	*rs = nil
	if n.Kind != yaml.MappingNode {
		return fmt.Errorf("line %d: imports needs sections, such as src: {web: [ui]}", n.Line)
	}
	for i := 0; i+1 < len(n.Content); i += 2 {
		section, dirs := n.Content[i], target(n.Content[i+1])
		if dirs.Kind != yaml.MappingNode || len(dirs.Content) == 0 {
			return fmt.Errorf("line %d: section %s needs a line for each directory in it, such as web: [ui]", section.Line, section.Value)
		}
		for j := 0; j+1 < len(dirs.Content); j += 2 {
			dir, list := dirs.Content[j], target(dirs.Content[j+1])
			r := deps.Rule{Section: section.Value, Dir: dir.Value, At: span(list, "")}
			if list.Kind != yaml.SequenceNode || slices.ContainsFunc(list.Content, func(im *yaml.Node) bool { return target(im).Kind != yaml.ScalarNode }) {
				return fmt.Errorf("line %d: %s needs a list of directories, such as [ui], or [] if it may import nothing", dir.Line, dir.Value)
			}
			for _, im := range list.Content {
				r.Imports = append(r.Imports, target(im).Value)
			}
			r.At.Start.Line = dir.Line
			r.At.End.Line = max(r.At.End.Line, dir.Line)
			*rs = append(*rs, r)
		}
	}
	// This rejects duplicate keys with their lines.
	var typed map[string]map[string][]string
	return n.Decode(&typed)
}

func target(n *yaml.Node) *yaml.Node {
	if n.Kind == yaml.AliasNode {
		return n.Alias
	}
	return n
}

// span returns the lines of n in the config file at name, from the line where
// n starts to the last line of its content.
func span(n *yaml.Node, name string) vibekill.Span {
	last := n.Line
	var walk func(*yaml.Node)
	walk = func(n *yaml.Node) {
		last = max(last, n.Line)
		for _, c := range n.Content {
			walk(c)
		}
	}
	walk(n)
	return vibekill.Span{Start: vibekill.Pos{File: name, Line: n.Line}, End: vibekill.Pos{File: name, Line: last}}
}

// fromWorkDir returns name relative to the working directory, as the user
// would write it, or name if that fails.
func fromWorkDir(name string) string {
	wd, err := os.Getwd()
	if err == nil {
		wd, err = filepath.EvalSymlinks(wd)
	}
	rel, err2 := filepath.Rel(wd, name)
	if err != nil || err2 != nil {
		return name
	}
	return rel
}

// disable turns off the named checks everywhere, overrides included.
func (c *config) disable(names []string) {
	for _, name := range names {
		c.Checks[name] = "off"
	}
	c.disabled = append(c.disabled, names...)
	clear(c.cache)
	c.on = nil
}

// at returns the config of the files of lang in dir, which is relative to the
// repository root with slashes: the top level with the matching overrides
// applied in order.
func (c *config) at(lang vibekill.Language, dir string) *config {
	var idx []int
	for i, o := range c.Overrides {
		if o.matches(lang, dir) {
			idx = append(idx, i)
		}
	}
	return c.with(idx)
}

// with returns the top level with the overrides at idx applied in order. load
// has decoded the overlays once, so they cannot fail here.
func (c *config) with(idx []int) *config {
	if len(idx) == 0 {
		return c
	}
	k := fmt.Sprint(idx)
	if r, ok := c.cache[k]; ok {
		return r
	}
	r := &config{root: c.root}
	for _, o := range c.overlays {
		_ = decodeOverlay(r, o.data)
	}
	for _, i := range idx {
		_ = decodeOverlay(&overlay{&r.Checks, &r.Settings}, c.Overrides[i].body)
	}
	for _, name := range c.disabled {
		r.Checks[name] = "off"
	}
	c.cache[k] = r
	return r
}

// checks returns the checks that are on at the top level or in an override,
// with the top-level settings. It rejects unknown checks and levels at the
// top level; decoding rejected them in the overrides.
func (c *config) checks() ([]vibekill.Check, error) {
	all := allChecks(c)
	on, err := enabled(all, c.Checks)
	if err != nil {
		return nil, err
	}
	for i := range c.Overrides {
		more, _ := enabled(all, c.with([]int{i}).Checks)
		on = append(on, more...)
	}
	return slices.DeleteFunc(all, func(ch vibekill.Check) bool {
		return !slices.ContainsFunc(on, func(e vibekill.Check) bool { return e.Name == ch.Name })
	}), nil
}

// dirChecks returns the checks of the files of lang in dir, which is relative
// to the repository root with slashes.
func (c *config) dirChecks(lang vibekill.Language, dir string) []vibekill.Check {
	r := c.at(lang, dir)
	if r.on == nil {
		// The checks method has validated the checks, so this cannot fail.
		r.on, _ = enabled(allChecks(r), r.Checks)
	}
	return r.on
}

func enabled(checks []vibekill.Check, limits map[string]string) ([]vibekill.Check, error) {
	known := map[string]bool{}
	var out []vibekill.Check
	for _, c := range checks {
		known[c.Name] = true
		if limits[c.Name] != "off" {
			out = append(out, c)
		}
	}
	for name, limit := range limits {
		if !known[name] {
			return nil, fmt.Errorf("unknown check %q", name)
		}
		if limit != "error" && limit != "hint" && limit != "off" {
			return nil, fmt.Errorf("check %s: %q is not error, hint or off", name, limit)
		}
	}
	return out, nil
}

func allChecks(cfg *config) []vibekill.Check {
	return slices.Concat(comments.Checks(cfg.Settings.Comments), patterns.Checks(cfg.Settings.Patterns), reuse.Checks(cfg.Settings.Reuse), api.Checks(), deps.Checks(deps.Rules(cfg.Settings.Deps.Imports), cfg.root), size.Checks(cfg.Settings.Size))
}

func runConfig(fs *flag.FlagSet, args []string) (bool, error) {
	list := fs.Bool("checks", false, "list the checks with their settings in this repository and descriptions instead")
	configs := configFlag(fs)
	rest, err := parse(fs, args)
	if err != nil {
		return false, err
	}
	if len(rest) > 0 {
		return false, errors.New("config takes no arguments")
	}
	if !*list {
		if len(*configs) > 0 {
			return false, errors.New("config prints the defaults: use -config only with -checks")
		}
		_, err := os.Stdout.Write(defaultConfig)
		return true, err
	}
	cfg, err := load(*configs, repoRoot("."))
	if err != nil {
		return false, err
	}
	for _, c := range allChecks(cfg) {
		fmt.Printf("%-28s %-6s %s\n", c.Name, cfg.Checks[c.Name], c.Doc)
	}
	return true, nil
}
