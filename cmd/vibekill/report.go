// Printing findings and the summary table.

package main

import (
	"fmt"
	"strings"

	"github.com/tsaarni/vibekill"
)

func report(r *vibekill.Result, checks []vibekill.Check, limits map[string]string, hints bool, since string, notes []string) bool {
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
		fmt.Printf("%s: error: %s (%s)\n", f.Pos, f.Msg, f.Check)
	}
	if len(hinted) > 0 {
		if len(errs) > 0 {
			fmt.Println()
		}
		fmt.Println("Hints may be false positives. Change the code where it makes the code better; record a false positive with -judge file:line -reason why.")
		for _, f := range hinted {
			fmt.Printf("%s: hint: %s (%s)\n", f.Pos, f.Msg, f.Check)
		}
	}
	for _, n := range notes {
		fmt.Println(n)
	}

	checked := fmt.Sprintf("Checked %d %s, not counting tests", r.Funcs, plural(r.Funcs, "function"))
	if since != "" {
		checked = fmt.Sprintf("Checked %d %s changed since %s, not counting tests", r.Funcs, plural(r.Funcs, "function"), since)
	}
	if len(counts) == 0 {
		fmt.Println(checked + ": no findings.")
		return true
	}
	fmt.Printf("\n%s.\n", checked)
	fmt.Printf("  %-22s %8s  %s\n", "check", "findings", "setting")
	for _, c := range checks {
		if counts[c.Name] == 0 {
			continue
		}
		result := ""
		if limits[c.Name] == "error" {
			result = "  FAILED"
		}
		line := fmt.Sprintf("  %-22s %8d  %-7s%s", c.Name, counts[c.Name], limits[c.Name], result)
		fmt.Println(strings.TrimRight(line, " "))
	}
	return len(errs) == 0
}

func plural(n int, word string) string {
	if n == 1 {
		return word
	}
	return word + "s"
}
