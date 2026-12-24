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

// Hint reports whether the score is high enough for a hint.
func (c Case) Hint() bool {
	return !c.Refused && c.Question.Cutoff != nil && c.Score >= *c.Question.Cutoff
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

// Ask sends a request to m for each case. It sets the score of the case, or Refused if m returns
// ErrRefused. If a request fails in another way, it cancels the others and
// returns the error, and the scores are incomplete.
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
