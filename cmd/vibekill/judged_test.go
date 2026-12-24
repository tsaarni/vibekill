package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/tsaarni/vibekill"
)

func TestJudgments(t *testing.T) {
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

	j, err := loadJudgments(root)
	if err != nil {
		t.Fatal(err)
	}
	if err := judge(r, level, file+":3:reuse/copied-func", "", root, j); err == nil {
		t.Error("judged without a reason")
	}
	if err := judge(r, level, file+":3", "similar code, different jobs", root, j); err == nil {
		t.Error("judged without :check")
	}
	if err := judge(r, level, file+":3:comment/missing", "why", root, j); err == nil {
		t.Error("judged an error")
	}
	if err := judge(r, level, file+":4:reuse/copied-func", "why", root, j); err == nil {
		t.Error("judged a line without findings")
	}
	if err := judge(r, level, file+":3:reuse/copied-func", "similar code, different jobs", root, j); err != nil {
		t.Fatal(err)
	}

	j, err = loadJudgments(root)
	if err != nil {
		t.Fatal(err)
	}
	if !j.has(key(at(40, "F now calls a, b like G", "G"), root)) {
		t.Error("judgment lost when the finding moved and its message changed")
	}
	if got := j.keys[key(at(3, "F has 12 lines like G", "G"), root)]; got != "similar code, different jobs" {
		t.Errorf("reason = %q, want the recorded one", got)
	}
	if j.has(key(at(3, "F has 12 lines like H", "H"), root)) {
		t.Error("judgment matched a finding about another function")
	}
	data, err := os.ReadFile(filepath.Join(root, judgedFile))
	if err != nil {
		t.Fatal(err)
	}
	if want := "reuse/copied-func\ta.go\tF\tb.go:G\tsimilar code, different jobs\n"; string(data) != want {
		t.Errorf("%s = %q, want %q", judgedFile, data, want)
	}

	all := func(string, string) bool { return true }
	live := map[string]bool{key(at(3, "F has 12 lines like G", "G"), root): true}
	if stale := j.stale(live, all, root); len(stale) != 0 {
		t.Errorf("stale = %v, want none", stale)
	}
	if stale := j.stale(map[string]bool{}, func(string, string) bool { return false }, root); len(stale) != 0 {
		t.Errorf("stale outside the run = %v, want none", stale)
	}
	stale := j.stale(map[string]bool{}, all, root)
	if len(stale) != 1 {
		t.Fatalf("stale = %v, want one", stale)
	}
	if err := j.remove(stale); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, judgedFile)); !os.IsNotExist(err) {
		t.Errorf("%s left behind when empty: %v", judgedFile, err)
	}
}
