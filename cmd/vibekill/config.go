// Loading .vibekill.yaml over the defaults, and choosing the enabled checks.

package main

import (
	"bytes"
	_ "embed"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"

	"go.yaml.in/yaml/v3"

	"github.com/tsaarni/vibekill"
	"github.com/tsaarni/vibekill/check/comments"
	"github.com/tsaarni/vibekill/check/patterns"
	"github.com/tsaarni/vibekill/check/reuse"
	"github.com/tsaarni/vibekill/check/size"
)

//go:embed default.yaml
var defaultConfig []byte

type config struct {
	Checks   map[string]string `yaml:"checks"`
	Settings settings          `yaml:"settings"`
	Prompt   string            `yaml:"prompt"` // printed after findings, for the agent
}

// settings holds the check settings of each package, side by side in YAML.
type settings struct {
	Comments comments.Config `yaml:",inline"`
	Patterns patterns.Config `yaml:",inline"`
	Reuse    reuse.Config    `yaml:",inline"`
	Size     size.Config     `yaml:",inline"`
}

func load(path string) (*config, error) {
	cfg := &config{}
	if err := yaml.Unmarshal(defaultConfig, cfg); err != nil {
		return nil, err
	}
	name := path
	if name == "" {
		name = ".vibekill.yaml"
	}
	data, err := os.ReadFile(name)
	if path == "" && errors.Is(err, fs.ErrNotExist) {
		return cfg, nil
	}
	if err != nil {
		return nil, err
	}
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(cfg); err != nil && !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	return cfg, nil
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
