package main

import (
	"bytes"
	"os"
	"strings"
	"testing"

	"github.com/tsaarni/vibekill"
)

// TestReadmeExample checks that vibekill check -v on testdata/example prints
// the findings in the example in README.md.
func TestReadmeExample(t *testing.T) {
	const dir = "testdata/example"
	cfg, err := load(nil, ".")
	if err != nil {
		t.Fatal(err)
	}
	checks, err := enabled(allChecks(cfg), cfg.Checks)
	if err != nil {
		t.Fatal(err)
	}
	r, err := vibekill.Run([]string{dir}, allLangs(), checks, nil)
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	report(&out, r, checks, func(check, _ string) string { return cfg.Checks[check] }, true, "", nil, cfg.Prompt)
	got := strings.ReplaceAll(out.String(), dir+"/", "")

	const readme = "../../README.md"
	data, err := os.ReadFile(readme)
	if err != nil {
		t.Fatal(err)
	}
	_, text, _ := strings.Cut(string(data), "```text\n")
	example, _, ok := strings.Cut(text, "```\n")
	if !ok {
		t.Fatalf("no example in %s", readme)
	}
	for _, line := range strings.SplitAfter(strings.TrimSuffix(example, "\n"), "\n") {
		if !strings.Contains(got, "\n"+line) && !strings.HasPrefix(got, line) {
			t.Errorf("README example has a finding that vibekill check -v %s does not print:\n%sThe output is:\n%s", dir, line, got)
		}
	}
}
