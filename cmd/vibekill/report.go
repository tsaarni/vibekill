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
	counts := map[string]int{}
	set := map[string][]string{}
	var errs, hinted []vibekill.Finding
	for _, f := range r.Findings {
		counts[f.Check]++
		lv := level(f.Check, f.Pos.File)
		if !slices.Contains(set[f.Check], lv) {
			set[f.Check] = append(set[f.Check], lv)
		}
		switch {
		case lv == "error":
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
	if len(counts) == 0 {
		fmt.Fprintln(w, checked+": no findings.")
		return true
	}
	fmt.Fprintf(w, "\n%s.\n", checked)
	fmt.Fprintf(w, "  %-28s %8s  %s\n", "check", "findings", "setting")
	// width fits the widest setting, such as error/hint with overrides.
	width := 5
	for _, lv := range set {
		slices.Sort(lv)
		width = max(width, len(strings.Join(lv, "/")))
	}
	for _, c := range checks {
		if counts[c.Name] == 0 {
			continue
		}
		result := ""
		if slices.Contains(set[c.Name], "error") {
			result = "  FAILED"
		}
		line := fmt.Sprintf("  %-28s %8d  %-*s%s", c.Name, counts[c.Name], width+2, strings.Join(set[c.Name], "/"), result)
		fmt.Fprintln(w, strings.TrimRight(line, " "))
	}
	if prompt = strings.TrimSpace(prompt); prompt != "" && len(errs)+len(hinted) > 0 {
		fmt.Fprintf(w, "\n%s\n", prompt)
	}
	return len(errs) == 0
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
