// This file loads .vibekill.yaml over the defaults, chooses the enabled checks,
// and applies the overrides for each language and directory.

package main

import (
	"bytes"
	"cmp"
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

	"go.yaml.in/yaml/v3"

	"github.com/tsaarni/vibekill"
	"github.com/tsaarni/vibekill/check/api"
	"github.com/tsaarni/vibekill/check/comments"
	"github.com/tsaarni/vibekill/check/deps"
	"github.com/tsaarni/vibekill/check/doc"
	"github.com/tsaarni/vibekill/check/patterns"
	"github.com/tsaarni/vibekill/check/reuse"
	"github.com/tsaarni/vibekill/check/size"
	"github.com/tsaarni/vibekill/decision"
	"github.com/tsaarni/vibekill/internal/paths"
)

//go:embed default.yaml
var defaultConfig []byte

type config struct {
	Checks       checkConfig `yaml:"checks"`
	Settings     yaml.Node   `yaml:"settings"`
	Prompt       string      `yaml:"prompt"`
	Overrides    []override  `yaml:"overrides"`
	Questions    yaml.Node   `yaml:"questions"`
	DefaultModel string      `yaml:"default-model"`
	Models       yaml.Node   `yaml:"models"`

	overlays []overlayFile
	root     string
	disabled []string
	cache    map[string]*config
}

// overlayFile is a config file. Its name is as the user would write it.
type overlayFile struct {
	name string
	data []byte
}

// override changes checks for the files that the filter selects and the languages
// in Langs.
type override struct {
	paths.Filter
	Langs  []string
	checks yaml.Node
	tuned  []tuning
	file   string
}

// overrideFields are the fields of an override in the config file.
type overrideFields struct {
	paths.Filter `yaml:",inline"`
	Langs        yaml.Node `yaml:"langs"`
	Checks       yaml.Node `yaml:"checks"`
	Settings     yaml.Node `yaml:"settings"`
}

func (o *override) UnmarshalYAML(unmarshal func(any) error) error {
	var fields overrideFields
	if err := unmarshal(&fields); err != nil {
		return err
	}
	if err := noSettings(fields.Settings); err != nil {
		return err
	}
	var names []string
	if err := fields.Langs.Decode(&names); err != nil {
		return err
	}
	if fields.IsZero() && len(names) == 0 {
		return fmt.Errorf("line %d: an override needs paths, skip-paths or langs; checks for all files go at the top level", fields.Checks.Line)
	}
	langs, err := selectLangs(allLangs(), strings.Join(names, ","))
	if err != nil {
		return fmt.Errorf("line %d: %w", fields.Langs.Line, err)
	}
	for _, l := range langs {
		o.Langs = append(o.Langs, l.Name())
	}
	var checks checkConfig
	if err := fields.Checks.Decode(&checks); err != nil {
		return err
	}
	for _, c := range allChecks(&config{}) {
		if i := slices.IndexFunc(checks.tuned, func(t tuning) bool { return t.check == c.Name }); i >= 0 && c.Repo {
			return fmt.Errorf("line %d: %s compares files across directories, so its settings go at the top level", checks.tuned[i].line, c.Name)
		}
	}
	if err := checks.validateLangs(langs, target(&fields.Checks)); err != nil {
		return err
	}
	o.Filter, o.checks, o.tuned = fields.Filter, fields.Checks, checks.tuned
	return nil
}

func (o override) matches(lang vibekill.Language, file string) bool {
	return slices.Contains(o.Langs, lang.Name()) && o.Selects(file)
}

func decodeOverlay(v any, data []byte) error {
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	err := dec.Decode(v)
	if errors.Is(err, io.EOF) {
		return nil
	}
	if err != nil && strings.Contains(err.Error(), "did not find expected alphabetic or numeric character") {
		// YAML reads * at the start of a value as a reference.
		return fmt.Errorf("%w: put a path that starts with * in quotes", err)
	}
	return err
}

func load(paths []string, root string) (*config, error) {
	cfg := &config{overlays: []overlayFile{{"default.yaml", defaultConfig}}, root: root, cache: map[string]*config{}}
	for i, name := range paths {
		var data []byte
		var err error
		if name != "-" {
			data, err = os.ReadFile(name)
		} else if slices.Contains(paths[:i], name) {
			err = errors.New("-config - can be given only once, because standard input can be read only once")
		} else {
			name = "standard input"
			data, err = io.ReadAll(os.Stdin)
		}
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
		err := decodeOverlay(cfg, o.data)
		if err == nil {
			err = noSettings(cfg.Settings)
		}
		if err != nil {
			return nil, fmt.Errorf("%s: %w", o.name, err)
		}
		for i := range cfg.Overrides {
			over := &cfg.Overrides[i]
			if over.file == "" {
				over.file = o.name
			}
			if err := over.Exist(root); err != nil {
				return nil, fmt.Errorf("%s: %w", over.file, err)
			}
		}
		rules := cfg.Checks.Deps.Imports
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

func (c *config) questions() ([]decision.Question, error) {
	byName := map[string]decision.Question{}
	for _, o := range c.overlays {
		// Rest takes the other sections, which load has checked.
		var file struct {
			Questions map[string]decision.Question `yaml:"questions"`
			Rest      map[string]yaml.Node         `yaml:",inline"`
		}
		err := decodeOverlay(&file, o.data)
		if err == nil {
			_, err = decision.Questions(file.Questions)
		}
		for _, name := range slices.Sorted(maps.Keys(file.Questions)) {
			if err == nil {
				err = file.Questions[name].Exist(c.root)
			}
		}
		if err != nil {
			return nil, fmt.Errorf("%s: %w", o.name, err)
		}
		maps.Copy(byName, file.Questions)
	}
	return decision.Questions(byName)
}

func chooseModel(name string, overlays []overlayFile) (decision.Model, error) {
	models := map[string]decision.Model{}
	defaultName, setBy := "", "-model"
	for _, o := range overlays {
		// Rest takes the other sections, which load has checked.
		var file struct {
			DefaultModel string                    `yaml:"default-model"`
			Models       map[string]decision.Model `yaml:"models"`
			Rest         map[string]yaml.Node      `yaml:",inline"`
		}
		if err := decodeOverlay(&file, o.data); err != nil {
			return decision.Model{}, fmt.Errorf("%s: %w", o.name, err)
		}
		for _, n := range slices.Sorted(maps.Keys(file.Models)) {
			if err := file.Models[n].Validate(); err != nil {
				return decision.Model{}, fmt.Errorf("%s: models: %s: %w", o.name, n, err)
			}
		}
		maps.Copy(models, file.Models)
		if name == "" && file.DefaultModel != "" {
			defaultName, setBy = file.DefaultModel, o.name+": default-model"
		}
	}
	name = cmp.Or(name, defaultName)
	m, ok := models[name]
	if !ok {
		return m, fmt.Errorf("%s: unknown model %q: use %s, or add it under models in .vibekill.yaml", setBy, name, strings.Join(slices.Sorted(maps.Keys(models)), ", "))
	}
	m.Name = name
	return m, nil
}

// importRules is the import rules in the order of the config file.
type importRules deps.Rules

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
			r := deps.Rule{Section: paths.Clean(section.Value), Dir: paths.Clean(dir.Value), At: span(list, "")}
			if list.Kind != yaml.SequenceNode || slices.ContainsFunc(list.Content, func(im *yaml.Node) bool { return target(im).Kind != yaml.ScalarNode }) {
				return fmt.Errorf("line %d: %s needs a list of directories, such as [ui], or [] if it may import nothing", dir.Line, dir.Value)
			}
			for _, im := range list.Content {
				r.Imports = append(r.Imports, paths.Clean(target(im).Value))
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

func (c *config) disable(names []string) {
	for _, name := range names {
		c.Checks.levels[name] = "off"
	}
	c.disabled = append(c.disabled, names...)
	clear(c.cache)
}

func (c *config) at(lang vibekill.Language, file string) *config {
	var idx []int
	for i, o := range c.Overrides {
		if o.matches(lang, file) {
			idx = append(idx, i)
		}
	}
	return c.with(idx)
}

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
		_ = c.Overrides[i].checks.Decode(&r.Checks)
	}
	for _, name := range c.disabled {
		r.Checks.levels[name] = "off"
	}
	c.cache[k] = r
	return r
}

func (c *config) checks() []vibekill.Check {
	on := c.Checks.enabled(allChecks(c))
	for i := range c.Overrides {
		on = append(on, c.with([]int{i}).Checks.enabled(allChecks(c))...)
	}
	return slices.DeleteFunc(allChecks(c), func(ch vibekill.Check) bool {
		return !slices.ContainsFunc(on, func(e vibekill.Check) bool { return e.Name == ch.Name })
	})
}

func (c *config) dirChecks(lang vibekill.Language, files []string) ([]vibekill.Check, error) {
	var idx []int
	for i, o := range c.Overrides {
		n := 0
		for _, f := range files {
			if o.matches(lang, f) {
				n++
			}
		}
		if n > 0 && n < len(files) && len(o.tuned) > 0 {
			return nil, fmt.Errorf("%s: line %d: the settings of a check cannot differ between the files of one directory, and this override selects only some files of %s: name the directory, or change only the level",
				o.file, o.tuned[0].line, path.Dir(files[0]))
		}
		if n > 0 {
			idx = append(idx, i)
		}
	}
	on := map[string]bool{}
	for _, f := range files {
		for name, level := range c.at(lang, f).Checks.levels {
			on[name] = on[name] || level != "off"
		}
	}
	return slices.DeleteFunc(allChecks(c.with(idx)), func(ch vibekill.Check) bool { return !on[ch.Name] }), nil
}

func allChecks(cfg *config) []vibekill.Check {
	return slices.Concat(comments.Checks(cfg.Checks.Comments), patterns.Checks(cfg.Checks.Patterns), reuse.Checks(cfg.Checks.Reuse), api.Checks(), deps.Checks(deps.Rules(cfg.Checks.Deps.Imports), cfg.root), size.Checks(cfg.Checks.Size), doc.Checks(cfg.root))
}

func runConfig(fs *flag.FlagSet, args []string) (bool, error) {
	list := fs.Bool("checks", false, "list the checks instead, with their levels in this repository and the languages they read")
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
		fmt.Printf("%-28s %-6s %-27s %s\n", c.Name, cfg.Checks.levels[c.Name], reads(c), c.Doc)
	}
	return true, nil
}
