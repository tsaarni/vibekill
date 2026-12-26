// This file defines the decide command and finds the questions that it asks.

package main

import (
	"cmp"
	"errors"
	"flag"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/tsaarni/vibekill"
	"github.com/tsaarni/vibekill/decision"
)

// library is the page with the questions that a project can copy.
const library = "https://github.com/tsaarni/vibekill/blob/main/skill/decide.md"

func runDecide(fs *flag.FlagSet, args []string) (bool, error) {
	var diff diffFlag
	fs.Var(&diff, "diff", "ask only about code with lines changed since HEAD, also if there is a mark; -diff=REV asks about the changes since the merge base of REV and HEAD, such as -diff=main for the branch")
	src := sourceFlags(fs)
	verbose := fs.Bool("v", false, "also list all code that was asked about, by score; with -dry-run, print the questions and the code")
	dryRun := fs.Bool("dry-run", false, "print the number of requests and about what they cost, without sending them; this needs no API key")
	langs := langFlag(fs)
	args, err := parse(fs, args)
	if err != nil {
		return false, err
	}
	dirs, err := existing(args)
	if err != nil {
		return false, err
	}
	root := repoRoot(".")
	cfg, err := load(src.config, root)
	if err != nil {
		return false, err
	}
	questions, err := src.questions(cfg)
	if err != nil {
		return false, err
	}
	model, err := src.chosenModel(cfg)
	if err != nil {
		return false, err
	}
	if len(questions) == 0 {
		fmt.Printf("No questions to ask, so nothing was sent. Write them under questions: in .vibekill.yaml, or copy them from\n%s\n", library)
		return true, nil
	}
	key := ""
	if name := model.KeyVar(); name != "" {
		key = strings.TrimSpace(os.Getenv(name))
		if key == "" && !*dryRun {
			return false, fmt.Errorf("decide needs an API key for %s: set %s", model.Host(), name)
		}
	}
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
	fromRoot := func(file string) string { return inRepo(file, root) }
	cases, skipped, err := decision.Cases(dirs, selected, questions, fromRoot, changed)
	if err != nil {
		return false, err
	}
	warnSkipped(skipped)
	if *dryRun {
		printRequests(os.Stdout, model, questions, cases, *verbose)
		return true, nil
	}
	return true, ask(os.Stdout, os.Stderr, model, model.Asker(key), questions, cases, *verbose)
}

// source holds the flags that say which questions to ask, and which model.
type source struct {
	config files
	model  string
	sel    *selection
	once   once
}

// once holds the flags of a question that is asked once. It is empty without them.
type once struct{ view, statement, trueWhen, falseWhen string }

func sourceFlags(fs *flag.FlagSet) *source {
	s := source{sel: selectionFlags(fs, "`questions`")}
	fs.Var(&s.config, "config", "YAML `file` with the questions to ask, such as one of the library, or - for standard input; can be repeated (default .vibekill.yaml at the repository root)")
	fs.StringVar(&s.model, "model", "", "`name` of the model to ask, from models in the config, such as gemini, jev or openrouter-jev (default the default-model of the config)")
	fs.StringVar(&s.once.view, "view", "", "the `view` of the question of -statement: comment, function, file, test or section")
	fs.StringVar(&s.once.statement, "statement", "", "ask once whether this `text` is true, in place of the questions of the project, list the code by score and count it by directory")
	fs.StringVar(&s.once.trueWhen, "true-when", "", "with -statement, `text` that tells the model for what code the statement is true")
	fs.StringVar(&s.once.falseWhen, "false-when", "", "with -statement, `text` that tells the model for what code the statement is false")
	return &s
}

func (s *source) chosenModel(cfg *config) (decision.Model, error) {
	overlays := cfg.overlays
	if len(s.config) > 0 {
		// The files of -config replace .vibekill.yaml. Its model still counts, so
		// that the code does not go to a server that the project did not choose.
		project, err := load(nil, cfg.root)
		if err != nil {
			return decision.Model{}, err
		}
		overlays = slices.Concat(project.overlays, cfg.overlays[1:])
	}
	return chooseModel(s.model, overlays)
}

func (s *source) questions(cfg *config) ([]decision.Question, error) {
	if s.once != (once{}) {
		if len(s.config) > 0 || *s.sel != (selection{}) {
			return nil, errors.New("-statement asks one question, so it does not go with -config, -only or -skip")
		}
		if s.once.view == "" || s.once.statement == "" {
			return nil, errors.New("-view and -statement go together, and -true-when and -false-when need both, such as -view function -statement \"The function has a side effect that its name does not say.\"")
		}
		if strings.HasSuffix(strings.TrimSpace(s.once.statement), "?") {
			return nil, errors.New("-statement needs a statement that can be true or false and not a question, such as \"The function writes a file.\"")
		}
		threshold := 0.5
		q := decision.Question{View: s.once.view, Statement: s.once.statement, TrueWhen: s.once.trueWhen, FalseWhen: s.once.falseWhen, Threshold: &threshold}
		return []decision.Question{q}, q.ValidateOnce()
	}
	questions, err := cfg.questions()
	if err != nil {
		return nil, err
	}
	var on []string
	for _, q := range questions {
		on = append(on, q.Name)
	}
	off, err := s.sel.off(on)
	if err != nil {
		return nil, fmt.Errorf("%w; the questions are %s", err, cmp.Or(strings.Join(on, ", "), "none"))
	}
	return slices.DeleteFunc(questions, func(q decision.Question) bool { return slices.Contains(off, q.Name) }), nil
}
