package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/tsaarni/vibekill"
)

// seenHints holds the hints that earlier runs with -diff showed, so that an
// agent sees each hint once. It is kept in the git directory, per worktree.
type seenHints struct {
	path string
	keys map[string]bool
}

func loadSeen() (*seenHints, error) {
	out, err := exec.Command("git", "rev-parse", "--git-path", "vibekill-seen").Output()
	if err != nil {
		return nil, fmt.Errorf("git rev-parse --git-path: %w", err)
	}
	return readSeen(strings.TrimSpace(string(out)))
}

func readSeen(path string) (*seenHints, error) {
	s := &seenHints{path: path, keys: map[string]bool{}}
	data, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	for _, k := range strings.Split(string(data), "\n") {
		if k != "" {
			s.keys[k] = true
		}
	}
	return s, nil
}

var numbers = regexp.MustCompile(`[0-9]+`)

func (s *seenHints) update(hints []vibekill.Finding, inRun func(check, file string) bool) ([]vibekill.Finding, error) {
	var fresh []vibekill.Finding
	var b strings.Builder
	n := map[string]int{}
	for _, f := range hints {
		file, _ := filepath.Abs(f.Pos.File)
		k := strings.Join([]string{f.Check, file, f.Decl, numbers.ReplaceAllString(f.Msg, "N")}, "\t")
		n[k]++
		k += "\t" + strconv.Itoa(n[k])
		if !s.keys[k] {
			fresh = append(fresh, f)
		}
		b.WriteString(k)
		b.WriteByte('\n')
	}
	for k := range s.keys {
		if check, rest, _ := strings.Cut(k, "\t"); !inRun(check, strings.Split(rest, "\t")[0]) {
			b.WriteString(k)
			b.WriteByte('\n')
		}
	}
	tmp := s.path + ".tmp" + strconv.Itoa(os.Getpid())
	if err := os.WriteFile(tmp, []byte(b.String()), 0o644); err != nil {
		return fresh, err
	}
	return fresh, os.Rename(tmp, s.path)
}
