// Printing findings and the summary table.

package main

import (
	"fmt"
	"io"
	"strings"

	"github.com/tsaarni/vibekill"
)

// report prints the findings, the notes and a summary table, then the prompt
// if any finding was printed. It returns whether no finding is an error.
func report(w io.Writer, r *vibekill.Result, checks []vibekill.Check, limits map[string]string, hints bool, since string, notes []string, prompt string) bool {
	counts := map[string]int{}
	var errs, hinted []vibekill.Finding
	for _, f := range r.Findings {
		counts[f.Check]++
		switch {
		case limits[f.Check] == "error":
			errs = append(errs, f)
		case hints:
			hinted = append(hinted, f)
		}
	}
	for _, f := range errs {
		fmt.Fprintf(w, "%s: error: %s (%s)\n", f.Pos, f.Msg, f.Check)
	}
	if len(hinted) > 0 {
		if len(errs) > 0 {
			fmt.Fprintln(w)
		}
		for _, f := range hinted {
			fmt.Fprintf(w, "%s: hint: %s (%s)\n", f.Pos, f.Msg, f.Check)
		}
	}
	for _, n := range notes {
		fmt.Fprintln(w, n)
	}

	checked := fmt.Sprintf("Checked %d %s, not counting tests", r.Funcs, plural(r.Funcs, "function"))
	if since != "" {
		checked = fmt.Sprintf("Checked %d %s changed since %s, not counting tests", r.Funcs, plural(r.Funcs, "function"), since)
	}
	if len(counts) == 0 {
		fmt.Fprintln(w, checked+": no findings.")
		return true
	}
	fmt.Fprintf(w, "\n%s.\n", checked)
	fmt.Fprintf(w, "  %-22s %8s  %s\n", "check", "findings", "setting")
	for _, c := range checks {
		if counts[c.Name] == 0 {
			continue
		}
		result := ""
		if limits[c.Name] == "error" {
			result = "  FAILED"
		}
		line := fmt.Sprintf("  %-22s %8d  %-7s%s", c.Name, counts[c.Name], limits[c.Name], result)
		fmt.Fprintln(w, strings.TrimRight(line, " "))
	}
	if prompt = strings.TrimSpace(prompt); prompt != "" && len(errs)+len(hinted) > 0 {
		fmt.Fprintf(w, "\n%s\n", prompt)
	}
	return len(errs) == 0
}

func plural(n int, word string) string {
	if n == 1 {
		return word
	}
	return word + "s"
}
