// This file reads the checks section of a config file and of its overrides: the
// level and the settings of each check.

package main

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/tsaarni/vibekill"
	"github.com/tsaarni/vibekill/check/comments"
	"github.com/tsaarni/vibekill/check/patterns"
	"github.com/tsaarni/vibekill/check/reuse"
	"github.com/tsaarni/vibekill/check/size"
)

// checkConfig holds the level and the settings of each check. Reading another
// checks section into it changes only what that section has.
type checkConfig struct {
	settings
	levels map[string]string
	tuned  []tuning
}

// settings holds the check settings of each package, side by side in YAML.
type settings struct {
	Comments comments.Config `yaml:",inline"`
	Deps     depsConfig      `yaml:"dependency/rule"`
	Patterns patterns.Config `yaml:",inline"`
	Reuse    reuse.Config    `yaml:"reuse/copied"`
	Size     size.Config     `yaml:"size/too-big"`
}

// depsConfig holds the settings of dependency/rule, which dependency/unlisted-dir uses too.
type depsConfig struct {
	Imports importRules `yaml:"imports"`
}

// tuning is a place in the config file that changes settings of a check.
type tuning struct {
	check string
	line  int
}

func (c *checkConfig) UnmarshalYAML(n *yaml.Node) error {
	// This rejects duplicate keys with their lines.
	var typed map[string]yaml.Node
	if err := n.Decode(&typed); err != nil {
		return err
	}
	if c.levels == nil {
		c.levels = map[string]string{}
	}
	all := allChecks(&config{})
	for i := 0; i+1 < len(n.Content); i += 2 {
		check, value := n.Content[i], target(n.Content[i+1])
		if !slices.ContainsFunc(all, func(ch vibekill.Check) bool { return ch.Name == check.Value }) {
			return fmt.Errorf("line %d: unknown check %q", check.Line, check.Value)
		}
		if err := c.read(check, value); err != nil {
			return err
		}
	}
	return nil
}

func (c *checkConfig) read(check, value *yaml.Node) error {
	if value.Kind != yaml.MappingNode {
		return c.setLevel(check, value)
	}
	known := settingNames(check.Value)
	own := &yaml.Node{Kind: yaml.MappingNode, Line: value.Line}
	for i := 0; i+1 < len(value.Content); i += 2 {
		k, v := value.Content[i], value.Content[i+1]
		if k.Value == "level" {
			if err := c.setLevel(check, target(v)); err != nil {
				return err
			}
			continue
		}
		if !slices.Contains(known, k.Value) {
			return fmt.Errorf("line %d: %s has no setting %q, only %s", k.Line, check.Value, k.Value, strings.Join(append([]string{"level"}, known...), ", "))
		}
		own.Content = append(own.Content, k, v)
	}
	if len(own.Content) == 0 {
		return nil
	}
	c.tuned = append(c.tuned, tuning{check.Value, check.Line})
	section := yaml.Node{Kind: yaml.MappingNode, Line: check.Line, Content: []*yaml.Node{check, own}}
	return section.Decode(&c.settings)
}

func (c *checkConfig) setLevel(check, level *yaml.Node) error {
	if !slices.Contains([]string{"error", "hint", "off"}, level.Value) {
		return fmt.Errorf("line %d: check %s: %q is not error, hint or off", check.Line, check.Value, level.Value)
	}
	c.levels[check.Value] = level.Value
	return nil
}

func (c checkConfig) validateLangs(langs []vibekill.Language, section *yaml.Node) error {
	for _, check := range allChecks(&config{}) {
		i := slices.IndexFunc(section.Content, func(n *yaml.Node) bool { return n.Value == check.Name })
		provides := func(l vibekill.Language) bool { return vibekill.Provides(l, check.Needs) }
		if i < 0 || c.levels[check.Name] == "off" || slices.ContainsFunc(langs, provides) {
			continue
		}
		var names []string
		for _, l := range langs {
			names = append(names, l.Name())
		}
		// "all code" becomes "only code".
		return fmt.Errorf("line %d: %s does not check %s, only %s", section.Content[i].Line, check.Name, list(names, "or"), strings.TrimPrefix(reads(check), "all "))
	}
	return nil
}

func settingNames(check string) []string {
	// The settings are structs without optional fields, so YAML writes all names.
	var all map[string]map[string]any
	data, _ := yaml.Marshal(settings{})
	_ = yaml.Unmarshal(data, &all)
	return slices.Sorted(maps.Keys(all[check]))
}

func (c checkConfig) enabled(checks []vibekill.Check) []vibekill.Check {
	return slices.DeleteFunc(checks, func(ch vibekill.Check) bool { return c.levels[ch.Name] == "off" })
}

func noSettings(section yaml.Node) error {
	if section.Kind == 0 {
		return nil
	}
	return fmt.Errorf("line %d: settings is no longer used: write the settings of a check under checks, such as size/too-big: {func-complexity: 20}", section.Line)
}
