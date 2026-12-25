// This file asks the questions of the decide command and prints the results.

package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"path/filepath"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/tsaarni/vibekill"
	"github.com/tsaarni/vibekill/decide"
)

func ask(w, warnings io.Writer, m decide.Model, questions []decide.Question, cases []decide.Case, verbose bool) error {
	requests := decide.Requests(cases)
	usage, err := decide.Ask(context.Background(), m, requests)
	if errors.Is(err, decide.ErrRateLimit) {
		return fmt.Errorf("%w; ask about less code with -diff, or try again later", err)
	}
	if err != nil {
		return err
	}
	for _, r := range requests {
		if r[0].Refused {
			fmt.Fprintf(warnings, "warning: %s: the model refused to answer about %s\n", r[0].Pos, r[0].Name)
		}
	}
	once := questions[0].Name == ""
	found, label := 0, "hints"
	if once {
		label = fmt.Sprintf("score %v or more", *questions[0].Threshold)
		found = printRanked(w, cases, verbose)
		if table := byDirectory(cases); table != nil {
			fmt.Fprintln(w)
			printRows(w, table)
		}
	} else {
		found = printHints(w, cases)
		printQuestions(w, questions, cases, verbose)
	}
	if found > 0 || verbose {
		fmt.Fprintln(w)
	}
	fmt.Fprintf(w, "model: %s\nrequests: %d\n", provider.ModelName, len(requests))
	if usage.Refused > 0 {
		fmt.Fprintf(w, "requests refused: %d\n", usage.Refused)
	}
	fmt.Fprintf(w, "%s: %d\ninput tokens: %d\ncost: %s\n", label, found, usage.Tokens, cost(usage.Tokens))
	if once {
		return printToKeep(w, questions[0])
	}
	return nil
}

func cost(tokens int) string {
	dollars := float64(tokens) * provider.Price / 1e6
	amount := fmt.Sprintf("$%.4f", dollars)
	if tokens > 0 && dollars < 0.0001 {
		amount = "under $0.0001"
	}
	return fmt.Sprintf("%s ($%.2f per 1M input tokens, paid tier)", amount, provider.Price)
}

func printHints(w io.Writer, cases []decide.Case) int {
	var hints []decide.Case
	matches := map[vibekill.Span]int{}
	for _, c := range cases {
		if c.Matches() {
			hints = append(hints, c)
			matches[c.Span]++
		}
	}
	// The code that matches the most questions is the most interesting to read.
	slices.SortStableFunc(hints, func(a, b decide.Case) int {
		return cmp.Compare(matches[b.Span], matches[a.Span])
	})
	for _, c := range hints {
		printFinding(w, "hint", vibekill.Finding{Pos: c.Pos, Check: c.Question.Name, Msg: c.Question.Message})
	}
	return len(hints)
}

func printQuestions(w io.Writer, questions []decide.Question, cases []decide.Case, verbose bool) {
	for _, q := range questions {
		of := byScore(casesOf(q, cases))
		table := byDirectory(of)
		if table == nil && !verbose {
			continue
		}
		fmt.Fprintf(w, "\n%s: %d %s, threshold %v\n", q.Name, len(of), plural(len(of), "place"), *q.Threshold)
		if verbose {
			for _, c := range of {
				fmt.Fprintf(w, "  %s  %s: %s\n", score(c), c.Pos, c.Name)
			}
		}
		if table != nil {
			if verbose {
				fmt.Fprintln(w)
			}
			printRows(w, table)
		}
	}
}

func printRanked(w io.Writer, cases []decide.Case, verbose bool) int {
	found := 0
	for _, c := range byScore(cases) {
		if c.Matches() {
			found++
		}
		if c.Matches() || verbose {
			fmt.Fprintf(w, "%s  %s: %s\n", score(c), c.Pos, c.Name)
		}
	}
	return found
}

func byDirectory(cases []decide.Case) [][]string {
	// Without matches or with only one directory, the counts say nothing new.
	matches, total := map[string]int{}, map[string]int{}
	for _, c := range cases {
		dir := filepath.ToSlash(filepath.Dir(c.Pos.File))
		total[dir]++
		if c.Matches() {
			matches[dir]++
		}
	}
	if len(total) < 2 || len(matches) == 0 {
		return nil
	}
	rows := [][]string{{"directory", "matches", "total"}}
	for _, dir := range slices.Sorted(maps.Keys(total)) {
		rows = append(rows, []string{dir, fmt.Sprint(matches[dir]), fmt.Sprint(total[dir])})
	}
	return rows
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
	fmt.Fprint(w, "\nTo keep the question, add a name, a message and a threshold:\n\n")
	enc := yaml.NewEncoder(w)
	enc.SetIndent(2)
	type fields struct {
		View, Statement string
		TrueWhen        string `yaml:"true-when,omitempty"`
		FalseWhen       string `yaml:"false-when,omitempty"`
	}
	if err := enc.Encode(map[string]map[string]fields{"questions": {"decide/NAME": {q.View, q.Statement, q.TrueWhen, q.FalseWhen}}}); err != nil {
		return err
	}
	return enc.Close()
}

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
	requests := decide.Requests(cases)
	if verbose {
		for _, r := range requests {
			about := r[0].Name
			if r[0].Question.Name != "" {
				var names []string
				for _, c := range r {
					names = append(names, c.Question.Name)
				}
				about += " (" + strings.Join(names, ", ") + ")"
			}
			fmt.Fprintf(w, "%s: %s\n%s\n\n", r[0].Pos, about, r[0].Text)
		}
	} else {
		fmt.Fprintln(w)
	}
	tokens := provider.Estimate(requests)
	fmt.Fprintf(w, "model: %s\nrequests: %d (not sent)\ninput tokens: %d (estimate)\ncost: %s\n", provider.ModelName, len(requests), tokens, cost(tokens))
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
