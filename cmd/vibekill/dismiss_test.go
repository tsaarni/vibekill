package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/tsaarni/vibekill"
)

func TestDismissals(t *testing.T) {
	root := t.TempDir()
	file := filepath.Join(root, "a.go")
	at := func(line int, msg, other string) vibekill.Finding {
		return vibekill.Finding{Check: "reuse/copied-func", Decl: "F", Msg: msg, Pos: vibekill.Pos{File: file, Line: line},
			About: vibekill.Ref{File: filepath.Join(root, "b.go"), Name: other}}
	}
	limits := map[string]string{"reuse/copied-func": "hint", "comment/missing": "error"}
	level := func(check, _ string) string { return limits[check] }
	r := &vibekill.Result{Findings: []vibekill.Finding{
		at(3, "F has 12 lines like G", "G"),
		{Check: "comment/missing", Decl: "F", Msg: "no doc", Pos: vibekill.Pos{File: file, Line: 3}},
	}}

	d, err := loadDismissals(root)
	if err != nil {
		t.Fatal(err)
	}
	if err := dismiss(r, level, file+":3:reuse/copied-func", "", root, d); err == nil {
		t.Error("dismissed without a reason")
	}
	if err := dismiss(r, level, file+":3", "similar code, different jobs", root, d); err == nil {
		t.Error("dismissed without :check")
	}
	if err := dismiss(r, level, file+":3:comment/missing", "why", root, d); err == nil {
		t.Error("dismissed an error")
	}
	if err := dismiss(r, level, file+":4:reuse/copied-func", "why", root, d); err == nil {
		t.Error("dismissed a line without findings")
	}
	if err := dismiss(r, level, file+":3:reuse/copied-func", "similar code, different jobs", root, d); err != nil {
		t.Fatal(err)
	}

	d, err = loadDismissals(root)
	if err != nil {
		t.Fatal(err)
	}
	if !d.has(key(at(40, "F now calls a, b like G", "G"), root)) {
		t.Error("dismissal lost when the finding moved and its message changed")
	}
	if got := d.keys[key(at(3, "F has 12 lines like G", "G"), root)]; got != "similar code, different jobs" {
		t.Errorf("reason = %q, want the recorded one", got)
	}
	if d.has(key(at(3, "F has 12 lines like H", "H"), root)) {
		t.Error("dismissal matched a finding about another function")
	}
	data, err := os.ReadFile(filepath.Join(root, dismissedFile))
	if err != nil {
		t.Fatal(err)
	}
	if want := "reuse/copied-func\ta.go\tF\tb.go:G\tsimilar code, different jobs\n"; string(data) != want {
		t.Errorf("%s = %q, want %q", dismissedFile, data, want)
	}

	all := func(string, string) bool { return true }
	live := map[string]bool{key(at(3, "F has 12 lines like G", "G"), root): true}
	if stale := d.stale(live, all, root); len(stale) != 0 {
		t.Errorf("stale = %v, want none", stale)
	}
	if stale := d.stale(map[string]bool{}, func(string, string) bool { return false }, root); len(stale) != 0 {
		t.Errorf("stale outside the run = %v, want none", stale)
	}
	stale := d.stale(map[string]bool{}, all, root)
	if len(stale) != 1 {
		t.Fatalf("stale = %v, want one", stale)
	}
	if err := d.remove(stale); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, dismissedFile)); !os.IsNotExist(err) {
		t.Errorf("%s left behind when empty: %v", dismissedFile, err)
	}
}

// TestInRun checks that only the files of the run count, so that a run of a
// part of the project keeps the dismissals of the rest.
func TestInRun(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ts, err := selectLangs(allLangs(), "ts")
	if err != nil {
		t.Fatal(err)
	}
	in := inRun([]string{filepath.Join(dir, "web")}, ts, []vibekill.Check{{Name: "comment/missing"}})
	for file, want := range map[string]bool{"web/ui/a.ts": true, "web/a.go": false, "website/a.ts": false} {
		if got := in("comment/missing", filepath.Join(dir, file)); got != want {
			t.Errorf("%s in the run = %v, want %v", file, got, want)
		}
	}
	if in("comment/repeats-code", filepath.Join(dir, "web/a.ts")) {
		t.Error("a check that is not in the run counts")
	}
}
