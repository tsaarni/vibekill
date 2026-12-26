// This file defines the questions.

package decision

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/tsaarni/vibekill/internal/paths"
)

// defaultThreshold is the threshold of a question that has none.
const defaultThreshold = 0.8

// Question is a statement about a piece of code. The model returns the
// probability that it is true.
type Question struct {
	// Name is printed with each hint, such as decision/weak-test. It is empty for
	// a question that is asked once.
	Name string `yaml:"-"`
	// View is the name of the view that selects the code.
	View string `yaml:"view"`
	// Exported limits the view to exported functions, or to the others. nil
	// selects both.
	Exported *bool `yaml:"exported"`
	// Filter limits the question to the code in some files.
	paths.Filter `yaml:",inline"`
	// Statement is true if the code has the problem.
	Statement string `yaml:"statement"`
	// TrueWhen and FalseWhen describe code for which Statement is true and
	// false. Both are optional.
	TrueWhen  string `yaml:"true-when"`
	FalseWhen string `yaml:"false-when"`
	// Threshold is the lowest probability of a match. nil matches nothing.
	// Questions sets the default.
	Threshold *float64 `yaml:"threshold"`
	// Message is the text of the hint.
	Message string `yaml:"message"`
}

// Questions returns the questions of a file sorted by name, with the default
// threshold where they have none. It returns an error if one is not valid.
func Questions(file map[string]Question) ([]Question, error) {
	var out []Question
	for _, name := range slices.Sorted(maps.Keys(file)) {
		q := file[name]
		q.Name = name
		if err := q.validate(); err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		if q.Threshold == nil {
			threshold := defaultThreshold
			q.Threshold = &threshold
		}
		out = append(out, q)
	}
	return out, nil
}

// ValidateOnce checks a question that the user tries out from the command line,
// which has no name and no message. It returns an error if the statement is
// empty or the view does not exist.
func (q Question) ValidateOnce() error { return q.validateStatement() }

func (q Question) validate() error {
	rule, ok := strings.CutPrefix(q.Name, "decision/")
	if !ok || rule == "" {
		return errors.New("the name of a question starts with decision/")
	}
	if err := q.validateStatement(); err != nil {
		return err
	}
	switch {
	case q.Exported != nil && !views[q.View].byExport:
		return fmt.Errorf("the view %s does not support the field exported", q.View)
	case strings.TrimSpace(q.Message) == "":
		return errors.New("a question needs a message")
	case q.Threshold != nil && !(*q.Threshold >= 0 && *q.Threshold <= 1):
		return fmt.Errorf("threshold %v is not from 0 to 1", *q.Threshold)
	}
	return nil
}

func (q Question) validateStatement() error {
	if _, ok := views[q.View]; !ok {
		return fmt.Errorf("unknown view %q: use %s", q.View, strings.Join(slices.Sorted(maps.Keys(views)), ", "))
	}
	if strings.TrimSpace(q.Statement) == "" {
		return errors.New("a question needs a statement")
	}
	return nil
}

func (q Question) asksAbout(s Subject) bool {
	return q.Exported == nil || *q.Exported == s.Exported
}
