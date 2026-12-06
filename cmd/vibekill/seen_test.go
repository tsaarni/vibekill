package main

import (
	"path/filepath"
	"testing"

	"github.com/tsaarni/vibekill"
)

func TestSeenHints(t *testing.T) {
	path := filepath.Join(t.TempDir(), "seen")
	s, err := readSeen(path)
	if err != nil {
		t.Fatal(err)
	}
	f := vibekill.Finding{
		Pos:   vibekill.Pos{File: "a.go", Line: 10, Column: 1},
		Check: "nolint",
		Msg:   "linter is silenced: //nolint:errcheck",
		Decl:  "Foo",
	}
	all := func(string, string) bool { return true }
	fresh, err := s.update([]vibekill.Finding{f}, all)
	if err != nil || len(fresh) != 1 {
		t.Fatalf("first update: fresh=%d err=%v", len(fresh), err)
	}
	s2, err := readSeen(path)
	if err != nil {
		t.Fatal(err)
	}
	// Shifting line numbers should still be recognized as seen.
	f.Pos.Line = 25
	fresh, err = s2.update([]vibekill.Finding{f}, all)
	if err != nil || len(fresh) != 0 {
		t.Fatalf("second update: fresh=%d err=%v", len(fresh), err)
	}
}
