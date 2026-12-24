// This file defines the decide command and prints its hints.

package main

import (
	"cmp"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"

	"github.com/tsaarni/vibekill"
	"github.com/tsaarni/vibekill/decide"
)

// provider is the provider of the model that decide asks.
var provider = decide.Gemini

func runDecide(fs *flag.FlagSet, args []string) (bool, error) {
	var diff diffFlag
	fs.Var(&diff, "diff", "ask only about code with lines changed since HEAD, also if there is a mark; -diff=REV asks about the changes since the merge base of REV and HEAD, such as -diff=main for the branch")
	sel := selectionFlags(fs, "questions")
	verbose := fs.Bool("v", false, "also list all code that was asked about, by score; with -dry-run, print the questions and the code")
	dryRun := fs.Bool("dry-run", false, "print the number of requests and about what they cost, without sending them; this needs no API key")
	langs, configPath := langFlag(fs), configFlag(fs)
	dirs, err := parse(fs, args)
	if err != nil {
		return false, err
	}
	key := strings.TrimSpace(os.Getenv(provider.KeyVar))
	if key == "" && !*dryRun {
		return false, fmt.Errorf("decide needs an API key for %s: set %s", provider.Name, provider.KeyVar)
	}
	cfg, err := load(*configPath, repoRoot("."))
	if err != nil {
		return false, err
	}
	questions, err := cfg.questions()
	if err != nil {
		return false, err
	}
	var on []string
	for _, q := range questions {
		on = append(on, q.Name)
	}
	off, err := sel.off(on)
	if err != nil {
		return false, fmt.Errorf("%w; the questions are %s", err, strings.Join(on, ", "))
	}
	questions = slices.DeleteFunc(questions, func(q decide.Question) bool { return slices.Contains(off, q.Name) })
	selected, err := selectLangs(allLangs(), *langs)
	if err != nil {
		return false, err
	}
	var changed *vibekill.Changed
	if diff.set {
		if changed, err = vibekill.ChangedSince(cmp.Or(diff.rev, "HEAD")); err != nil {
			return false, err
		}
	}
	cases, skipped, err := decide.Cases(roots(dirs), selected, questions, changed)
	if err != nil {
		return false, err
	}
	warnSkipped(skipped)
	if *dryRun {
		printRequests(os.Stdout, questions, cases, *verbose)
		return true, nil
	}
	return true, ask(os.Stdout, os.Stderr, provider.Model(key), questions, cases, *verbose)
}

// ask gets the scores of the cases from m and prints the hints. If a request
// fails, it prints nothing and returns an error. Code that the model refuses to
// answer about is only a warning on warnings, because every run would fail.
func ask(w, warnings io.Writer, m decide.Model, questions []decide.Question, cases []decide.Case, verbose bool) error {
	err := decide.Ask(context.Background(), m, cases)
	if errors.Is(err, decide.ErrRateLimit) {
		return fmt.Errorf("%w; ask about less code with -diff, or try again later", err)
	}
	if err != nil {
		return err
	}
	hints, refused, tokens := 0, 0, 0
	for _, c := range cases {
		tokens += c.Tokens
		if c.Refused {
			refused++
			fmt.Fprintf(warnings, "warning: %s: the model refused to answer about %s (%s)\n", c.Pos, c.Name, c.Question.Name)
		}
		if c.Hint() {
			hints++
			printFinding(w, "hint", vibekill.Finding{Pos: c.Pos, Check: c.Question.Name, Msg: c.Question.Message})
		}
	}
	if verbose {
		printScores(w, questions, cases)
	}
	if hints > 0 || verbose {
		fmt.Fprintln(w)
	}
	fmt.Fprintf(w, "model: %s\nrequests: %d\n", provider.ModelName, len(cases))
	if refused > 0 {
		fmt.Fprintf(w, "refused: %d\n", refused)
	}
	fmt.Fprintf(w, "hints: %d\ninput tokens: %d\ncost: %s\n", hints, tokens, cost(tokens))
	return nil
}

// cost formats the price of input tokens. The free tier costs nothing, but the
// provider does not say which tier a key is in.
func cost(tokens int) string {
	return fmt.Sprintf("$%.4f ($%.2f per 1M input tokens, paid tier)", float64(tokens)*provider.Price/1e6, provider.Price)
}

func printScores(w io.Writer, questions []decide.Question, cases []decide.Case) {
	for _, q := range questions {
		of := casesOf(q, cases)
		slices.SortStableFunc(of, func(a, b decide.Case) int { return cmp.Compare(b.Score, a.Score) })
		fmt.Fprintf(w, "\n%s: %d %s, cutoff %v\n", q.Name, len(of), plural(len(of), "request"), *q.Cutoff)
		for _, c := range of {
			score := fmt.Sprintf("%.2f", c.Score)
			if c.Refused {
				score = "none"
			}
			fmt.Fprintf(w, "  %s  %s: %s\n", score, c.Pos, c.Name)
		}
	}
}

// printRequests prints how many requests each question would take and what they
// would cost. With verbose, it also prints the questions and the code.
func printRequests(w io.Writer, questions []decide.Question, cases []decide.Case, verbose bool) {
	for _, q := range questions {
		of := casesOf(q, cases)
		fmt.Fprintf(w, "%s: %d %s\n", q.Name, len(of), plural(len(of), "request"))
		if !verbose {
			continue
		}
		fmt.Fprintf(w, "statement: %s\n", q.Statement)
		if q.TrueWhen != "" {
			fmt.Fprintf(w, "true-when: %s\n", q.TrueWhen)
		}
		if q.FalseWhen != "" {
			fmt.Fprintf(w, "false-when: %s\n", q.FalseWhen)
		}
		for _, c := range of {
			fmt.Fprintf(w, "\n%s: %s\n%s\n", c.Pos, c.Name, c.Text)
		}
		fmt.Fprintln(w)
	}
	if !verbose && len(questions) > 0 {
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
