// Package git runs git for vibekill and its command.
package git

import (
	"bytes"
	"errors"
	"fmt"
	"os/exec"
	"strings"
)

// Run runs git with args in the current directory and returns its output. A
// failure includes what git wrote to stderr.
func Run(args ...string) ([]byte, error) {
	out, err := exec.Command("git", args...).Output()
	if ee := (*exec.ExitError)(nil); errors.As(err, &ee) {
		return nil, fmt.Errorf("git %s: %s", strings.Join(args, " "), bytes.TrimSpace(ee.Stderr))
	}
	return out, err
}

// Line runs a git command that prints one line, such as rev-parse HEAD, and
// returns the line without the newline at its end.
func Line(args ...string) (string, error) {
	out, err := Run(args...)
	return string(bytes.TrimSpace(out)), err
}
