package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/tsaarni/vibekill"
	"github.com/tsaarni/vibekill/decision"
)

// newCase returns the case of q about the code text at line n of a.go.
func newCase(q decision.Question, n int, text string) decision.Case {
	at := vibekill.Pos{File: "a.go", Line: n, Column: 1}
	return decision.Case{Question: q, Subject: decision.Subject{Pos: at, Span: vibekill.Span{Start: at}, Name: text, Text: text}}
}

var testPrice = 0.10

var testModel = decision.Model{Name: "test", URL: "https://example.com/decisions", ID: "test-1", API: "gemini", Price: &testPrice}

// TestAsk checks what decide prints for the scores of a model.
func TestAsk(t *testing.T) {
	threshold := 0.7
	own := decision.Question{Name: "decision/own", Message: "fix it", Threshold: &threshold}
	other := decision.Question{Name: "decision/other", Message: "look", Threshold: &threshold}
	part := decision.Question{Name: "decision/part", Message: "look", Threshold: &threshold}
	strictThreshold := 0.8
	strict := decision.Question{Name: "decision/strict", Message: "look", Threshold: &strictThreshold}
	certainThreshold := 1.0
	certain := decision.Question{Name: "decision/certain", Message: "stop", Threshold: &certainThreshold}
	adHoc := func(flags once) decision.Question {
		src := source{sel: &selection{}, once: flags}
		questions, err := src.questions(nil)
		if err != nil {
			t.Fatal(err)
		}
		return questions[0]
	}
	plain := adHoc(once{view: "function", statement: "It is: bad"})
	about := func(q decision.Question) []decision.Case {
		return []decision.Case{newCase(q, 1, "low"), newCase(q, 2, "at"), newCase(q, 3, "high")}
	}
	inDirs := func(q decision.Question) []decision.Case {
		cases := about(q)
		for i, file := range []string{"web/a.go", "web/cart/a.go", "log/a.go"} {
			cases[i].Pos.File, cases[i].Span.Start.File = file, file
		}
		return cases
	}
	described := adHoc(once{view: "function", statement: "S", falseWhen: "F"})
	scores := map[string]float64{"low": 0.3, "at": 0.696, "high": 0.9}
	model := func(_ context.Context, questions []decision.Question, text string) (decision.Answer, error) {
		a := decision.Answer{Tokens: 400}
		for _, q := range questions {
			p := scores[text]
			if q.Name == "decision/other" {
				p = 1 - p
			}
			a.Verdicts = append(a.Verdicts, decision.Verdict{Probability: p, Refused: text == "at" && q.Name == "decision/part"})
		}
		return a, nil
	}
	fails := func(err error) decision.AskFunc {
		return func(ctx context.Context, questions []decision.Question, text string) (decision.Answer, error) {
			if text == "at" {
				return decision.Answer{Tokens: 100}, err
			}
			return model(ctx, questions, text)
		}
	}
	const price = " ($0.100 per 1M input tokens)\n"
	const hints = "a.go:2:1: hint: fix it (decision/own)\na.go:3:1: hint: fix it (decision/own)\n"
	const total = "\nmodel: test (test-1 at example.com)\nrequests: 3\nhints: 2\ninput tokens: 1200\ncost: $0.0001" + price
	const keep = "\nTo keep the question, add a name, a message and a threshold:\n\nquestions:\n  decision/NAME:\n    view: function\n    statement: 'It is: bad'\n"
	tests := []struct {
		name      string
		model     decision.AskFunc
		questions []decision.Question
		cases     []decision.Case
		verbose   bool
		want      string
		warning   string
		err       string
	}{
		{"hints", model, []decision.Question{own}, about(own), false, hints + total, "", ""},
		{"scores", model, []decision.Question{own}, about(own), true, hints + `
decision/own: 3 places, threshold 0.7
  0.90  a.go:3:1: high
  0.70  a.go:2:1: at
  0.30  a.go:1:1: low
` + total, "", ""},
		{"scores in several directories", model, []decision.Question{strict}, inDirs(strict), true, `log/a.go:3:1: hint: look (decision/strict)

decision/strict: 3 places, threshold 0.8
  0.90  log/a.go:3:1: high
  0.70  web/cart/a.go:2:1: at
  0.30  web/a.go:1:1: low

directory  matches  total
log              1      1
web              0      1
web/cart         0      1

model: test (test-1 at example.com)
requests: 3
hints: 1
input tokens: 1200
cost: $0.0001` + price, "", ""},
		{"hints in several directories", model, []decision.Question{certain, own, strict}, slices.Concat(inDirs(certain), inDirs(own), inDirs(strict)), false, `log/a.go:3:1: hint: fix it (decision/own)
log/a.go:3:1: hint: look (decision/strict)
web/cart/a.go:2:1: hint: fix it (decision/own)

decision/own: 3 places, threshold 0.7
directory  matches  total
log              1      1
web              0      1
web/cart         1      1

decision/strict: 3 places, threshold 0.8
directory  matches  total
log              1      1
web              0      1
web/cart         0      1

model: test (test-1 at example.com)
requests: 3
hints: 3
input tokens: 1200
cost: $0.0001` + price, "", ""},
		{"two questions", model, []decision.Question{other, own}, []decision.Case{newCase(own, 1, "low"), newCase(other, 1, "low")}, false,
			"a.go:1:1: hint: look (decision/other)\n\nmodel: test (test-1 at example.com)\nrequests: 1\nhints: 1\ninput tokens: 400\ncost: under $0.0001" + price, "", ""},
		{"nothing selected", model, []decision.Question{own}, nil, false, "model: test (test-1 at example.com)\nrequests: 0\nhints: 0\ninput tokens: 0\ncost: $0.0000" + price, "", ""},
		{"once", model, []decision.Question{plain}, about(plain), false,
			"0.90  a.go:3:1: high\n0.70  a.go:2:1: at\n\nmodel: test (test-1 at example.com)\nrequests: 3\nscore 0.5 or more: 2\ninput tokens: 1200\ncost: $0.0001" + price + keep, "", ""},
		{"once in several directories", model, []decision.Question{described}, inDirs(described), false, `0.90  log/a.go:3:1: high
0.70  web/cart/a.go:2:1: at

directory  matches  total
log              1      1
web              0      1
web/cart         1      1

model: test (test-1 at example.com)
requests: 3
score 0.5 or more: 2
input tokens: 1200
cost: $0.0001` + price + `
To keep the question, add a name, a message and a threshold:

questions:
  decision/NAME:
    view: function
    statement: S
    false-when: F
`, "", ""},
		{"refused", fails(decision.ErrRefused), []decision.Question{other, own}, append(about(own), newCase(other, 2, "at")), true, `a.go:3:1: hint: fix it (decision/own)

decision/other: 1 place, threshold 0.7
  none  a.go:2:1: at

decision/own: 3 places, threshold 0.7
  0.90  a.go:3:1: high
  0.30  a.go:1:1: low
  none  a.go:2:1: at

model: test (test-1 at example.com)
requests: 3
answers refused: 2
hints: 1
input tokens: 900
cost: under $0.0001` + price,
			"warning: a.go:2:1: the model refused to answer about at\n", ""},
		{"one question refused", model, []decision.Question{own, part}, []decision.Case{newCase(own, 3, "high"), newCase(own, 2, "at"), newCase(part, 2, "at")}, false,
			"a.go:3:1: hint: fix it (decision/own)\na.go:2:1: hint: fix it (decision/own)\n\nmodel: test (test-1 at example.com)\nrequests: 2\nanswers refused: 1\nhints: 2\ninput tokens: 800\ncost: under $0.0001" + price,
			"warning: a.go:2:1: the model refused to answer decision/part about at\n", ""},
		{"failure", fails(errors.New("broken")), []decision.Question{own}, about(own), true, "", "", "broken"},
		{"rate limit", fails(decision.ErrRateLimit), []decision.Question{own}, about(own), false, "", "", "ask about less code with -diff"},
	}
	for _, tt := range tests {
		var out, warnings bytes.Buffer
		err := ask(&out, &warnings, testModel, tt.model, tt.questions, tt.cases, tt.verbose)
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
	a, b := decision.Question{Name: "decision/a", Statement: "S", FalseWhen: "F"}, decision.Question{Name: "decision/b", Statement: "T"}
	cases := []decision.Case{newCase(a, 1, "f()"), newCase(b, 1, "f()")}
	const total = "\nmodel: test (test-1 at example.com)\nrequests: 1 (not sent)\ninput tokens: 42 (estimate)\ncost: under $0.0001 ($0.100 per 1M input tokens)\n"
	for verbose, want := range map[bool]string{
		false: "decision/a: 1 place\ndecision/b: 1 place\n" + total,
		true:  "decision/a: 1 place\nstatement: S\nfalse-when: F\n\ndecision/b: 1 place\nstatement: T\n\na.go:1:1: f() (decision/a, decision/b)\nf()\n" + total,
	} {
		var out bytes.Buffer
		printRequests(&out, testModel, []decision.Question{a, b}, cases, verbose)
		if out.String() != want {
			t.Errorf("verbose %v: printed\n%s\nwant\n%s", verbose, out.String(), want)
		}
	}
}

// TestCost checks where the cost comes from.
func TestCost(t *testing.T) {
	price, reported := 0.042, 0.5
	for _, tt := range []struct {
		price, reported *float64
		want            string
	}{
		{&price, nil, "$0.0420 ($0.042 per 1M input tokens)"},
		{&price, &reported, "$0.5000 (reported by example.com)"},
		{nil, nil, "unknown, because the model has no price in the config"},
	} {
		model := decision.Model{URL: "https://example.com/x", Price: tt.price}
		if got := cost(model, decision.Usage{Tokens: 1e6, Cost: tt.reported}); got != tt.want {
			t.Errorf("got %q, want %q", got, tt.want)
		}
	}
}

// TestChosenModel checks that -model wins over the files of -config, these over
// the file of the project, and this one over the built-in config.
func TestChosenModel(t *testing.T) {
	project := t.TempDir()
	write := func(name, text string) string {
		path := filepath.Join(project, name)
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		return path
	}
	write(".vibekill.yaml", "default-model: jev\nmodels:\n  jev: {url: 'https://project.example/x', id: own}\n")
	other, none := write("other.yaml", "default-model: other\nmodels:\n  other: {url: 'http://localhost:1/x', id: o}\n"), write("none.yaml", "")
	for _, tt := range []struct {
		name string
		root string
		src  source
		want string
	}{
		{"built in", t.TempDir(), source{}, "gemini (gemini-decision-2 at generativelanguage.googleapis.com)"},
		{"project", project, source{}, "jev (own at project.example)"},
		{"-config without a model", project, source{config: files{none}}, "jev (own at project.example)"},
		{"-config with a model", project, source{config: files{other, none}}, "other (o at localhost:1)"},
		{"-model", project, source{config: files{other}, model: "openrouter-jev"}, "openrouter-jev (typesafe/jev-1.16 at openrouter.ai)"},
	} {
		cfg, err := load(tt.src.config, tt.root)
		if err != nil {
			t.Fatal(err)
		}
		got, err := tt.src.chosenModel(cfg)
		if err != nil || got.String() != tt.want {
			t.Errorf("%s: got %s, %v, want %s", tt.name, got, err, tt.want)
		}
		if tt.name == "project" && got.Price != nil {
			t.Errorf("the replaced model has the price %v of the built-in one", *got.Price)
		}
	}
}
