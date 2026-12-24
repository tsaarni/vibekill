package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// TestCommands checks the result of commands in a small project: whether
// they succeed or answer no, also with a flag after an argument.
func TestCommands(t *testing.T) {
	dir := t.TempDir()
	for name, text := range map[string]string{
		".vibekill.yaml": "settings:\n  dependency/rule:\n    imports:\n      .:\n        web: [log]\n        log: []\n",
		"web/web.ts":     "import { log } from '../log/log';\nexport const web = log;\n",
		"log/log.ts":     "export const log = 1;\n",
	} {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	old, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(old)
	t.Setenv(provider.KeyVar, "")
	for _, tt := range []struct{ args, want string }{
		{"explain web", "yes"},
		{"explain web log", "yes"},
		{"explain log web", "no"},
		{"explain log -config .vibekill.yaml web", "no"},
		{"deps web", "yes"},
		{"dismiss -list", "yes"},
		{"check -only dependency/rule", "yes"},
		{"check -only x", "-only: x is unknown or turned off; vibekill config -checks lists the checks"},
		{"decide", "decide needs an API key for Gemini: set GEMINI_API_KEY"},
		{"decide -dry-run", "yes"},
		{"decide -dry-run -skip x", "-skip: x is unknown or turned off; the questions are decide/hidden-error, decide/unneeded-comment, decide/weak-test"},
		{"config", "yes"},
		{"config -checks", "yes"},
	} {
		args := strings.Fields(tt.args)
		c := commands[slices.IndexFunc(commands, func(c command) bool { return c.name == args[0] })]
		ok, err := c.run(c.flags(), args[1:])
		got := map[bool]string{true: "yes", false: "no"}[ok]
		if err != nil {
			got = err.Error()
		}
		if got != tt.want {
			t.Errorf("%s: got %q, want %q", tt.args, got, tt.want)
		}
	}
}

// TestSelection checks which names -only and -skip turn off.
func TestSelection(t *testing.T) {
	tests := []struct {
		sel  selection
		want string
	}{
		{selection{}, ""},
		{selection{only: "a/x"}, "a/y decide/z"},
		{selection{only: "z, a/x"}, "a/y"},
		{selection{skip: "decide/z,a/y"}, "a/y decide/z"},
		{selection{only: "a/x,a/y", skip: "a/y"}, "a/y decide/z"},
		{selection{only: "x"}, "-only: x is unknown or turned off"},
		{selection{skip: "a/q"}, "-skip: a/q is unknown or turned off"},
	}
	for _, tt := range tests {
		off, err := tt.sel.off([]string{"a/x", "a/y", "decide/z"})
		got := strings.Join(off, " ")
		if err != nil {
			got = err.Error()
		}
		if got != tt.want {
			t.Errorf("%+v: got %q, want %q", tt.sel, got, tt.want)
		}
	}
}
