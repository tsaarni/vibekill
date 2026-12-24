// Package decide asks a decision model questions about code that need its
// meaning, such as whether a comment only repeats the function below it.
package decide

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"

	"github.com/tsaarni/vibekill"
)

// Case is one question about one subject.
type Case struct {
	Question Question
	Subject
	// Score is the probability from the model, which Ask sets.
	Score float64
	// Tokens is the number of input tokens that the request took, which Ask sets.
	Tokens int
	// Refused is whether the model did not answer, so that there is no Score.
	Refused bool
}

// Hint reports whether the score is high enough for a hint.
func (c Case) Hint() bool {
	return !c.Refused && c.Score >= *c.Question.Cutoff
}

// parallel is the number of requests that Ask sends at the same time.
const parallel = 8

// Ask sets the score of each case to the answer of m, or Refused if m returns
// ErrRefused. If a request fails in another way, it cancels the others and
// returns the error, and the scores are incomplete.
func Ask(ctx context.Context, m Model, cases []Case) error {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	next := make(chan *Case)
	var wg sync.WaitGroup
	for range min(parallel, len(cases)) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for c := range next {
				a, err := m(ctx, c.Question, c.Text)
				c.Tokens = a.Tokens
				if errors.Is(err, ErrRefused) {
					c.Refused = true
					continue
				}
				if err != nil {
					// Only the first cancel sets the cause.
					cancel(fmt.Errorf("%s: %w", c.Pos, err))
					continue
				}
				c.Score = a.Probability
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
	return context.Cause(ctx)
}

// Cases returns what the questions ask about the files of langs under roots,
// sorted by position. With changed, a subject is included only if one of its
// lines was changed. The second result holds the errors of files that did not
// parse.
func Cases(roots []string, langs []vibekill.Language, questions []Question, changed *vibekill.Changed) ([]Case, []error, error) {
	var cases []Case
	collect := vibekill.Check{Name: "decide", Repo: true, Run: func(p *vibekill.Pass) {
		for _, f := range p.Files {
			for _, q := range questions {
				for _, s := range views[q.View].subjects(f) {
					if q.asksAbout(s) && (changed == nil || changed.Touches(s.Span)) {
						s.Text = f.Text(s.Span)
						cases = append(cases, Case{Question: q, Subject: s})
					}
				}
			}
		}
	}}
	r, err := vibekill.Run(roots, langs, []vibekill.Check{collect}, nil)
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
