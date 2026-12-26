// Package decision asks a decision model questions about code that need its
// meaning, such as whether a comment only repeats the function below it.
package decision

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

// Request holds the cases that are sent together. It has at least one, and all
// have the same Span and Text.
type Request []*Case

// Requests groups the cases about the same code, so that Ask sends the code only
// once. Code is the same if it has the same Span, also in different views. The
// requests point to the elements of cases and keep their order.
func Requests(cases []Case) []Request {
	var out []Request
	index := map[vibekill.Span]int{}
	for i := range cases {
		c := &cases[i]
		at, ok := index[c.Span]
		if !ok {
			at = len(out)
			index[c.Span] = at
			out = append(out, nil)
		}
		out[at] = append(out[at], c)
	}
	return out
}

// Usage is what a run of Ask took.
type Usage struct {
	// Tokens is the number of input tokens that the server counted.
	Tokens int
	// Cost is the price in US dollars, or nil if the server did not say it for
	// every request.
	Cost *float64
}

// parallel is the number of requests that Ask sends at the same time.
const parallel = 8

// Ask sends the requests with the function ask, and stores the answers in their cases.
// If the model refuses a request, the others are still sent. After any other
// failure it stops and returns an error, and some answers are missing.
func Ask(ctx context.Context, ask AskFunc, requests []Request) (Usage, error) {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	var usage Usage
	cost, costs := 0.0, 0
	next := make(chan Request)
	var mu sync.Mutex
	var wg sync.WaitGroup
	for range min(parallel, len(requests)) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for r := range next {
				var questions []Question
				for _, c := range r {
					questions = append(questions, c.Question)
				}
				a, err := ask(ctx, questions, r[0].Text)
				refused := errors.Is(err, ErrRefused)
				if err != nil && !refused {
					if errors.As(err, new(textError)) {
						err = fmt.Errorf("%s: %w", r[0].Pos, err)
					}
					// Only the first cancel sets the cause.
					cancel(err)
					continue
				}
				for i, c := range r {
					c.Refused = refused || a.Verdicts[i].Refused
					if !c.Refused {
						c.Score = math.Round(a.Verdicts[i].Probability*100) / 100
					}
				}
				mu.Lock()
				usage.Tokens += a.Tokens
				if a.Cost != nil {
					cost += *a.Cost
					costs++
				}
				mu.Unlock()
			}
		}()
	}
	for _, r := range requests {
		if ctx.Err() != nil {
			break
		}
		next <- r
	}
	close(next)
	wg.Wait()
	if costs > 0 && costs == len(requests) {
		usage.Cost = &cost
	}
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
