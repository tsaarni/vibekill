// This file finds the modules that import statements name, and the names that
// they bring into a file.

package python

import (
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/odvcencio/gotreesitter"

	"github.com/tsaarni/vibekill"
	"github.com/tsaarni/vibekill/lang/internal/treesitter"
)

// importIndex holds what the imports of a file bring into scope: the functions,
// classes and values with their module, such as join with os.path.join, and the
// modules with their path, such as np with numpy.
type importIndex struct {
	named   map[string]string
	modules map[string]string
}

// modules finds the files of modules, and remembers which files exist.
type modules struct {
	files map[string]bool
	dirs  map[string]string
}

func (m *modules) isFile(name string) bool {
	found, ok := m.files[name]
	if !ok {
		_, err := os.Stat(name)
		found = err == nil
		m.files[name] = found
	}
	return found
}

func (m *modules) isModule(path string) bool {
	return m.isFile(path+".py") || m.isFile(filepath.Join(path, "__init__.py"))
}

func (m *modules) realDir(file string) string {
	dir := filepath.Dir(file)
	real, ok := m.dirs[dir]
	if !ok {
		real, _ = filepath.Abs(dir)
		if r, err := filepath.EvalSymlinks(real); err == nil {
			real = r
		}
		m.dirs[dir] = real
	}
	return real
}

func (m *modules) pathOf(file string) string {
	if filepath.Base(file) == "__init__.py" {
		return m.realDir(file)
	}
	return filepath.Join(m.realDir(file), strings.TrimSuffix(filepath.Base(file), ".py"))
}

func (m *modules) importRoot(dir string) string {
	for m.isFile(filepath.Join(dir, "__init__.py")) && filepath.Dir(dir) != dir {
		dir = filepath.Dir(dir)
	}
	return dir
}

func (m *modules) private(module string) bool {
	rel, _ := filepath.Rel(m.importRoot(filepath.Dir(module)), module)
	return slices.ContainsFunc(strings.Split(filepath.ToSlash(rel), "/"), isPrivate)
}

func (m *modules) find(name, file string) string {
	rel := filepath.FromSlash(strings.ReplaceAll(name, ".", "/"))
	// Python looks in the directory above the package first.
	dir := m.importRoot(m.realDir(file))
	if path := filepath.Join(dir, rel); m.isModule(path) {
		return path
	}
	if library(name) == "std" {
		return ""
	}
	// The tests of a project find its packages in a directory above them or in
	// its src.
	for ; ; dir = filepath.Dir(dir) {
		for _, path := range []string{filepath.Join(dir, rel), filepath.Join(dir, "src", rel)} {
			if m.isModule(path) {
				return path
			}
		}
		if filepath.Dir(dir) == dir || m.isFile(filepath.Join(dir, ".git")) {
			return ""
		}
	}
}

func (p *parser) collectImports(root *gotreesitter.Node) {
	treesitter.Walk(root, func(n *gotreesitter.Node) bool {
		switch n.Type(pyLang) {
		case "import_statement":
			for _, c := range grammar.Named(n) {
				name, alias := p.importedName(c)
				path := p.modules.find(name, p.path)
				if path == "" {
					path = name
				}
				p.addModule(path, name, alias, c)
				if first, _, dotted := strings.Cut(name, "."); dotted && alias == name {
					// The statement import os.path also binds os.
					if top := p.modules.find(first, p.path); top != "" {
						p.imports.modules[first] = top
					} else {
						p.imports.modules[first] = first
					}
				}
			}
			return false
		case "import_from_statement":
			p.collectFrom(n)
			return false
		}
		return true
	})
}

func (p *parser) importedName(n *gotreesitter.Node) (name, alias string) {
	if n.Type(pyLang) == "aliased_import" {
		return p.field(n, "name").Text(p.src), p.field(n, "alias").Text(p.src)
	}
	return n.Text(p.src), n.Text(p.src)
}

func (p *parser) collectFrom(stmt *gotreesitter.Node) {
	from := p.field(stmt, "module_name")
	module := from.Text(p.src)
	find := func(name string) string { return p.modules.find(name, p.path) }
	if from.Type(pyLang) == "relative_import" {
		rest := strings.TrimLeft(module, ".")
		dir := p.modules.realDir(p.path)
		for range len(module) - len(rest) - 1 {
			dir = filepath.Dir(dir)
		}
		find = func(name string) string {
			return filepath.Join(dir, filepath.FromSlash(strings.ReplaceAll(strings.TrimLeft(name, "."), ".", "/")))
		}
	}
	path := find(module)
	if path == "" {
		path = module
	}
	for _, c := range grammar.Named(stmt) {
		if c == from || c.StartByte() == from.StartByte() {
			continue
		}
		if c.Type(pyLang) == "wildcard_import" {
			p.addImport(vibekill.Import{ModulePath: path, ImportedName: "*", IsNamespace: true, Span: treesitter.Span(p.path, c)})
			p.use(path, "*", c)
			continue
		}
		name, alias := p.importedName(c)
		if sub := find(module + "." + name); sub != "" && p.modules.isModule(sub) {
			p.addModule(sub, name, alias, c)
			continue
		}
		p.imports.named[alias] = path + "." + name
		p.addImport(vibekill.Import{ModulePath: path, LocalName: alias, ImportedName: name, Span: treesitter.Span(p.path, c)})
		p.use(path, name, c)
	}
}

func (p *parser) addModule(path, name, alias string, n *gotreesitter.Node) {
	p.imports.modules[alias] = path
	p.addImport(vibekill.Import{ModulePath: path, LocalName: alias, IsNamespace: true, Span: treesitter.Span(p.path, n)})
}

func (p *parser) addImport(im vibekill.Import) {
	if !filepath.IsAbs(im.ModulePath) {
		im.Library = library(im.ModulePath)
	}
	p.f.Imports = append(p.f.Imports, im)
}

func (p *parser) use(path, name string, n *gotreesitter.Node) {
	p.f.UsedExports = append(p.f.UsedExports, vibekill.ExportRef{ModulePath: path, Name: name, Span: treesitter.Span(p.path, n)})
}

func (p *parser) collectModuleRefs(root *gotreesitter.Node) {
	walkScoped(root, p.src, &treesitter.Scope{}, func(n *gotreesitter.Node, sc *treesitter.Scope) {
		// In shop.cart.add, the name cart is a module and not a name of shop.
		if n.Type(pyLang) == "attribute" && p.moduleOf(n, sc) == "" {
			if path := p.moduleOf(p.field(n, "object"), sc); path != "" {
				p.use(path, p.field(n, "attribute").Text(p.src), n)
			}
		}
	})
}

func (p *parser) moduleOf(n *gotreesitter.Node, sc *treesitter.Scope) string {
	name := n.Text(p.src)
	if first, _, _ := strings.Cut(name, "."); sc.Has(first) {
		return ""
	}
	return p.imports.modules[name]
}

func library(module string) string {
	first, _, _ := strings.Cut(module, ".")
	if stdlib[first] {
		return "std"
	}
	return first
}

// stdlib holds the modules of the standard library of Python 3.15 that code
// imports. This command printed those without an underscore:
//
//	python3 -c 'import sys; print(*sorted(n for n in sys.stdlib_module_names if n[0] != "_"))'
var stdlib = treesitter.Set(strings.Fields(`
	__future__ __main__ _thread abc annotationlib antigravity argparse array ast asyncio atexit base64 bdb
	binascii bisect builtins bz2 cProfile calendar cmath cmd code codecs codeop
	collections colorsys compileall compression concurrent configparser
	contextlib contextvars copy copyreg csv ctypes curses dataclasses datetime
	dbm decimal difflib dis doctest email encodings ensurepip enum errno
	faulthandler fcntl filecmp fileinput fnmatch fractions ftplib functools gc
	genericpath getopt getpass gettext glob graphlib grp gzip hashlib heapq
	hmac html http idlelib imaplib importlib inspect io ipaddress itertools
	json keyword linecache locale logging lzma mailbox marshal math mimetypes
	mmap modulefinder msvcrt multiprocessing netrc nt ntpath nturl2path numbers
	opcode operator optparse os pathlib pdb pickle pickletools pkgutil platform
	plistlib poplib posix posixpath pprint profile profiling pstats pty pwd
	py_compile pyclbr pydoc pydoc_data pyexpat queue quopri random re readline
	reprlib resource rlcompleter runpy sched secrets select selectors shelve
	shlex shutil signal site smtplib socket socketserver sqlite3 ssl stat
	statistics string stringprep struct subprocess symtable sys sysconfig
	syslog tabnanny tarfile tempfile termios textwrap this threading time
	timeit tkinter token tokenize tomllib trace traceback tracemalloc tty
	turtle turtledemo types typing unicodedata unittest urllib uuid venv
	warnings wave weakref webbrowser winreg winsound wsgiref xml xmlrpc zipapp
	zipfile zipimport zlib zoneinfo
`)...)
