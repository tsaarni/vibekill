package vibekill

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"path"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/tsaarni/vibekill/internal/git"
)

// Changed holds the lines that differ from a git revision.
type Changed struct {
	// lines holds the changed lines by absolute path. A new file has nil lines.
	lines map[string]map[int]bool
	// dirs holds the absolute paths of directories with new, changed or
	// deleted files.
	dirs map[string]bool
	// paths maps a file as given to Has to its resolved path.
	paths map[string]string
	// root is the root of the repository.
	root string
	// base is the merge base commit.
	base string
}

// ChangedSince returns the lines of the working tree that differ from the
// merge base of base and HEAD. Untracked files count as new. It runs git in
// the current directory.
func ChangedSince(base string) (*Changed, error) {
	mergeBase, err := git.Run("merge-base", base, "HEAD")
	if err != nil {
		commits, listErr := git.Run("rev-list", "--all", "--max-count=1")
		if listErr == nil && len(commits) == 0 {
			err = errors.New("the repository has no commits to compare with")
		}
		return nil, err
	}
	return ChangedFrom(strings.TrimSpace(string(mergeBase)))
}

// ChangedFrom returns the lines of the working tree that differ from commit,
// such as a snapshot of the working tree that is not an ancestor of HEAD.
func ChangedFrom(commit string) (*Changed, error) {
	top, err := git.Run("rev-parse", "--show-toplevel")
	if err != nil {
		return nil, err
	}
	root := strings.TrimSpace(string(top))
	if real, err := filepath.EvalSymlinks(root); err == nil {
		root = real
	}
	c := &Changed{
		lines: map[string]map[int]bool{},
		dirs:  map[string]bool{},
		paths: map[string]string{},
		root:  root,
		base:  commit,
	}
	diff, err := git.Run("-c", "core.quotePath=false", "diff", "-U0", "--no-color", "--no-ext-diff",
		"--src-prefix=a/", "--dst-prefix=b/", c.base)
	if err != nil {
		return nil, err
	}
	var lines map[int]bool
	header := false
	sc := bufio.NewScanner(bytes.NewReader(diff))
	sc.Buffer(nil, len(diff)+1)
	for sc.Scan() {
		line := sc.Text()
		switch {
		case strings.HasPrefix(line, "diff --git "):
			header = true
		case header && strings.HasPrefix(line, "--- a/"):
			c.dirs[filepath.Dir(filepath.Join(root, line[len("--- a/"):]))] = true
		case header && strings.HasPrefix(line, "+++ "):
			lines = map[int]bool{}
			if name, ok := strings.CutPrefix(line, "+++ b/"); ok {
				c.lines[filepath.Join(root, name)] = lines
				c.dirs[filepath.Dir(filepath.Join(root, name))] = true
			}
		case strings.HasPrefix(line, "@@ "):
			header = false
			fields := strings.Fields(line)
			start, count, _ := strings.Cut(strings.TrimPrefix(fields[2], "+"), ",")
			n, err := strconv.Atoi(start)
			if err != nil {
				return nil, fmt.Errorf("git diff: bad hunk %q", line)
			}
			k := 1
			if count != "" {
				k, _ = strconv.Atoi(count)
			}
			for i := n; i < n+k; i++ {
				lines[i] = true
			}
		}
	}
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("git diff: %w", err)
	}
	untracked, err := git.Run("ls-files", "--others", "--exclude-standard", "--full-name", "-z", root)
	if err != nil {
		return nil, err
	}
	for _, name := range strings.Split(string(untracked), "\x00") {
		if name != "" {
			c.lines[filepath.Join(root, name)] = nil
			c.dirs[filepath.Dir(filepath.Join(root, name))] = true
		}
	}
	return c, nil
}

// Has reports whether line of file is changed. A relative file is taken from
// the current directory.
func (c *Changed) Has(file string, line int) bool {
	lines, ok := c.lines[c.abs(file)]
	return ok && (lines == nil || lines[line])
}

// Touches reports whether a line of s is changed.
func (c *Changed) Touches(s Span) bool {
	for line := s.Start.Line; line <= s.End.Line; line++ {
		if c.Has(s.Start.File, line) {
			return true
		}
	}
	return false
}

func (c *Changed) abs(path string) string {
	abs, ok := c.paths[path]
	if !ok {
		abs, _ = filepath.Abs(path)
		if real, err := filepath.EvalSymlinks(abs); err == nil {
			abs = real
		}
		c.paths[path] = abs
	}
	return abs
}

// baseFiles returns the source of matching files in dir at the merge base, by
// file name, if dir has changes. Otherwise it reports false.
func (c *Changed) baseFiles(dir string, match func(string) bool) (map[string][]byte, bool, error) {
	abs := c.abs(dir)
	if !c.dirs[abs] {
		return nil, false, nil
	}
	args := []string{"-C", c.root, "ls-tree", "-z", "--name-only", c.base}
	if rel, err := filepath.Rel(c.root, abs); err == nil && rel != "." {
		args = append(args, "--", filepath.ToSlash(rel)+"/")
	}
	out, err := git.Run(args...)
	if err != nil {
		return nil, false, err
	}
	srcs := map[string][]byte{}
	for _, name := range strings.Split(string(out), "\x00") {
		if name == "" || !match(name) {
			continue
		}
		src, err := git.Run("-C", c.root, "show", c.base+":"+name)
		if err != nil {
			return nil, false, err
		}
		srcs[path.Base(name)] = src
	}
	return srcs, true, nil
}
