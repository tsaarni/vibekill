package main

import (
	"testing"
)

func TestSelectLangsAliases(t *testing.T) {
	for in, want := range map[string]string{
		"go":         "go",
		"golang":     "go",
		"ts":         "typescript",
		"tsx":        "typescript",
		"js":         "typescript",
		"javascript": "typescript",
		"TypeScript": "typescript",
		"java":       "java",
		"py":         "python",
		"Java":       "java",
	} {
		got, err := selectLangs(allLangs(), in)
		if err != nil {
			t.Fatalf("selectLangs(%q): %v", in, err)
		}
		if len(got) != 1 || got[0].Name() != want {
			t.Errorf("selectLangs(%q) = %v, want [%s]", in, got, want)
		}
	}
	if _, err := selectLangs(allLangs(), "rust"); err == nil {
		t.Fatal("expected error for unknown language")
	}
}
