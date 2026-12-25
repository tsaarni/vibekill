// This file prints the findings and the summary table.

package main

import (
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/tsaarni/vibekill"
)

func report(w io.Writer, r *vibekill.Result, checks []vibekill.Check, level levels, hints bool, since string, notes []string, prompt string) bool {
	var errs, hinted []vibekill.Finding
	for _, f := range r.Findings {
		switch {
		case level(f.Check, f.Pos.File) == "error":
			errs = append(errs, f)
		case hints:
			hinted = append(hinted, f)
		}
	}
	for _, f := range errs {
		printFinding(w, "error", f)
	}
	if len(hinted) > 0 {
		if len(errs) > 0 {
			fmt.Fprintln(w)
		}
		for _, f := range hinted {
			printFinding(w, "hint", f)
		}
	}
	for _, n := range notes {
		fmt.Fprintln(w, n)
	}

	checked := summary(r, since)
	if len(r.Findings) == 0 {
		fmt.Fprintln(w, checked+": no findings.")
		return true
	}
	fmt.Fprintf(w, "\n%s.\n", checked)
	fmt.Fprintf(w, "  %-28s %8s  %s\n", "check", "findings", "setting")
	// width fits the widest setting, such as error/hint with overrides.
	width := 5
	counts := countChecks(r.Findings, checks, level)
	for _, c := range counts {
		width = max(width, len(c.setting))
	}
	for _, c := range counts {
		result := ""
		if strings.HasPrefix(c.setting, "error") {
			result = "  FAILED"
		}
		line := fmt.Sprintf("  %-28s %8d  %-*s%s", c.check.Name, c.findings, width+2, c.setting, result)
		fmt.Fprintln(w, strings.TrimRight(line, " "))
	}
	if prompt = strings.TrimSpace(prompt); prompt != "" && len(errs)+len(hinted) > 0 {
		fmt.Fprintf(w, "\n%s\n", prompt)
	}
	return len(errs) == 0
}

// checkCount is the number of findings of a check. The setting is the level, or
// several such as error/hint if overrides change it.
type checkCount struct {
	check    vibekill.Check
	findings int
	setting  string
}

func countChecks(findings []vibekill.Finding, checks []vibekill.Check, level levels) []checkCount {
	var counts []checkCount
	for _, c := range checks {
		n := 0
		var set []string
		for _, f := range findings {
			if f.Check == c.Name {
				n++
				set = append(set, level(f.Check, f.Pos.File))
			}
		}
		if n > 0 {
			slices.Sort(set)
			counts = append(counts, checkCount{c, n, strings.Join(slices.Compact(set), "/")})
		}
	}
	slices.SortStableFunc(counts, func(a, b checkCount) int { return b.findings - a.findings })
	return counts
}

func summary(r *vibekill.Result, since string) string {
	changed := ""
	if since != "" {
		changed = " changed since " + since
	}
	funcs := fmt.Sprintf("%d %s", r.Funcs, plural(r.Funcs, "function"))
	docs := fmt.Sprintf("%d %s", r.Docs, plural(r.Docs, "document"))
	switch {
	case r.Docs == 0:
		return "Checked " + funcs + changed + ", not counting tests"
	case r.Funcs == 0:
		return "Checked " + docs + changed
	}
	return "Checked " + funcs + " and " + docs + changed + ", not counting tests"
}

func printFinding(w io.Writer, level string, f vibekill.Finding) {
	fmt.Fprintf(w, "%s: %s: %s (%s)\n", f.Pos, level, f.Msg, f.Check)
	printDetail(w, f)
}

func printDetail(w io.Writer, f vibekill.Finding) {
	for _, d := range f.Detail {
		fmt.Fprintf(w, "\t%s\n", d)
	}
}

func plural(n int, word string) string {
	if n == 1 {
		return word
	}
	return word + "s"
}
