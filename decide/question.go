// This file defines the questions.

package decide

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/tsaarni/vibekill/internal/dirs"
)

// defaultCutoff is the cutoff of a question that has none.
const defaultCutoff = 0.8

// Question is a statement about a piece of code. The model returns the
// probability that it is true.
type Question struct {
	// Name is printed with each hint, such as decide/weak-test. It is empty for
	// a question that is asked once.
	Name string `yaml:"-"`
	// View is the name of the view that selects the code.
	View string `yaml:"view"`
	// Exported limits the view to exported functions, or to the others. nil
	// selects both.
	Exported *bool `yaml:"exported"`
	// Paths limits the question to the code in these directories. Empty selects
	// all directories.
	Paths dirs.Patterns `yaml:"paths"`
	// SkipPaths leaves out the code in these directories, also if Paths selects
	// it.
	SkipPaths dirs.Patterns `yaml:"skip-paths"`
	// Statement is true if the code has the problem.
	Statement string `yaml:"statement"`
	// TrueWhen and FalseWhen describe code for which Statement is true and
	// false. Both are optional.
	TrueWhen  string `yaml:"true-when"`
	FalseWhen string `yaml:"false-when"`
	// Cutoff is the lowest probability that gives a hint. nil gives no hints.
	// Questions sets the default.
	Cutoff *float64 `yaml:"cutoff"`
	// Message is the text of the hint.
	Message string `yaml:"message"`
}

// Questions returns the questions of a file sorted by name, with the default
// cutoff where they have none. It returns an error if one is not valid.
func Questions(file map[string]Question) ([]Question, error) {
	var out []Question
	for _, name := range slices.Sorted(maps.Keys(file)) {
		q := file[name]
		q.Name = name
		if err := q.validate(); err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		if q.Cutoff == nil {
			cutoff := defaultCutoff
			q.Cutoff = &cutoff
		}
		out = append(out, q)
	}
	return out, nil
}

// Once returns a question that the user tries out from the command line,
// without saving it in the config file. It returns an error if the statement
// is empty or the kind of code to ask about, given by view, does not exist.
func Once(view, statement string) (Question, error) {
	q := Question{View: view, Statement: statement}
	return q, q.validateStatement()
}

func (q Question) validate() error {
	rule, ok := strings.CutPrefix(q.Name, "decide/")
	if !ok || rule == "" {
		return errors.New("the name of a question starts with decide/")
	}
	if err := q.validateStatement(); err != nil {
		return err
	}
	switch {
	case q.Exported != nil && !views[q.View].byExport:
		return fmt.Errorf("the view %s does not support the field exported", q.View)
	case strings.TrimSpace(q.Message) == "":
		return errors.New("a question needs a message")
	case q.Cutoff != nil && !(*q.Cutoff >= 0 && *q.Cutoff <= 1):
		return fmt.Errorf("cutoff %v is not from 0 to 1", *q.Cutoff)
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

func (q Question) asksIn(dir string) bool {
	return (len(q.Paths) == 0 || q.Paths.Match(dir)) && !q.SkipPaths.Match(dir)
}

func (q Question) asksAbout(s Subject) bool {
	return q.Exported == nil || *q.Exported == s.Exported
}
