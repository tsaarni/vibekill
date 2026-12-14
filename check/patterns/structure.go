// The structure checks report how code is split into functions, types and
// packages: getters, pass-throughs, single-use functions, one-implementation
// interfaces, namespace types, literal constructors and util packages.

package patterns

import (
	"maps"
	"path/filepath"
	"slices"
	"strings"

	"github.com/tsaarni/vibekill"
)

// A function to inline has at most maxInlineStmts statements and
// maxInlineLines lines, and no branches: a named condition reads better.
const (
	maxInlineStmts = 2
	maxInlineLines = 8
)

func getter(p *vibekill.Pass) {
	for _, f := range code(p.Files) {
		for _, fn := range f.Funcs {
			if fn.GetterField != "" {
				p.Report(fn.NameSpan, "getter %s only returns a field: name it %s", fn.Name, fn.GetterField)
			}
		}
	}
}

func passThrough(p *vibekill.Pass) {
	for _, f := range code(p.Files) {
		for _, fn := range f.Funcs {
			if fn.PassThrough {
				p.Report(fn.NameSpan, "%s only passes its parameters on to another function: call that one directly", fn.Name)
			}
		}
	}
}

func singleUseFunc(p *vibekill.Pass) {
	caps := p.Lang.Caps()
	called := calledNames(p.Files)
	for _, f := range code(p.Files) {
		idents := p.Idents
		if caps.FileScopedUnexported {
			idents = f.Idents
		}
		for _, fn := range f.Funcs {
			if fn.Exported || fn.Name == "main" || fn.Name == "init" || !fn.HasBody {
				continue
			}
			if fn.IsMethod && !(caps.SingleUsePrivateMethods && fn.Private) {
				continue
			}
			// A function referenced once but never called is passed as a
			// value, such as a check registered in a table: nothing to inline.
			if inlinable(fn) && idents[fn.Name] == 2 && called[fn.Name] {
				p.Report(fn.NameSpan, "%s is short and called from one place only: inline it", fn.Name)
			}
		}
	}
}

// calledNames returns the last name segment of every callee in files.
func calledNames(files []*vibekill.File) map[string]bool {
	out := map[string]bool{}
	for _, f := range files {
		for _, fn := range f.Funcs {
			for _, c := range fn.Calls {
				out[c.CalleeKey[strings.LastIndex(c.CalleeKey, ".")+1:]] = true
			}
		}
	}
	return out
}

func oneImplInterface(p *vibekill.Pass) {
	if p.Lang.Caps().RepoScopedInterfaces {
		checkInterfaces(p, code(p.Files), "in the repository")
		return
	}
	byDir := map[string][]*vibekill.File{}
	for _, f := range code(p.Files) {
		dir := filepath.Dir(f.Path)
		byDir[dir] = append(byDir[dir], f)
	}
	for _, dir := range slices.Sorted(maps.Keys(byDir)) {
		checkInterfaces(p, byDir[dir], "in the package")
	}
}

func checkInterfaces(p *vibekill.Pass, files []*vibekill.File, scope string) {
	methods, explicit := typeMethodsAndImpls(files)
	for _, f := range files {
		for _, t := range f.Types {
			if t.Kind != "interface" || len(t.Methods) == 0 {
				continue
			}
			implSet := map[string]bool{}
			for typ, ifaces := range explicit {
				if ifaces[t.Name] {
					implSet[typ] = true
				}
			}
			for typ, have := range methods {
				if typ != t.Name && hasAll(have, t.Methods) {
					implSet[typ] = true
				}
			}
			if len(implSet) == 1 {
				for impl := range implSet {
					p.Report(t.NameSpan, "interface %s has one implementation %s, %s: use the type unless callers need to swap it", t.Name, scope, impl)
				}
			}
		}
	}
}

// emptyTypeMethods reports empty types with methods, unless the methods from
// the type's own directory satisfy an interface anywhere in the run.
func emptyTypeMethods(p *vibekill.Pass) {
	files := code(p.Files)
	var ifaces [][]string
	byDir := map[string][]*vibekill.File{}
	for _, f := range files {
		dir := filepath.Dir(f.Path)
		byDir[dir] = append(byDir[dir], f)
		for _, t := range f.Types {
			if t.Kind == "interface" && len(t.Methods) > 0 {
				ifaces = append(ifaces, t.Methods)
			}
		}
	}
	for _, dir := range slices.Sorted(maps.Keys(byDir)) {
		methods, _ := typeMethodsAndImpls(byDir[dir])
		for _, f := range byDir[dir] {
			for _, t := range f.Types {
				if isNamespace(t, methods[t.Name], ifaces) {
					p.Report(t.NameSpan, "%s is an empty %s with methods: plain functions may do", t.Name, t.Kind)
				}
			}
		}
	}
}

// inlinable reports whether fn is short and has no branches.
func inlinable(fn *vibekill.Func) bool {
	return fn.StmtCount <= maxInlineStmts && fn.Lines <= maxInlineLines && fn.Complexity <= 1
}

// isNamespace reports whether t is an empty struct or class that has methods
// but neither extends nor implements anything, by name or by its methods.
func isNamespace(t *vibekill.Type, methods map[string]bool, ifaces [][]string) bool {
	if t.Kind != "struct" && t.Kind != "class" || len(methods) == 0 {
		return false
	}
	if len(t.Fields) > 0 || t.HasSuperclass || len(t.Implements) > 0 {
		return false
	}
	return !slices.ContainsFunc(ifaces, func(want []string) bool { return hasAll(methods, want) })
}

func literalConstructor(p *vibekill.Pass) {
	for _, f := range code(p.Files) {
		for _, fn := range f.Funcs {
			if fn.ReturnsLiteral {
				p.Report(fn.NameSpan, "%s only returns a struct literal: write the literal where it is used", fn.Name)
			}
		}
	}
}

func utilPackage(p *vibekill.Pass) {
	reported := map[string]bool{}
	for _, f := range code(p.Files) {
		switch name := f.PackageName; name {
		case "util", "utils", "helper", "helpers", "common", "misc":
			if p.Lang.Caps().PackageScoped {
				if reported[name] {
					continue
				}
				reported[name] = true
				p.Report(f.Span, "package name %s says nothing about its contents: move each part to the package it belongs to", name)
			} else {
				p.Report(f.Span, "module name %s says nothing about its contents: move each part to the module it belongs to", name)
			}
		}
	}
}

func code(files []*vibekill.File) []*vibekill.File {
	var out []*vibekill.File
	for _, f := range files {
		if !f.Test {
			out = append(out, f)
		}
	}
	return out
}

func typeMethodsAndImpls(files []*vibekill.File) (map[string]map[string]bool, map[string]map[string]bool) {
	explicit := map[string]map[string]bool{}
	for _, f := range files {
		for _, t := range f.Types {
			for _, iface := range t.Implements {
				if explicit[t.Name] == nil {
					explicit[t.Name] = map[string]bool{}
				}
				explicit[t.Name][iface] = true
			}
		}
	}
	return vibekill.MethodSets(files), explicit
}

func hasAll(have map[string]bool, want []string) bool {
	for _, m := range want {
		if !have[m] {
			return false
		}
	}
	return true
}
