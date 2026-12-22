// The session mark is a snapshot of the working tree and its findings that
// -diff compares with.

package main

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/tsaarni/vibekill/internal/git"
)

// The mark is where a session started: a commit of the working tree, and the
// keys of the findings it had. It is kept in the git directory, per worktree.
const markFile = "vibekill-mark"

// repoRoot returns the top of the git repository that dir is in, or the
// current directory if dir is not in one.
func repoRoot(dir string) string {
	root, err := git.Line("-C", dir, "rev-parse", "--show-toplevel")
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
	commit, err := git.Line("stash", "create")
	if err != nil || commit != "" {
		return commit, err
	}
	return git.Line("rev-parse", "HEAD")
}

func markPath() (string, error) {
	return git.Line("rev-parse", "--git-path", markFile)
}

func writeMark(commit string, keys []string) error {
	path, err := markPath()
	if err != nil {
		return err
	}
	return os.WriteFile(path, []byte(commit+"\n"+strings.Join(keys, "\n")+"\n"), 0o644)
}

var errNoMark = errors.New("no mark: run vibekill check -mark when the session starts")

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
