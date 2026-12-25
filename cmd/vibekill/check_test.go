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

// TestTable checks that the table lists the check with the most findings first,
// and that an error in one file fails the run.
func TestTable(t *testing.T) {
	at := func(check, file string) vibekill.Finding {
		return vibekill.Finding{Check: check, Pos: vibekill.Pos{File: file}}
	}
	r := &vibekill.Result{Funcs: 9, Findings: []vibekill.Finding{at("a/few", "x.go"), at("a/many", "x.go"), at("a/many", "y.go")}}
	level := func(check, file string) string {
		if check == "a/many" && file == "y.go" {
			return "error"
		}
		return "hint"
	}
	var out strings.Builder
	if report(&out, r, []vibekill.Check{{Name: "a/none"}, {Name: "a/few"}, {Name: "a/many"}}, level, false, "", nil, "") {
		t.Error("the run passes with an error")
	}
	want := `
Checked 9 functions, not counting tests.
  check                        findings  setting
  a/many                              2  error/hint    FAILED
  a/few                               1  hint
`
	if !strings.HasSuffix(out.String(), want) {
		t.Errorf("got:\n%s\nwant at the end:\n%s", out.String(), want)
	}
}
