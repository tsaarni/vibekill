// This file defines the questions and loads the built-in ones.

package decide

import (
	_ "embed"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"
)

//go:embed questions.yaml
var builtin []byte

// defaultCutoff is the cutoff of a question that has none.
const defaultCutoff = 0.8

// Question is a statement about a piece of code. The model returns the
// probability that it is true.
type Question struct {
	// Name is printed with each hint, such as decide/unneeded-comment.
	Name string `yaml:"-"`
	// View is the name of the view that selects the code.
	View string `yaml:"view"`
	// Exported limits the view to exported functions, or to the others. nil
	// selects both.
	Exported *bool `yaml:"exported"`
	// Statement is true if the code has the problem.
	Statement string `yaml:"statement"`
	// TrueWhen and FalseWhen describe code for which Statement is true and
	// false. Both are optional.
	TrueWhen  string `yaml:"true-when"`
	FalseWhen string `yaml:"false-when"`
	// Cutoff is the lowest probability that gives a hint. Questions sets it
	// if it is nil.
	Cutoff *float64 `yaml:"cutoff"`
	// Message is the text of the hint.
	Message string `yaml:"message"`

	// off is whether the config file turns the question off.
	off bool
}

// UnmarshalYAML decodes the fields of a question, or the word off. It uses the
// decoder of the file, so that unknown fields are rejected.
func (q *Question) UnmarshalYAML(unmarshal func(any) error) error {
	var word string
	if unmarshal(&word) == nil {
		if word != "off" {
			return fmt.Errorf("question is %q: write its fields, or off", word)
		}
		q.off = true
		return nil
	}
	type fields Question
	return unmarshal((*fields)(q))
}

// Questions returns the built-in questions with those of project over them, by
// name. A question of project replaces the whole built-in one. It returns an
// error if a question of project is not valid.
func Questions(project map[string]Question) ([]Question, error) {
	all := map[string]Question{}
	if err := yaml.Unmarshal(builtin, &all); err != nil {
		return nil, err
	}
	for _, name := range slices.Sorted(maps.Keys(project)) {
		q := project[name]
		if _, ok := all[name]; q.off && !ok {
			return nil, fmt.Errorf("%s: there is no built-in question with this name to turn off", name)
		}
		all[name] = q
	}
	var out []Question
	for _, name := range slices.Sorted(maps.Keys(all)) {
		q := all[name]
		if q.off {
			continue
		}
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

func (q Question) validate() error {
	rule, ok := strings.CutPrefix(q.Name, "decide/")
	if !ok || rule == "" {
		return errors.New("the name of a question starts with decide/")
	}
	v, ok := views[q.View]
	switch {
	case !ok:
		return fmt.Errorf("unknown view %q: use %s", q.View, strings.Join(slices.Sorted(maps.Keys(views)), ", "))
	case q.Exported != nil && !v.byExport:
		return fmt.Errorf("the view %s does not support the field exported", q.View)
	case strings.TrimSpace(q.Statement) == "":
		return errors.New("a question needs a statement")
	case strings.TrimSpace(q.Message) == "":
		return errors.New("a question needs a message")
	case q.Cutoff != nil && !(*q.Cutoff >= 0 && *q.Cutoff <= 1):
		return fmt.Errorf("cutoff %v is not from 0 to 1", *q.Cutoff)
	}
	return nil
}

func (q Question) asksAbout(s Subject) bool {
	return q.Exported == nil || *q.Exported == s.Exported
}
