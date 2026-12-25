// This file defines checks and findings, and the run that parses files and
// passes them to the checks.

package vibekill

import (
	"cmp"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"

	"github.com/tsaarni/vibekill/internal/git"
)

// Check inspects the files of one directory or of one language across the run.
// Name tags its findings and Doc is the one-line description that vibekill config -checks lists.
type Check struct {
	Name string
	Doc  string
	Run  func(*Pass)
	// Needs is what a language has to record for this check. The check does not
	// run on other languages. The zero value is Code.
	Needs Fact
	// Repo marks a check that runs once per language with all files of that
	// language.
	Repo bool
	// Ratchet marks a check that compares with the base revision itself and,
	// with Changed, reports only what grew.
	Ratchet bool
	// Replaces lists checks whose findings inside this check's findings are
	// dropped, as this check gives better advice there.
	Replaces []string
}

// Finding is one problem reported by a check. It spans from Pos to End inside
// top-level declaration Decl.
type Finding struct {
	Pos   Pos
	End   Pos
	Check string
	Msg   string
	// Decl is the declaration name, such as Dial or T.Get, or "" outside
	// declarations.
	Decl string
	// About says what else the finding is about, such as the function it
	// copies.
	About Ref
	// Detail holds lines that explain the finding, printed indented below
	// it, such as "cycle: a -> b (1 file) -> a (2 files)".
	Detail []string
}

// Ref names what a finding is about besides its own place: a declaration in
// File, or with File empty another name, such as a limit. A finding of one
// check in one declaration is told apart from another by its Ref, so that a
// dismissal of it holds while the code moves and the message changes.
type Ref struct {
	File string
	Name string
}

// String formats Finding as file:line:col: message (check).
func (f Finding) String() string {
	return fmt.Sprintf("%s: %s (%s)", f.Pos, f.Msg, f.Check)
}

// Pass holds the parsed files of one directory (or one language for Repo checks).
type Pass struct {
	Lang    Language
	Files   []*File
	Idents  map[string]int
	Changed *Changed

	base     *baseFiles
	check    string
	findings []Finding
}

// Base returns the source files of a directory as they were before the user's
// change, so that a check can report only new problems. It returns nil when the
// whole code is checked and not a change.
func (p *Pass) Base(dir string) []*File {
	if p.base == nil {
		return nil
	}
	return p.base.in(dir)
}

// BaseFiles returns the files that a check reads as they were before the user's
// change, so that it can report only new problems. It returns nil when the
// whole code is checked and not a change.
func (p *Pass) BaseFiles() []*File {
	var out []*File
	dirs := map[string]bool{}
	for _, f := range p.Files {
		if dir := filepath.Dir(f.Path); !dirs[dir] {
			dirs[dir] = true
			out = append(out, p.Base(dir)...)
		}
	}
	return out
}

// Report is how a check reports a problem in the code at s. When only a change
// is checked, problems outside the changed lines are dropped later, except those
// about a file that the change removed.
func (p *Pass) Report(s Span, format string, args ...any) {
	p.ReportAbout(s, Ref{}, format, args...)
}

// ReportAbout reports a problem at s that also involves something else, such
// as the function that the code at s copies. about names that other thing.
func (p *Pass) ReportAbout(s Span, about Ref, format string, args ...any) {
	p.ReportDetail(s, about, nil, format, args...)
}

// ReportDetail reports a problem at s and prints the lines of detail below it.
// about names the other code or limit that the problem involves, if any.
func (p *Pass) ReportDetail(s Span, about Ref, detail []string, format string, args ...any) {
	p.findings = append(p.findings, Finding{
		Pos:    s.Start,
		End:    s.End,
		Check:  p.check,
		Msg:    fmt.Sprintf(format, args...),
		Decl:   p.declName(s),
		About:  about,
		Detail: detail,
	})
}

func (p *Pass) declName(s Span) string {
	above := func(doc *CommentGroup) bool { return doc != nil && doc.Span.Contains(s) }
	for _, f := range p.Files {
		if f.Path != s.Start.File {
			continue
		}
		for _, fn := range f.Funcs {
			if above(fn.Doc) {
				return fn.DeclName
			}
		}
		for _, t := range f.Types {
			if above(t.Doc) {
				return t.Name
			}
		}
		for _, d := range f.Decls {
			if d.Span.Contains(s) {
				return d.Name
			}
		}
	}
	return ""
}

func (p *Pass) run(checks []Check, repo bool) []Finding {
	for _, c := range checks {
		if c.Repo == repo && Provides(p.Lang, c.Needs) {
			p.check = c.Name
			c.Run(p)
		}
	}
	return p.findings
}

// Result holds the findings of Run, sorted by position, the count of
// non-test functions and of documents checked, and the files skipped as unparsable. A finding
// that a Repo check makes in the run of each language, such as one about its
// settings, is in Findings once.
type Result struct {
	Findings []Finding
	Funcs    int
	Docs     int
	// Skipped holds the errors of files that did not parse, such as files with
	// newer syntax than the grammar knows.
	Skipped []error

	funcs []Span
	docs  []Span
}

func (r *Result) filter(changed *Changed) {
	r.Findings = slices.DeleteFunc(r.Findings, func(f Finding) bool {
		return !changed.Touches(Span{f.Pos, f.End}) && (f.About.File == "" || !changed.Removed(f.About.File))
	})
	r.funcs = slices.DeleteFunc(r.funcs, func(s Span) bool { return !changed.Touches(s) })
	r.Funcs = len(r.funcs)
	r.docs = slices.DeleteFunc(r.docs, func(s Span) bool { return !changed.Touches(s) })
	r.Docs = len(r.docs)
}

// Run walks each root and runs checks on every directory with files matching
// langs, skipping most hidden directories, generated files and files that git
// ignores. An ignored root is still checked. A directory that one language
// skips is still searched for files of the others. With changed, only findings
// on changed lines are kept.
func Run(roots []string, langs []Language, checks []Check, changed *Changed) (*Result, error) {
	return RunFor(roots, langs, checks, func(Language, []*File) ([]Check, error) { return checks, nil }, changed)
}

// RunFor is like Run, but dirChecks chooses the checks for the files of each
// directory, so
// that a project can have different settings in different directories. Checks
// that compare directories with each other are taken from checks instead.
func RunFor(roots []string, langs []Language, checks []Check, dirChecks func(Language, []*File) ([]Check, error), changed *Changed) (*Result, error) {
	if len(langs) == 0 {
		return nil, fmt.Errorf("no languages enabled")
	}
	byLang, err := findFiles(roots, langs)
	if err != nil {
		return nil, err
	}
	langByName := map[string]Language{}
	for _, l := range langs {
		langByName[l.Name()] = l
	}

	totalDirs := 0
	for _, dirs := range byLang {
		totalDirs += len(dirs)
	}
	if totalDirs == 0 {
		return nil, fmt.Errorf("no supported source files in %s", strings.Join(roots, ", "))
	}

	r := &Result{}
	for _, langName := range slices.Sorted(maps.Keys(byLang)) {
		dirs := byLang[langName]
		lang := langByName[langName]
		if !slices.ContainsFunc(checks, func(c Check) bool { return Provides(lang, c.Needs) }) {
			continue
		}
		var base *baseFiles
		if changed != nil {
			base = &baseFiles{lang: lang, ctx: &ParseContext{}, changed: changed, now: map[string][]*File{}, loaded: map[string][]*File{}}
		}
		repo := &Pass{Lang: lang, Idents: map[string]int{}, Changed: changed, base: base}
		for dir, paths := range dirs {
			dirs[dir] = slices.Sorted(slices.Values(dropCompiled(lang, paths)))
		}
		files, err := parseAll(lang, slices.Concat(slices.Collect(maps.Values(dirs))...))
		if err != nil {
			return nil, err
		}
		for _, dir := range slices.Sorted(maps.Keys(dirs)) {
			p := &Pass{Lang: lang, Idents: map[string]int{}, Changed: changed, base: base}
			for _, path := range dirs[dir] {
				file, skipped := files[path].file, files[path].skipped
				if skipped != nil {
					r.Skipped = append(r.Skipped, skipped)
				}
				if file == nil {
					continue
				}
				p.Files = append(p.Files, file)
				if !Provides(lang, Code) {
					r.docs = append(r.docs, file.Span)
					r.Docs = len(r.docs)
				}
				if !file.Test {
					for _, fn := range file.Funcs {
						r.funcs = append(r.funcs, fn.Span)
					}
					r.Funcs = len(r.funcs)
				}
				for name, count := range file.Idents {
					p.Idents[name] += count
					repo.Idents[name] += count
				}
			}
			if base != nil {
				base.now[dir] = p.Files
			}
			repo.Files = append(repo.Files, p.Files...)
			if len(p.Files) > 0 {
				on, err := dirChecks(lang, p.Files)
				if err != nil {
					return nil, err
				}
				r.Findings = append(r.Findings, p.run(on, false)...)
			}
		}
		if len(repo.Files) > 0 {
			r.Findings = append(r.Findings, repo.run(checks, true)...)
		}
		if base != nil && base.err != nil {
			return nil, base.err
		}
	}

	r.Findings = dropReplaced(r.Findings, checks)
	if changed != nil {
		r.filter(changed)
	}
	slices.SortFunc(r.Findings, func(a, b Finding) int {
		return cmp.Or(
			cmp.Compare(a.Pos.File, b.Pos.File),
			cmp.Compare(a.Pos.Line, b.Pos.Line),
			cmp.Compare(a.Pos.Column, b.Pos.Column),
			cmp.Compare(a.Check, b.Check),
			cmp.Compare(a.Msg, b.Msg),
		)
	})
	r.Findings = slices.CompactFunc(r.Findings, func(a, b Finding) bool {
		return a.Pos == b.Pos && a.Check == b.Check && a.Msg == b.Msg && a.About == b.About
	})
	return r, nil
}

// parsed is a file that was read. Without file and skipped, it is a generated
// file.
type parsed struct {
	file    *File
	skipped error
}

func parseAll(lang Language, paths []string) (map[string]parsed, error) {
	// Parsing takes most of the time of a run, so it uses all processors.
	next := make(chan string)
	results := map[string]parsed{}
	var failed error
	var mu sync.Mutex
	var workers sync.WaitGroup
	for range min(runtime.GOMAXPROCS(0), len(paths)) {
		workers.Add(1)
		go func() {
			defer workers.Done()
			// A parser reads one file at a time, so each worker has its own.
			ctx := &ParseContext{}
			for path := range next {
				p, err := parseFile(lang, path, ctx)
				mu.Lock()
				results[path] = p
				failed = cmp.Or(failed, err)
				mu.Unlock()
			}
		}()
	}
	for _, path := range paths {
		next <- path
	}
	close(next)
	workers.Wait()
	return results, failed
}

func parseFile(lang Language, path string, ctx *ParseContext) (parsed, error) {
	src, err := os.ReadFile(path)
	if err != nil || lang.Generated(src) {
		return parsed{}, err
	}
	file, err := lang.Parse(path, src, ctx)
	if err != nil {
		return parsed{skipped: err}, nil
	}
	file.src = src
	return parsed{file: file}, nil
}

type link struct {
	lang Language
	path string
}

func findFiles(roots []string, langs []Language) (map[string]map[string][]string, error) {
	byLang := map[string]map[string][]string{}
	for _, l := range langs {
		byLang[l.Name()] = map[string][]string{}
	}
	seen := map[string]bool{}
	add := func(l Language, path, real string) {
		if !seen[real] {
			seen[real] = true
			dir := filepath.Dir(path)
			byLang[l.Name()][dir] = append(byLang[l.Name()][dir], path)
		}
	}
	var links []link
	for _, root := range roots {
		realRoot, err := filepath.EvalSymlinks(root)
		if err != nil {
			return nil, err
		}
		if realRoot, err = filepath.Abs(realRoot); err != nil {
			return nil, err
		}
		// inDir holds the languages that do not skip a directory or its parents.
		// A root is never skipped, and it can also be a single file.
		inDir := map[string][]Language{filepath.Clean(root): langs, filepath.Dir(root): langs}
		ignored := gitIgnored(root)
		err = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if path != root && ignored[path] {
				if d.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			if d.IsDir() {
				if path == root {
					return nil
				}
				name := d.Name()
				hidden := strings.HasPrefix(name, ".")
				for _, l := range inDir[filepath.Dir(path)] {
					if !l.SkipDir(name) && (!hidden || l.Caps().HiddenDirs) {
						inDir[path] = append(inDir[path], l)
					}
				}
				if len(inDir[path]) == 0 || isWorktree(path) {
					return filepath.SkipDir
				}
				return nil
			}
			for _, l := range inDir[filepath.Dir(path)] {
				if l.MatchFile(path) {
					if d.Type()&fs.ModeSymlink != 0 {
						links = append(links, link{l, path})
						break
					}
					rel, err := filepath.Rel(root, path)
					if err != nil {
						return err
					}
					add(l, path, filepath.Join(realRoot, rel))
					break
				}
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	// A link is left out if it points to nothing, or to a file that is read under
	// its own path. A link to a file outside the roots is read.
	for _, l := range links {
		real, err := filepath.EvalSymlinks(l.path)
		if err != nil {
			continue
		}
		if real, err = filepath.Abs(real); err != nil {
			return nil, err
		}
		add(l.lang, l.path, real)
	}
	return byLang, nil
}

func isWorktree(dir string) bool {
	// The file has a line such as "gitdir: /src/app/.git/worktrees/fix". In a
	// submodule, it ends with modules/NAME.
	data, err := os.ReadFile(filepath.Join(dir, ".git"))
	return err == nil && filepath.Base(filepath.Dir(strings.TrimSpace(string(data)))) == "worktrees"
}

func gitIgnored(root string) map[string]bool {
	// This fails outside a git repository and where root is a file or is itself
	// ignored. Everything in root is then checked.
	out, err := git.Run("-C", root, "ls-files", "-z", "--others", "--ignored", "--exclude-standard", "--directory")
	if err != nil {
		return nil
	}
	ignored := map[string]bool{}
	for _, name := range strings.Split(string(out), "\x00") {
		if name != "" {
			ignored[filepath.Join(root, name)] = true
		}
	}
	return ignored
}

func dropReplaced(findings []Finding, checks []Check) []Finding {
	replaces := map[string][]string{}
	for _, c := range checks {
		replaces[c.Name] = c.Replaces
	}
	var over []Finding
	for _, f := range findings {
		if len(replaces[f.Check]) > 0 {
			over = append(over, f)
		}
	}
	if len(over) == 0 {
		return findings
	}
	return slices.DeleteFunc(findings, func(f Finding) bool {
		for _, o := range over {
			if o.Pos.File == f.Pos.File && o.Pos.Offset <= f.Pos.Offset && f.Pos.Offset < o.End.Offset &&
				slices.Contains(replaces[o.Check], f.Check) {
				return true
			}
		}
		return false
	})
}

// baseFiles holds the files of a language as they were before the change. A
// directory is loaded when a check first asks for it.
type baseFiles struct {
	lang    Language
	ctx     *ParseContext
	changed *Changed
	now     map[string][]*File
	loaded  map[string][]*File
	err     error
}

func (b *baseFiles) in(dir string) []*File {
	files, ok := b.loaded[dir]
	if !ok {
		var err error
		files, err = b.load(dir)
		b.err = cmp.Or(b.err, err)
		b.loaded[dir] = files
	}
	return files
}

func (b *baseFiles) load(dir string) ([]*File, error) {
	srcs, ok, err := b.changed.baseFiles(dir, b.lang)
	if !ok || err != nil {
		return b.now[dir], err
	}
	var base []*File
	for _, name := range slices.Sorted(maps.Keys(srcs)) {
		src := srcs[name]
		if b.lang.Generated(src) {
			continue
		}
		path := filepath.Join(dir, name)
		if f, err := b.lang.Parse(path, src, b.ctx); err == nil {
			f.src = src
			base = append(base, f)
		}
	}
	return base, nil
}
