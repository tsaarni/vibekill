package main

import (
	"testing"

	"github.com/tsaarni/vibekill"
)

func TestLoadDefaultConfig(t *testing.T) {
	cfg, err := load("")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Checks["empty-type-methods"] != "hint" {
		t.Errorf("empty-type-methods = %q, want hint", cfg.Checks["empty-type-methods"])
	}
	if cfg.Checks["empty-catch"] != "hint" {
		t.Errorf("empty-catch = %q, want hint", cfg.Checks["empty-catch"])
	}
	if cfg.Settings.Doc.Complexity != 20 {
		t.Errorf("doc.complexity = %d, want 20", cfg.Settings.Doc.Complexity)
	}
}

func TestEnabledRejectsUnknown(t *testing.T) {
	checks := []vibekill.Check{{Name: "doc"}}
	if _, err := enabled(checks, map[string]string{"doc": "error", "typo": "hint"}); err == nil {
		t.Fatal("expected error for unknown check")
	}
	if _, err := enabled(checks, map[string]string{"doc": "warn"}); err == nil {
		t.Fatal("expected error for invalid level")
	}
}

func TestNormalizeLangName(t *testing.T) {
	for in, want := range map[string]string{
		"go":         "go",
		"golang":     "go",
		"ts":         "typescript",
		"tsx":        "typescript",
		"TypeScript": "typescript",
	} {
		if got := normalizeLangName(in); got != want {
			t.Errorf("normalizeLangName(%q) = %q, want %q", in, got, want)
		}
	}
}
