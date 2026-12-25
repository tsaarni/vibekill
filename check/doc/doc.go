// Package doc checks the documents of a repository.
package doc

import (
	"cmp"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/tsaarni/vibekill"
)

// Checks returns the checks of documents. A link that starts with a slash is
// taken from root, the repository root.
func Checks(root string) []vibekill.Check {
	return []vibekill.Check{
		{Name: "doc/broken-link", Doc: "link to a file or heading that does not exist", Needs: vibekill.Links, Repo: true,
			Run: func(p *vibekill.Pass) { brokenLinks(p, root) }},
	}
}

func brokenLinks(p *vibekill.Pass, root string) {
	docs := &documents{pass: p, files: map[string]*vibekill.File{}}
	for _, f := range p.Files {
		docs.files[realPath(f.Path)] = f
	}
	names := dirNames{}
	for _, f := range p.Files {
		here := realPath(f.Path)
		inRoot := within(root, here)
		for _, l := range f.Links {
			target := filepath.Join(filepath.Dir(here), filepath.FromSlash(l.Path))
			switch {
			case l.Path == "":
				target = here
			case strings.HasPrefix(l.Path, "/"):
				if !inRoot {
					continue
				}
				target = filepath.Join(root, filepath.FromSlash(l.Path))
			}
			about := vibekill.Ref{File: target}
			switch {
			case l.Empty:
				p.Report(l.Span, "link has no target: add one or remove the link")
			case inRoot && !within(root, target):
				p.ReportAbout(l.Span, about, "%s is outside the repository: link to a file in it, or to a web address", l.Path)
			case !names.exists(target, root):
				advice := "fix the link or remove it"
				if similar := names.similar(target, root); similar != "" && similar != target {
					advice = "did you mean " + linkTo(similar, l.Path, here, root) + "?"
				}
				p.ReportAbout(l.Span, about, "%s does not exist: %s", l.Path, advice)
			case l.Anchor != "" && docs.lacks(target, l.Anchor):
				about.Name = "#" + l.Anchor
				p.ReportAbout(l.Span, about, "%s has no heading for #%s: fix the link", cmp.Or(l.Path, "this file"), l.Anchor)
			}
		}
	}
}

// documents finds the anchors of files, also of those that are not checked.
type documents struct {
	pass  *vibekill.Pass
	files map[string]*vibekill.File
}

func (d *documents) lacks(path, anchor string) bool {
	f, ok := d.files[path]
	if !ok && d.pass.Lang.MatchFile(path) {
		if src, err := os.ReadFile(path); err == nil {
			f, _ = d.pass.Lang.Parse(path, src, &vibekill.ParseContext{})
		}
		d.files[path] = f
	}
	return f != nil && f.Anchors != nil && !f.Anchors[anchor]
}

// dirNames holds the names in each directory that was read. A name is compared
// with them because macOS also finds a file whose name has other letter case.
type dirNames map[string][]string

func (d dirNames) in(dir string) []string {
	names, ok := d[dir]
	if !ok {
		entries, _ := os.ReadDir(dir)
		for _, e := range entries {
			names = append(names, e.Name())
		}
		d[dir] = names
	}
	return names
}

func (d dirNames) exists(path, root string) bool {
	if _, err := os.Stat(path); err != nil {
		return false
	}
	// Only the names below the root are written in the link. Those above it are as
	// the user typed them.
	for ; path != root && within(root, path); path = filepath.Dir(path) {
		if !slices.Contains(d.in(filepath.Dir(path)), filepath.Base(path)) {
			return false
		}
	}
	return true
}

func (d dirNames) similar(path, root string) string {
	if path == root || !within(root, path) {
		return path
	}
	dir, base := d.similar(filepath.Dir(path), root), filepath.Base(path)
	names := d.in(dir)
	for _, same := range []func(name string) bool{
		func(name string) bool { return name == base },
		func(name string) bool { return strings.EqualFold(name, base) },
		func(name string) bool { return strings.TrimSuffix(name, filepath.Ext(name)) == base },
	} {
		if i := slices.IndexFunc(names, same); i >= 0 {
			return filepath.Join(dir, names[i])
		}
	}
	return ""
}

func linkTo(target, written, document, root string) string {
	if strings.HasPrefix(written, "/") {
		return "/" + relative(root, target)
	}
	return relative(filepath.Dir(document), target)
}

func relative(dir, path string) string {
	rel, _ := filepath.Rel(dir, path)
	return filepath.ToSlash(rel)
}

func within(root, path string) bool {
	rel, err := filepath.Rel(root, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func realPath(file string) string {
	file, _ = filepath.Abs(file)
	if dir, err := filepath.EvalSymlinks(filepath.Dir(file)); err == nil {
		return filepath.Join(dir, filepath.Base(file))
	}
	return file
}
