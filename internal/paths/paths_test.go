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
		{"{}", "web", true},
		{"{}", ".", true},
		{"paths: [web]", "web", true},
		{"paths: [web]", "web/cart/old", true},
		{"paths: [web]", "website", false},
		{"paths: [web]", "lib/web", false},
		{"paths: [web/, ./lib]", "web/cart", true},
		{"paths: [web/, ./lib]", "lib", true},
		{"paths: [web/*/old]", "web/cart/old/a", true},
		{"paths: [web/*/old]", "web/a/b/old", false},
		{`paths: ["**/old"]`, "old", true},
		{`paths: ["**/old"]`, "web/a/b/old/c", true},
		{`paths: ["app/[id]", "lib{a,b}", "x?"]`, "app/[id]/edit", true},
		{`paths: ["app/[id]", "lib{a,b}", "x?"]`, "app/i", false},
		{`paths: ["app/[id]", "lib{a,b}", "x?"]`, "liba", false},
		{`paths: ["app/[id]", "lib{a,b}", "x?"]`, "xy", false},
		{"skip-paths: [web]", "lib", true},
		{"skip-paths: [web]", "web/cart", false},
		{"{skip-paths: [web/old], paths: [web]}", "web/cart", true},
		{"{skip-paths: [web/old], paths: [web]}", "web/old/a", false},
		{`paths: ["**"]`, "../lib", false},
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
