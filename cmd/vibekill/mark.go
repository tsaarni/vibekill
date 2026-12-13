package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// The mark is where a session started: a commit of the working tree, and the
// keys of the findings it had. It is kept in the git directory, per worktree.
const markFile = "vibekill-mark"

func gitOutput(args ...string) (string, error) {
	out, err := exec.Command("git", args...).Output()
	if err != nil {
		return "", fmt.Errorf("git %s: %w", strings.Join(args, " "), err)
	}
	return strings.TrimSpace(string(out)), nil
}

// repoRoot returns the top of the git repository, or the current directory
// outside one.
func repoRoot() string {
	root, err := gitOutput("rev-parse", "--show-toplevel")
	if err != nil {
		root, _ = os.Getwd()
	}
	if real, err := filepath.EvalSymlinks(root); err == nil {
		root = real
	}
	return root
}

// snapshot returns a commit of the working tree without changing it, the
// index or the stash list. Untracked files are not in it.
func snapshot() (string, error) {
	commit, err := gitOutput("stash", "create")
	if err != nil || commit != "" {
		return commit, err
	}
	return gitOutput("rev-parse", "HEAD")
}

func markPath() (string, error) {
	return gitOutput("rev-parse", "--git-path", markFile)
}

func writeMark(commit string, keys []string) error {
	path, err := markPath()
	if err != nil {
		return err
	}
	return os.WriteFile(path, []byte(commit+"\n"+strings.Join(keys, "\n")+"\n"), 0o644)
}

var errNoMark = errors.New("no mark: run vibekill -mark when the session starts")

func readMark() (string, map[string]bool, error) {
	path, err := markPath()
	if err != nil {
		return "", nil, err
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil, errNoMark
	}
	if err != nil {
		return "", nil, err
	}
	commit, rest, _ := strings.Cut(string(data), "\n")
	keys := map[string]bool{}
	for _, k := range strings.Split(rest, "\n") {
		if k != "" {
			keys[k] = true
		}
	}
	return commit, keys, nil
}
