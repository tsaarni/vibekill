// This file defines the stats command.

package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"

	"github.com/tsaarni/vibekill"
)

// tally counts what the files of one language hold. Blank lines do not count,
// and code and comments leave out test files.
type tally struct {
	lang                         vibekill.Language
	files, code, comments, tests int
	funcs, sections              int
}

func runStats(fs *flag.FlagSet, args []string) (bool, error) {
	sel := selectionFlags(fs, "`checks` or groups, such as reuse,")
	langs, configs := langFlag(fs), configFlag(fs)
	dirs, err := parse(fs, args)
	if err != nil {
		return false, err
	}
	s, err := newScope(*configs, *langs, *sel, dirs)
	if err != nil {
		return false, err
	}
	return true, s.stats(os.Stdout)
}

func (s scope) stats(w io.Writer) error {
	d, err := loadDismissals(s.root)
	if err != nil {
		return err
	}
	var tallies []tally
	measure := func(p *vibekill.Pass) { tallies = append(tallies, count(p)) }
	// A language is read only if a check needs it, so these two need all of them.
	measured := s
	measured.checks = append(slices.Clone(s.checks),
		vibekill.Check{Name: "stats/code", Repo: true, Run: measure},
		vibekill.Check{Name: "stats/documents", Repo: true, Needs: vibekill.Sections, Run: measure})
	r, err := measured.run(nil)
	if err != nil {
		return err
	}
	sift(r, s.checks, s.level, d, nil, false, s.root)
	printTallies(w, tallies)
	fmt.Fprintln(w)
	printRates(w, countChecks(r.Findings, s.checks, s.level), tallies)
	return nil
}

func count(p *vibekill.Pass) tally {
	n := tally{lang: p.Lang, files: len(p.Files)}
	for _, f := range p.Files {
		code, comments := lineCounts(f)
		if f.Test {
			n.tests += code
			continue
		}
		n.code += code
		n.comments += comments
		n.funcs += len(f.Funcs)
		n.sections += len(f.Sections)
	}
	return n
}

func lineCounts(f *vibekill.File) (code, comments int) {
	whole := f.Span
	whole.Start.Offset = 0
	src := []byte(f.Text(whole))
	all := textLines(src)
	for _, group := range f.Comments {
		for _, c := range group.List {
			for i := c.Span.Start.Offset; i < c.Span.End.Offset; i++ {
				if src[i] != '\n' {
					src[i] = ' '
				}
			}
		}
	}
	code = textLines(src)
	return code, all - code
}

func textLines(src []byte) int {
	n := 0
	for _, line := range strings.Split(string(src), "\n") {
		if strings.TrimSpace(line) != "" {
			n++
		}
	}
	return n
}

func printTallies(w io.Writer, tallies []tally) {
	mostFirst := func(a, b tally) int { return b.code + b.tests - a.code - a.tests }
	rows := [][]string{{"language", "files", "lines", "comments", "tests", "functions", "sections"}}
	for _, n := range slices.SortedFunc(slices.Values(tallies), mostFirst) {
		row := []string{n.lang.Name(), fmt.Sprint(n.files), fmt.Sprint(n.code)}
		if vibekill.Provides(n.lang, vibekill.Code) {
			row = append(row, percent(n.comments, n.code), percent(n.tests, n.code+n.tests), fmt.Sprint(n.funcs), "")
		} else {
			row = append(row, "", "", "", fmt.Sprint(n.sections))
		}
		rows = append(rows, row)
	}
	printRows(w, rows)
}

func percent(part, all int) string {
	return fmt.Sprintf("%.0f%%", 100*float64(part)/float64(max(all, 1)))
}

func printRates(w io.Writer, counts []checkCount, tallies []tally) {
	if len(counts) == 0 {
		fmt.Fprintln(w, "No findings.")
		return
	}
	rows := [][]string{{"check", "findings", "per 1000 lines", "setting"}}
	for _, c := range counts {
		lines := 0
		for _, n := range tallies {
			if vibekill.Provides(n.lang, c.check.Needs) {
				lines += n.code
			}
		}
		rate := 1000 * float64(c.findings) / float64(max(lines, 1))
		rows = append(rows, []string{c.check.Name, fmt.Sprint(c.findings), fmt.Sprintf("%.2f", rate), c.setting})
	}
	printRows(w, rows)
}

func printRows(w io.Writer, rows [][]string) {
	widths := make([]int, len(rows[0]))
	for _, row := range rows {
		for i, cell := range row {
			widths[i] = max(widths[i], len(cell))
		}
	}
	for _, row := range rows {
		line := fmt.Sprintf("%-*s", widths[0], row[0])
		for i, cell := range row[1:] {
			line += fmt.Sprintf("  %*s", widths[i+1], cell)
		}
		fmt.Fprintln(w, strings.TrimRight(line, " "))
	}
}
