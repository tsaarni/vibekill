// Package decide asks a decision model questions about code that need its
// meaning, such as whether a comment only repeats the function below it.
package decide

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"sync"

	"github.com/tsaarni/vibekill"
)

// Case is one question about one subject.
type Case struct {
	Question Question
	Subject
	// Score is the probability from the model with two decimals, as it is
	// printed. Ask sets it.
	Score float64
	// Refused is whether the model did not answer, so that there is no Score.
	Refused bool
}

// Matches reports whether the score reaches the threshold of the question.
func (c Case) Matches() bool {
	return !c.Refused && c.Question.Threshold != nil && c.Score >= *c.Question.Threshold
}

// Usage is what a run of Ask took.
type Usage struct {
	// Refused is the number of requests that the model did not answer.
	Refused int
	// Tokens is the number of input tokens that the provider counted.
	Tokens int
}

// parallel is the number of requests that Ask sends at the same time.
const parallel = 8

// Ask sends each question with its code to the model m, and stores the answers
// in cases. If the model refuses a question, the others are still asked. After
// any other failure it stops and returns an error, and some answers are
// missing.
func Ask(ctx context.Context, m Model, cases []Case) (Usage, error) {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	var usage Usage
	next := make(chan *Case)
	var mu sync.Mutex
	var wg sync.WaitGroup
	for range min(parallel, len(cases)) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for c := range next {
				a, err := m(ctx, c.Question, c.Text)
				c.Refused = errors.Is(err, ErrRefused)
				if err != nil && !c.Refused {
					if errors.As(err, new(textError)) {
						err = fmt.Errorf("%s: %w", c.Pos, err)
					}
					// Only the first cancel sets the cause.
					cancel(err)
					continue
				}
				c.Score = math.Round(a.Probability*100) / 100
				mu.Lock()
				usage.Tokens += a.Tokens
				if c.Refused {
					usage.Refused++
				}
				mu.Unlock()
			}
		}()
	}
	for i := range cases {
		if ctx.Err() != nil {
			break
		}
		next <- &cases[i]
	}
	close(next)
	wg.Wait()
	return usage, context.Cause(ctx)
}

// Cases finds the code that the questions are about, and returns each question
// paired with each piece of code. inRepo returns the path of a file
// relative to the repository root, with slashes, for the paths of the questions.
// If changed is not nil, code without changed lines is left out. The second
// result holds the errors of files that could not be read as code.
func Cases(roots []string, langs []vibekill.Language, questions []Question, inRepo func(file string) string, changed *vibekill.Changed) ([]Case, []error, error) {
	var cases []Case
	var collect []vibekill.Check
	for _, q := range questions {
		view := views[q.View]
		collect = append(collect, vibekill.Check{Name: q.Name, Needs: view.reads, Repo: true, Run: func(p *vibekill.Pass) {
			for _, f := range p.Files {
				if !q.Selects(inRepo(f.Path)) {
					continue
				}
				for _, s := range view.subjects(f) {
					if q.asksAbout(s) && (changed == nil || changed.Touches(s.Span)) {
						s.Text = textOf(f, s)
						cases = append(cases, Case{Question: q, Subject: s})
					}
				}
			}
		}})
	}
	r, err := vibekill.Run(roots, langs, collect, nil)
	if err != nil {
		return nil, nil, err
	}
	slices.SortFunc(cases, func(a, b Case) int {
		return cmp.Or(
			cmp.Compare(a.Pos.File, b.Pos.File),
			cmp.Compare(a.Pos.Offset, b.Pos.Offset),
			cmp.Compare(a.Question.Name, b.Question.Name),
		)
	})
	return cases, r.Skipped, nil
}

func textOf(f *vibekill.File, s Subject) string {
	text := ""
	for _, heading := range s.Above {
		text += f.Text(heading) + "\n\n"
	}
	return text + f.Text(s.Span)
}
