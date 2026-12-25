package main

import (
	"bytes"
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/tsaarni/vibekill"
	"github.com/tsaarni/vibekill/decide"
)

// newCase returns the case of q about the code text at line n of a.go.
func newCase(q decide.Question, n int, text string) decide.Case {
	at := vibekill.Pos{File: "a.go", Line: n, Column: 1}
	return decide.Case{Question: q, Subject: decide.Subject{Pos: at, Span: vibekill.Span{Start: at}, Name: text, Text: text}}
}

// TestAsk checks what decide prints for the scores of a model.
func TestAsk(t *testing.T) {
	threshold := 0.7
	own := decide.Question{Name: "decide/own", Message: "fix it", Threshold: &threshold}
	other := decide.Question{Name: "decide/other", Message: "look", Threshold: &threshold}
	strictThreshold := 0.8
	strict := decide.Question{Name: "decide/strict", Message: "look", Threshold: &strictThreshold}
	certainThreshold := 1.0
	certain := decide.Question{Name: "decide/certain", Message: "stop", Threshold: &certainThreshold}
	adHoc := func(flags once) decide.Question {
		src := source{sel: &selection{}, once: flags}
		questions, err := src.questions("")
		if err != nil {
			t.Fatal(err)
		}
		return questions[0]
	}
	plain := adHoc(once{view: "function", statement: "It is: bad"})
	about := func(q decide.Question) []decide.Case {
		return []decide.Case{newCase(q, 1, "low"), newCase(q, 2, "at"), newCase(q, 3, "high")}
	}
	inDirs := func(q decide.Question) []decide.Case {
		cases := about(q)
		for i, file := range []string{"web/a.go", "web/cart/a.go", "log/a.go"} {
			cases[i].Pos.File, cases[i].Span.Start.File = file, file
		}
		return cases
	}
	described := adHoc(once{view: "function", statement: "S", falseWhen: "F"})
	scores := map[string]float64{"low": 0.3, "at": 0.696, "high": 0.9}
	model := func(_ context.Context, questions []decide.Question, text string) (decide.Answer, error) {
		a := decide.Answer{Tokens: 400}
		for _, q := range questions {
			p := scores[text]
			if q.Name == "decide/other" {
				p = 1 - p
			}
			a.Probabilities = append(a.Probabilities, p)
		}
		return a, nil
	}
	fails := func(err error) decide.Model {
		return func(ctx context.Context, questions []decide.Question, text string) (decide.Answer, error) {
			if text == "at" {
				return decide.Answer{Tokens: 100}, err
			}
			return model(ctx, questions, text)
		}
	}
	const price = " ($0.10 per 1M input tokens, paid tier)\n"
	const hints = "a.go:2:1: hint: fix it (decide/own)\na.go:3:1: hint: fix it (decide/own)\n"
	const total = "\nmodel: gemini-decision-2\nrequests: 3\nhints: 2\ninput tokens: 1200\ncost: $0.0001" + price
	const keep = "\nTo keep the question, add a name, a message and a threshold:\n\nquestions:\n  decide/NAME:\n    view: function\n    statement: 'It is: bad'\n"
	tests := []struct {
		name      string
		model     decide.Model
		questions []decide.Question
		cases     []decide.Case
		verbose   bool
		want      string
		warning   string
		err       string
	}{
		{"hints", model, []decide.Question{own}, about(own), false, hints + total, "", ""},
		{"scores", model, []decide.Question{own}, about(own), true, hints + `
decide/own: 3 places, threshold 0.7
  0.90  a.go:3:1: high
  0.70  a.go:2:1: at
  0.30  a.go:1:1: low
` + total, "", ""},
		{"scores in several directories", model, []decide.Question{strict}, inDirs(strict), true, `log/a.go:3:1: hint: look (decide/strict)

decide/strict: 3 places, threshold 0.8
  0.90  log/a.go:3:1: high
  0.70  web/cart/a.go:2:1: at
  0.30  web/a.go:1:1: low

directory  matches  total
log              1      1
web              0      1
web/cart         0      1

model: gemini-decision-2
requests: 3
hints: 1
input tokens: 1200
cost: $0.0001` + price, "", ""},
		{"hints in several directories", model, []decide.Question{certain, own, strict}, slices.Concat(inDirs(certain), inDirs(own), inDirs(strict)), false, `log/a.go:3:1: hint: fix it (decide/own)
log/a.go:3:1: hint: look (decide/strict)
web/cart/a.go:2:1: hint: fix it (decide/own)

decide/own: 3 places, threshold 0.7
directory  matches  total
log              1      1
web              0      1
web/cart         1      1

decide/strict: 3 places, threshold 0.8
directory  matches  total
log              1      1
web              0      1
web/cart         0      1

model: gemini-decision-2
requests: 3
hints: 3
input tokens: 1200
cost: $0.0001` + price, "", ""},
		{"two questions", model, []decide.Question{other, own}, []decide.Case{newCase(own, 1, "low"), newCase(other, 1, "low")}, false,
			"a.go:1:1: hint: look (decide/other)\n\nmodel: gemini-decision-2\nrequests: 1\nhints: 1\ninput tokens: 400\ncost: under $0.0001" + price, "", ""},
		{"nothing selected", model, []decide.Question{own}, nil, false, "model: gemini-decision-2\nrequests: 0\nhints: 0\ninput tokens: 0\ncost: $0.0000" + price, "", ""},
		{"once", model, []decide.Question{plain}, about(plain), false,
			"0.90  a.go:3:1: high\n0.70  a.go:2:1: at\n\nmodel: gemini-decision-2\nrequests: 3\nscore 0.5 or more: 2\ninput tokens: 1200\ncost: $0.0001" + price + keep, "", ""},
		{"once in several directories", model, []decide.Question{described}, inDirs(described), false, `0.90  log/a.go:3:1: high
0.70  web/cart/a.go:2:1: at

directory  matches  total
log              1      1
web              0      1
web/cart         1      1

model: gemini-decision-2
requests: 3
score 0.5 or more: 2
input tokens: 1200
cost: $0.0001` + price + `
To keep the question, add a name, a message and a threshold:

questions:
  decide/NAME:
    view: function
    statement: S
    false-when: F
`, "", ""},
		{"refused", fails(decide.ErrRefused), []decide.Question{other, own}, append(about(own), newCase(other, 2, "at")), true, `a.go:3:1: hint: fix it (decide/own)

decide/other: 1 place, threshold 0.7
  none  a.go:2:1: at

decide/own: 3 places, threshold 0.7
  0.90  a.go:3:1: high
  0.30  a.go:1:1: low
  none  a.go:2:1: at

model: gemini-decision-2
requests: 3
requests refused: 1
hints: 1
input tokens: 900
cost: under $0.0001` + price,
			"warning: a.go:2:1: the model refused to answer about at\n", ""},
		{"failure", fails(errors.New("broken")), []decide.Question{own}, about(own), true, "", "", "broken"},
		{"rate limit", fails(decide.ErrRateLimit), []decide.Question{own}, about(own), false, "", "", "ask about less code with -diff"},
	}
	for _, tt := range tests {
		var out, warnings bytes.Buffer
		err := ask(&out, &warnings, tt.model, tt.questions, tt.cases, tt.verbose)
		if out.String() != tt.want {
			t.Errorf("%s: printed\n%s\nwant\n%s", tt.name, out.String(), tt.want)
		}
		if warnings.String() != tt.warning {
			t.Errorf("%s: warned %q, want %q", tt.name, warnings.String(), tt.warning)
		}
		if (err != nil) != (tt.err != "") || err != nil && !strings.Contains(err.Error(), tt.err) {
			t.Errorf("%s: got error %v, want %q", tt.name, err, tt.err)
		}
	}
}

// TestPrintRequests checks that the code is printed only with -v, and once
// for all questions about it.
func TestPrintRequests(t *testing.T) {
	a, b := decide.Question{Name: "decide/a", Statement: "S", FalseWhen: "F"}, decide.Question{Name: "decide/b", Statement: "T"}
	cases := []decide.Case{newCase(a, 1, "f()"), newCase(b, 1, "f()")}
	const total = "\nmodel: gemini-decision-2\nrequests: 1 (not sent)\ninput tokens: 42 (estimate)\ncost: under $0.0001 ($0.10 per 1M input tokens, paid tier)\n"
	for verbose, want := range map[bool]string{
		false: "decide/a: 1 place\ndecide/b: 1 place\n" + total,
		true:  "decide/a: 1 place\nstatement: S\nfalse-when: F\n\ndecide/b: 1 place\nstatement: T\n\na.go:1:1: f() (decide/a, decide/b)\nf()\n" + total,
	} {
		var out bytes.Buffer
		printRequests(&out, []decide.Question{a, b}, cases, verbose)
		if out.String() != want {
			t.Errorf("verbose %v: printed\n%s\nwant\n%s", verbose, out.String(), want)
		}
	}
}
