package patterns_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/tsaarni/vibekill"
	"github.com/tsaarni/vibekill/lang/golang"
	"github.com/tsaarni/vibekill/patterns"
)

func TestPatternsGo(t *testing.T) {
	r, err := vibekill.Run([]string{"testdata"}, []vibekill.Language{golang.New()}, patterns.Checks(), nil)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, f := range r.Findings {
		got = append(got, strings.TrimPrefix(f.String(), "testdata/"))
	}
	want := []string{
		`p/p.go:11:13: getter GetName only returns a field: name it Name (getter)`,
		`p/p.go:15:6: Open only passes its parameters on to another function (pass-through)`,
		`p/p.go:23:6: helper is short and called from one place only: inline it (single-use-func)`,
		`p/p.go:31:6: interface Store has one implementation in the package, store (one-impl-interface)`,
		`p/p.go:33:6: store is an empty struct with methods: plain functions may do (empty-type-methods)`,
		`p/p.go:48:6: newT only returns a struct literal (literal-constructor)`,
		`p/p.go:58:2: error is both logged and returned (log-and-return)`,
		`p/p.go:66:2: error is discarded with _ = err (blank-err)`,
		`p/p.go:67:9: error message starts with "failed to" (failed-to)`,
		`p/p.go:71:17: panic is recovered (recover)`,
		`p/p.go:72:31: linter is silenced: //nolint:ineffassign (nolint)`,
		`p/p_test.go:6:2: test is skipped (skip-test)`,
		`utils/utils.go:1:1: package name utils says nothing about its contents (util-package)`,
	}
	if !slices.Equal(got, want) {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if r.Funcs != 20 {
		t.Errorf("got %d functions, want 20", r.Funcs)
	}
}
