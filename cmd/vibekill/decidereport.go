// This file asks the questions of the decide command and prints the results.

package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"slices"

	"go.yaml.in/yaml/v3"

	"github.com/tsaarni/vibekill"
	"github.com/tsaarni/vibekill/decide"
)

// ask gets the scores of the cases from m and prints the hints, or the code by
// score for a question of the command line. If a request fails, it prints
// nothing and returns an error. Code that the model refuses to answer about is
// only a warning on warnings, because every run would fail.
func ask(w, warnings io.Writer, m decide.Model, questions []decide.Question, cases []decide.Case, verbose bool) error {
	usage, err := decide.Ask(context.Background(), m, cases)
	if errors.Is(err, decide.ErrRateLimit) {
		return fmt.Errorf("%w; ask about less code with -diff, or try again later", err)
	}
	if err != nil {
		return err
	}
	for _, c := range cases {
		if c.Refused {
			fmt.Fprintf(warnings, "warning: %s: the model refused to answer about %s\n", c.Pos, subject(c))
		}
	}
	once := questions[0].Name == ""
	found, label := 0, "hints"
	if once {
		label = fmt.Sprintf("score %v or more", likely)
		found = printRanked(w, cases, verbose)
	} else {
		found = printHints(w, cases)
		if verbose {
			printScores(w, questions, cases)
		}
	}
	if found > 0 || verbose {
		fmt.Fprintln(w)
	}
	fmt.Fprintf(w, "model: %s\nrequests: %d\n", provider.ModelName, len(cases))
	if usage.Refused > 0 {
		fmt.Fprintf(w, "requests refused: %d\n", usage.Refused)
	}
	fmt.Fprintf(w, "%s: %d\ninput tokens: %d\ncost: %s\n", label, found, usage.Tokens, cost(usage.Tokens))
	if once {
		return printToKeep(w, questions[0])
	}
	return nil
}

func subject(c decide.Case) string {
	if c.Question.Name == "" {
		return c.Name
	}
	return fmt.Sprintf("%s (%s)", c.Name, c.Question.Name)
}

// cost formats the price of input tokens. The free tier costs nothing, but the
// provider does not say which tier a key is in.
func cost(tokens int) string {
	dollars := float64(tokens) * provider.Price / 1e6
	amount := fmt.Sprintf("$%.4f", dollars)
	if tokens > 0 && dollars < 0.0001 {
		amount = "under $0.0001"
	}
	return fmt.Sprintf("%s ($%.2f per 1M input tokens, paid tier)", amount, provider.Price)
}

func printHints(w io.Writer, cases []decide.Case) int {
	hints := 0
	for _, c := range cases {
		if c.Hint() {
			hints++
			printFinding(w, "hint", vibekill.Finding{Pos: c.Pos, Check: c.Question.Name, Msg: c.Question.Message})
		}
	}
	return hints
}

func printScores(w io.Writer, questions []decide.Question, cases []decide.Case) {
	for _, q := range questions {
		of := byScore(casesOf(q, cases))
		fmt.Fprintf(w, "\n%s: %d %s, cutoff %v\n", q.Name, len(of), plural(len(of), "place"), *q.Cutoff)
		for _, c := range of {
			fmt.Fprintf(w, "  %s  %s: %s\n", score(c), c.Pos, c.Name)
		}
	}
}

// likely is the score from which a question of the command line, which has no
// cutoff, lists the code.
const likely = 0.5

// printRanked prints the cases with a likely score, or all with verbose, by
// score. It returns the number of likely ones.
func printRanked(w io.Writer, cases []decide.Case, verbose bool) int {
	found := 0
	for _, c := range byScore(cases) {
		is := !c.Refused && c.Score >= likely
		if is {
			found++
		}
		if is || verbose {
			fmt.Fprintf(w, "%s  %s: %s\n", score(c), c.Pos, c.Name)
		}
	}
	return found
}

func byScore(cases []decide.Case) []decide.Case {
	return slices.SortedStableFunc(slices.Values(cases), func(a, b decide.Case) int {
		if a.Refused != b.Refused {
			if a.Refused {
				return 1
			}
			return -1
		}
		return cmp.Compare(b.Score, a.Score)
	})
}

func score(c decide.Case) string {
	if c.Refused {
		return "none"
	}
	return fmt.Sprintf("%.2f", c.Score)
}

func printToKeep(w io.Writer, q decide.Question) error {
	fmt.Fprint(w, "\nTo keep the question, add a name, a message and a cutoff:\n\n")
	enc := yaml.NewEncoder(w)
	enc.SetIndent(2)
	type fields struct{ View, Statement string }
	if err := enc.Encode(map[string]map[string]fields{"questions": {"decide/NAME": {q.View, q.Statement}}}); err != nil {
		return err
	}
	return enc.Close()
}

// printRequests prints how many places each question is about and what the
// requests would cost. With verbose, it also prints the questions and the code.
func printRequests(w io.Writer, questions []decide.Question, cases []decide.Case, verbose bool) {
	for _, q := range questions {
		n := len(casesOf(q, cases))
		fmt.Fprintf(w, "%s: %d %s\n", cmp.Or(q.Name, "question"), n, plural(n, "place"))
		if verbose {
			fmt.Fprintf(w, "statement: %s\n", q.Statement)
			if q.TrueWhen != "" {
				fmt.Fprintf(w, "true-when: %s\n", q.TrueWhen)
			}
			if q.FalseWhen != "" {
				fmt.Fprintf(w, "false-when: %s\n", q.FalseWhen)
			}
			fmt.Fprintln(w)
		}
	}
	if verbose {
		for _, c := range cases {
			fmt.Fprintf(w, "%s: %s\n%s\n\n", c.Pos, subject(c), c.Text)
		}
	} else {
		fmt.Fprintln(w)
	}
	tokens := provider.Estimate(cases)
	fmt.Fprintf(w, "model: %s\nrequests: %d (not sent)\ninput tokens: %d (estimate)\ncost: %s\n", provider.ModelName, len(cases), tokens, cost(tokens))
}

func casesOf(q decide.Question, cases []decide.Case) []decide.Case {
	var out []decide.Case
	for _, c := range cases {
		if c.Question.Name == q.Name {
			out = append(out, c)
		}
	}
	return out
}
