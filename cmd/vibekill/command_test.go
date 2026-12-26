package main

import (
	"flag"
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
		".vibekill.yaml": "checks:\n  dependency/rule:\n    imports:\n      .:\n        web: [log]\n        log: []\n",
		"r.yaml":         "questions:\n  decision/r:\n    view: function\n    statement: S\n    message: M\n",
		"bad.yaml":       "questions:\n  decision/b:\n    view: function\n    statement: S\n",
		"web/web.ts":     "import { log } from '../log/log';\nexport const web = log;\n",
		"log/log.ts":     "export const log = 1;\n",
		"stdin.yaml":     "checks:\n  dependency/rule:\n    imports:\n      .:\n        web: []\nquestions:\n  decision/s:\n    view: function\n    statement: S\n",
		"model.yaml":     "default-model: x\n",
		"entry.yaml":     "models:\n  m: {url: 'https://example.com'}\n",
		"q.yaml":         "questions:\n  decision/q:\n    view: function\n    statement: S\n    message: M\n",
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
	t.Setenv("GEMINI_API_KEY", "")
	t.Setenv("OPENROUTER_API_KEY", "")
	oldStdin := os.Stdin
	defer func() { os.Stdin = oldStdin }()
	for _, tt := range []struct{ args, want string }{
		{"explain web", "yes"},
		{"explain web log", "yes"},
		{"explain log web", "no"},
		{"explain log -config .vibekill.yaml web", "no"},
		{"explain web log -config -", "no"},
		{"explain web log -config - -config .vibekill.yaml", "yes"},
		{"deps web", "yes"},
		{"dismiss -list", "yes"},
		{"check -only dependency/rule", "yes"},
		{"check -only x", "-only: x is unknown or turned off; vibekill config -checks lists the checks"},
		{"decide", "yes"}, // The project has no questions.
		{"decide -config q.yaml", "decide needs an API key for generativelanguage.googleapis.com: set GEMINI_API_KEY"},
		{"decide -model openrouter-jev -view function -statement S", "decide needs an API key for openrouter.ai: set OPENROUTER_API_KEY"},
		{"decide -dry-run -model x -config q.yaml", `-model: unknown model "x": use gemini, jev, openrouter-jev, or add it under models in .vibekill.yaml`},
		{"decide -dry-run -config model.yaml", `model.yaml: default-model: unknown model "x": use gemini, jev, openrouter-jev, or add it under models in .vibekill.yaml`},
		{"decide -dry-run -config entry.yaml", "entry.yaml: models: m: a model needs url and id"},
		{"decide -dry-run -config q.yaml", "yes"},
		{"decide -dry-run -config q.yaml -skip x", "-skip: x is unknown or turned off; the questions are decision/q"},
		{"decide -dry-run -config q.yaml -config r.yaml -only q,r", "yes"},
		{"decide -dry-run -config q.yaml -config bad.yaml", "bad.yaml: decision/b: a question needs a message"},
		{"decide -dry-run -config q.yaml -config -", "standard input: decision/s: a question needs a message"},
		{"decide -dry-run -config - -config -", "-config - can be given only once, because standard input can be read only once"},
		{"decide -dry-run -view function -statement S", "yes"},
		{"decide -dry-run -view type -statement S", `unknown view "type": use comment, file, function, section, test`},
		{"decide -dry-run -view function", "-view and -statement go together, and -true-when and -false-when need both, such as -view function -statement \"The function has a side effect that its name does not say.\""},
		{"decide -dry-run -true-when T", "-view and -statement go together, and -true-when and -false-when need both, such as -view function -statement \"The function has a side effect that its name does not say.\""},
		{"decide -dry-run -view function -statement Writes?", "-statement needs a statement that can be true or false and not a question, such as \"The function writes a file.\""},
		{"decide -dry-run -view function -statement S -config q.yaml", "-statement asks one question, so it does not go with -config, -only or -skip"},
		{"check web log/log.ts", "yes"},
		{"check web nope", `path "nope" matches no file or directory`},
		{"check -diff web nope", `path "nope" matches no file or directory`},
		{"check -diff nope", `path "nope" matches no file or directory; to compare with a revision, write -diff=nope`},
		{"decide -dry-run -config q.yaml nope", `path "nope" matches no file or directory`},
		{"deps nope", `path "nope" matches no file or directory`},
		{"stats -only x", "-only: x is unknown or turned off; vibekill config -checks lists the checks"},
		{"config", "yes"},
		{"config -checks", "yes"},
	} {
		stdin, err := os.Open("stdin.yaml")
		if err != nil {
			t.Fatal(err)
		}
		os.Stdin = stdin
		args := strings.Fields(tt.args)
		c := commands[slices.IndexFunc(commands, func(c command) bool { return c.name == args[0] })]
		ok, err := c.run(c.flags(), args[1:])
		stdin.Close()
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
		{selection{only: "a/x"}, "a/y decision/z"},
		{selection{only: "z, a/x"}, "a/y"},
		{selection{skip: "decision/z,a/y"}, "a/y decision/z"},
		{selection{only: "a/x,a/y", skip: "a/y"}, "a/y decision/z"},
		{selection{only: "a"}, "decision/z"},
		{selection{only: "a", skip: "a/y"}, "a/y decision/z"},
		{selection{only: "x"}, "-only: x is unknown or turned off"},
		{selection{skip: "a/q"}, "-skip: a/q is unknown or turned off"},
	}
	for _, tt := range tests {
		off, err := tt.sel.off([]string{"a/x", "a/y", "decision/z"})
		got := strings.Join(off, " ")
		if err != nil {
			got = err.Error()
		}
		if got != tt.want {
			t.Errorf("%+v: got %q, want %q", tt.sel, got, tt.want)
		}
	}
}

func TestDiffFlag(t *testing.T) {
	for args, want := range map[string]diffFlag{
		"":           {},
		"-diff":      {set: true},
		"-diff=main": {set: true, rev: "main"},
		"-diff=true": {set: true},
	} {
		var d diffFlag
		fs := flag.NewFlagSet("", flag.ContinueOnError)
		fs.Var(&d, "diff", "")
		if err := fs.Parse(strings.Fields(args)); err != nil {
			t.Fatal(err)
		}
		if d != want {
			t.Errorf("%q: got %+v, want %+v", args, d, want)
		}
	}
}
