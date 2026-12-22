package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// TestParse checks flags after the other arguments, and that "--" ends them.
func TestParse(t *testing.T) {
	for args, want := range map[string]string{
		"a -v b":    "a b",
		"-v a":      "a",
		"-v":        "",
		"-- -v":     "-v",
		"a -- b -v": "a b -v",
	} {
		fs := command{}.flags()
		verbose := fs.Bool("v", false, "")
		rest, err := parse(fs, strings.Fields(args))
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.Join(rest, " "); got != want || *verbose == strings.Contains(args, "--") {
			t.Errorf("%q: got %q with -v %v, want %q", args, got, *verbose, want)
		}
	}
}

// TestCommands checks the result of commands in a small project: whether
// they succeed, answer no, or fail with an error.
func TestCommands(t *testing.T) {
	dir := t.TempDir()
	for name, text := range map[string]string{
		".vibekill.yaml": "settings:\n  dependency-rule:\n    imports:\n      .:\n        web: [log]\n        log: []\n",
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
	for _, tt := range []struct{ args, want string }{
		{"explain web", "yes"},
		{"explain web log", "yes"},
		{"explain log web", "no"},
		{"explain", "one or two directories"},
		{"explain ..", "not in the repository"},
		{"deps", "yes"},
		{"deps web", "yes"},
		{"deps missing", "missing"},
		{"judge", "file:line:check"},
		{"judge -list -prune", "only one of"},
		{"judge -list -reason x", "only one of"},
		{"judge -list", "yes"},
		{"config", "yes"},
		{"config -checks -config .vibekill.yaml", "yes"},
		{"config -config .vibekill.yaml", "only with -checks"},
	} {
		args := strings.Fields(tt.args)
		c := commands[slices.IndexFunc(commands, func(c command) bool { return c.name == args[0] })]
		ok, err := c.run(c.flags(), args[1:])
		got := map[bool]string{true: "yes", false: "no"}[ok]
		if err != nil {
			got = err.Error()
		}
		if got != tt.want && (err == nil || !strings.Contains(got, tt.want)) {
			t.Errorf("%s: got %q, want %q", tt.args, got, tt.want)
		}
	}
}
