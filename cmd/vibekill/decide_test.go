package main

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/tsaarni/vibekill"
	"github.com/tsaarni/vibekill/decide"
)

// TestAsk checks what decide prints for the scores of a model.
func TestAsk(t *testing.T) {
	questions, err := decide.Questions(nil)
	if err != nil {
		t.Fatal(err)
	}
	q := questions[0]
	cutoff := 0.7
	q.Name, q.Message, q.Cutoff = "decide/own", "fix it", &cutoff
	questions = []decide.Question{q}
	scores := map[string]float64{"below": 0.69, "at": 0.7, "above": 0.9}
	newCases := func() []decide.Case {
		var cases []decide.Case
		for i, name := range []string{"below", "at", "above"} {
			at := vibekill.Pos{File: "a.go", Line: i + 1, Column: 1}
			cases = append(cases, decide.Case{Question: q, Subject: decide.Subject{Pos: at, Name: name, Text: name}})
		}
		return cases
	}
	model := func(_ context.Context, _ decide.Question, text string) (decide.Answer, error) {
		return decide.Answer{Probability: scores[text], Tokens: 400}, nil
	}
	fails := func(err error) decide.Model {
		return func(_ context.Context, _ decide.Question, text string) (decide.Answer, error) {
			if text == "at" {
				return decide.Answer{}, err
			}
			return decide.Answer{Probability: 1}, nil
		}
	}
	const hints = "a.go:2:1: hint: fix it (decide/own)\na.go:3:1: hint: fix it (decide/own)\n"
	const total = "\nmodel: gemini-decision-2\nrequests: 3\nhints: 2\ninput tokens: 1200\ncost: $0.0001 ($0.10 per 1M input tokens, paid tier)\n"
	tests := []struct {
		name    string
		model   decide.Model
		cases   []decide.Case
		verbose bool
		want    string
		err     string
	}{
		{"hints", model, newCases(), false, hints + total, ""},
		{"scores", model, newCases(), true, hints + `
decide/own: 3 requests, cutoff 0.7
  0.90  a.go:3:1: above
  0.70  a.go:2:1: at
  0.69  a.go:1:1: below
` + total, ""},
		{"no hint", model, newCases()[:1], false, "model: gemini-decision-2\nrequests: 1\nhints: 0\ninput tokens: 400\ncost: $0.0000 ($0.10 per 1M input tokens, paid tier)\n", ""},
		{"nothing selected", model, nil, false, "model: gemini-decision-2\nrequests: 0\nhints: 0\ninput tokens: 0\ncost: $0.0000 ($0.10 per 1M input tokens, paid tier)\n", ""},
		{"refused", fails(decide.ErrRefused), newCases()[:2], true, `a.go:1:1: hint: fix it (decide/own)

decide/own: 2 requests, cutoff 0.7
  1.00  a.go:1:1: below
  none  a.go:2:1: at

model: gemini-decision-2
requests: 2
refused: 1
hints: 1
input tokens: 0
cost: $0.0000 ($0.10 per 1M input tokens, paid tier)
`, ""},
		{"failure", fails(errors.New("broken")), newCases(), true, "", "a.go:2:1: broken"},
		{"rate limit", fails(decide.ErrRateLimit), newCases(), false, "", "ask about less code with -diff"},
	}
	for _, tt := range tests {
		var out, warnings bytes.Buffer
		err := ask(&out, &warnings, tt.model, questions, tt.cases, tt.verbose)
		if out.String() != tt.want {
			t.Errorf("%s: printed\n%s\nwant\n%s", tt.name, out.String(), tt.want)
		}
		want := ""
		if tt.name == "refused" {
			want = "warning: a.go:2:1: the model refused to answer about at (decide/own)\n"
		}
		if warnings.String() != want {
			t.Errorf("%s: warned %q, want %q", tt.name, warnings.String(), want)
		}
		if (err != nil) != (tt.err != "") || err != nil && !strings.Contains(err.Error(), tt.err) {
			t.Errorf("%s: got error %v, want %q", tt.name, err, tt.err)
		}
	}
}

// TestPrintRequests checks that the code is printed only with -v.
func TestPrintRequests(t *testing.T) {
	q := decide.Question{Name: "decide/own", Statement: "S", FalseWhen: "F"}
	at := vibekill.Pos{File: "a.go", Line: 1, Column: 1}
	cases := []decide.Case{{Question: q, Subject: decide.Subject{Pos: at, Name: "f", Text: "func f() {}"}}}
	const total = "\nmodel: gemini-decision-2\nrequests: 1 (not sent)\ninput tokens: 44 (estimate)\ncost: $0.0000 ($0.10 per 1M input tokens, paid tier)\n"
	for verbose, want := range map[bool]string{
		false: "decide/own: 1 request\n" + total,
		true:  "decide/own: 1 request\nstatement: S\nfalse-when: F\n\na.go:1:1: f\nfunc f() {}\n" + total,
	} {
		var out bytes.Buffer
		printRequests(&out, []decide.Question{q}, cases, verbose)
		if out.String() != want {
			t.Errorf("verbose %v: printed\n%s\nwant\n%s", verbose, out.String(), want)
		}
	}
}
