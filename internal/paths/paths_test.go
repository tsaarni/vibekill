package paths_test

import (
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/tsaarni/vibekill/internal/paths"
)

// TestFilter checks which paths a filter from the config file selects.
func TestFilter(t *testing.T) {
	for _, tt := range []struct {
		filter, path string
		want         bool
	}{
		{"{}", "web/a.ts", true},
		{"paths: [web]", "web/a.ts", true},
		{"paths: [web]", "web/cart/a.ts", true},
		{"paths: [web]", "website/a.ts", false},
		{"paths: [web]", "lib/web/a.ts", false},
		{"paths: [web/a.ts]", "web/a.ts", true},
		{"paths: [web/a.ts]", "web/b.ts", false},
		{`paths: ["*.go"]`, "a.go", true},
		{`paths: ["*.go"]`, "web/a.go", false},
		{`paths: ["**/*_test.go"]`, "a_test.go", true},
		{`paths: ["**/*_test.go"]`, "web/cart/a_test.go", true},
		{"paths: [web/, ./lib]", "web/a.ts", true},
		{"paths: [web/, ./lib]", "lib/a.ts", true},
		{"paths: [web/*/old]", "web/cart/old/a.ts", true},
		{"paths: [web/*/old]", "web/a/b/old/a.ts", false},
		{`paths: ["**/old"]`, "old/a.ts", true},
		{`paths: ["**/old"]`, "web/a/b/old/c/a.ts", true},
		{`paths: ["app/[id]", "lib{a,b}", "x?"]`, "app/[id]/a.ts", true},
		{`paths: ["app/[id]", "lib{a,b}", "x?"]`, "app/i/a.ts", false},
		{`paths: ["app/[id]", "lib{a,b}", "x?"]`, "liba/a.ts", false},
		{`paths: ["app/[id]", "lib{a,b}", "x?"]`, "xy/a.ts", false},
		{"skip-paths: [web]", "lib/a.ts", true},
		{"skip-paths: [web]", "web/a.ts", false},
		{"{paths: [web], skip-paths: [web/a.ts]}", "web/b.ts", true},
		{"{paths: [web], skip-paths: [web/a.ts]}", "web/a.ts", false},
		{`paths: ["**"]`, "../lib/a.ts", false},
	} {
		var f paths.Filter
		if err := yaml.Unmarshal([]byte(tt.filter), &f); err != nil {
			t.Fatal(err)
		}
		if got := f.Selects(tt.path); got != tt.want {
			t.Errorf("%s: selects %s = %v, want %v", tt.filter, tt.path, got, tt.want)
		}
	}
}
