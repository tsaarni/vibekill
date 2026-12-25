package main

import (
	"testing"
)

func TestSelectLangsAliases(t *testing.T) {
	for in, want := range map[string]string{
		"go":         "Go",
		"golang":     "Go",
		"ts":         "TypeScript",
		"tsx":        "TypeScript",
		"js":         "TypeScript",
		"javascript": "TypeScript",
		"TypeScript": "TypeScript",
		"java":       "Java",
		"py":         "Python",
		"Java":       "Java",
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
