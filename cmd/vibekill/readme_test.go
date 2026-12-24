package main

import (
	"bytes"
	"flag"
	"os"
	"strings"
	"testing"

	"github.com/tsaarni/vibekill"
)

var update = flag.Bool("update", false, "rewrite the README example with the output")

// TestReadmeExample checks that the example in README.md is the output of
// vibekill check -v on testdata/example.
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
	const open, end = "```text\n", "```\n"
	text := string(data)
	start := strings.Index(text, open) + len(open)
	stop := start + strings.Index(text[start:], end)
	if start < len(open) || stop < start {
		t.Fatalf("no %q block in %s", open, readme)
	}
	if *update {
		if err := os.WriteFile(readme, []byte(text[:start]+got+text[stop:]), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	if want := text[start:stop]; got != want {
		t.Errorf("README example is out of date; go test ./cmd/vibekill -run ReadmeExample -update rewrites it. vibekill check -v %s prints:\n%s", dir, got)
	}
}
