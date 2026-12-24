// The comment/missing-on-package check reports packages that do not have a package
// comment in exactly one file.

package comments

import "github.com/tsaarni/vibekill"

func missingOnPackage(p *vibekill.Pass) {
	if !p.Lang.Caps().HasPackageDoc {
		return
	}
	var names []string
	docs := map[string][]*vibekill.File{}
	first := map[string]*vibekill.File{}
	for _, f := range p.Files {
		if f.Test {
			continue
		}
		name := f.PackageName
		if first[name] == nil {
			first[name] = f
			names = append(names, name)
		}
		if f.Doc != nil {
			docs[name] = append(docs[name], f)
		}
	}
	for _, name := range names {
		switch d := docs[name]; {
		case len(d) == 0:
			p.Report(first[name].Span, "package %s has no package comment: say what the package is for", name)
		case len(d) > 1:
			for _, f := range d[1:] {
				p.Report(f.Doc.Span, "package %s has a package comment in more than one file: keep one", name)
			}
		}
	}
}
