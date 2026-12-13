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
	at := func(line int, msg string) vibekill.Finding {
		return vibekill.Finding{Check: "copied-func", Decl: "F", Msg: msg, Pos: vibekill.Pos{File: file, Line: line}}
	}
	limits := map[string]string{"copied-func": "hint", "doc": "error"}
	r := &vibekill.Result{Findings: []vibekill.Finding{
		at(3, "F has 12 lines like G"),
		{Check: "doc", Decl: "F", Msg: "no doc", Pos: vibekill.Pos{File: file, Line: 3}},
	}}

	j, err := loadJudgments(root)
	if err != nil {
		t.Fatal(err)
	}
	if err := judge(r, limits, file+":3", "", root, j); err == nil {
		t.Error("judged without a reason")
	}
	if err := judge(r, limits, file+":3", "same shape, different jobs", root, j); err == nil {
		t.Error("judged one of two findings without :check")
	}
	if err := judge(r, limits, file+":3:doc", "why", root, j); err == nil {
		t.Error("judged an error")
	}
	if err := judge(r, limits, file+":4", "why", root, j); err == nil {
		t.Error("judged a line without findings")
	}
	if err := judge(r, limits, file+":3:copied-func", "same shape, different jobs", root, j); err != nil {
		t.Fatal(err)
	}

	j, err = loadJudgments(root)
	if err != nil {
		t.Fatal(err)
	}
	if !j.keys[key(at(40, "F has 15 lines like G"), root)] {
		t.Error("judgment lost when the finding moved and its numbers changed")
	}
	if j.keys[key(at(3, "F has 12 lines like H"), root)] {
		t.Error("judgment matched a different finding")
	}

	all := func(string, string) bool { return true }
	live := map[string]bool{key(at(3, "F has 12 lines like G"), root): true}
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
