package main

import (
	"strings"
	"testing"

	"github.com/tsaarni/vibekill"
)

func TestSelf(t *testing.T) {
	cfg, err := load(nil, ".")
	if err != nil {
		t.Fatal(err)
	}
	langs, err := selectLangs(allLangs(), "go")
	if err != nil {
		t.Fatal(err)
	}
	var errChecks []vibekill.Check
	for _, c := range allChecks(cfg) {
		if cfg.Checks.levels[c.Name] == "error" {
			errChecks = append(errChecks, c)
		}
	}
	r, err := vibekill.Run([]string{"../.."}, langs, errChecks, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Findings) > 0 {
		var lines []string
		for _, f := range r.Findings {
			lines = append(lines, f.String())
		}
		t.Errorf("vibekill fails its own error checks:\n%s", strings.Join(lines, "\n"))
	}
}
