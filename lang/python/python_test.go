package python_test

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/tsaarni/vibekill"
	"github.com/tsaarni/vibekill/check/comments"
	"github.com/tsaarni/vibekill/check/patterns"
	"github.com/tsaarni/vibekill/check/reuse"
	"github.com/tsaarni/vibekill/lang/python"
)

func parse(t *testing.T, path, src string) *vibekill.File {
	t.Helper()
	f, err := python.New().Parse(path, []byte(src), &vibekill.ParseContext{Data: map[string]any{}})
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func check(t *testing.T, got, want []string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// TestDefinitions checks which functions, classes and fields are found, which
// of them are exported, and what documents them.
func TestDefinitions(t *testing.T) {
	src := `"""About the module."""
import enum

# Opens a door.
@cached
def open_door(key, *, force: bool = False): ...

def _shut(): "Shuts it."

if enum:
    def late(): ...

@overload
def walk(a: int): ...
def walk(a): return step(a)

class Door(Base):
    """A door."""
    size = 1  # In meters.
    def __init__(self, a):
        self.key, self._code = a, 1
        self.lock.state = 2
    @property
    def name(self): return self.key
    def _hide(self): ...
    class Meta: ...

class _Private:
    def run(self): ...
`
	describe := func(f *vibekill.File) []string {
		var got []string
		doc := func(cg *vibekill.CommentGroup) string {
			if cg == nil {
				return ""
			}
			return " " + cg.Text
		}
		for _, fn := range f.Funcs {
			got = append(got, fmt.Sprintf("func %s %v %v%s", fn.DeclName, fn.Exported, fn.Params, doc(fn.Doc)))
		}
		for _, typ := range f.Types {
			got = append(got, fmt.Sprintf("class %s %v%s", typ.Name, typ.Exported, doc(typ.Doc)))
			for _, field := range typ.Fields {
				got = append(got, fmt.Sprintf("field %s %v", field.Name, field.Exported))
			}
		}
		return got
	}
	check(t, describe(parse(t, "/r/a.py", src)), []string{
		"func open_door true [key force] Opens a door.",
		"func _shut false [] Shuts it.",
		"func late true []",
		"func walk true [a]",
		"func Door.__init__ true [a]",
		"func Door.name true []",
		"func Door._hide false []",
		"func _Private.run false []",
		"class Door.Meta true",
		"class Door true A door.",
		"field size true", "field key true", "field _code false",
		"class _Private false",
	})

	for path, want := range map[string]string{
		"/r/a.py":      "func f true []",
		"/r/_a.py":     "func f false []",
		"/r/test_a.py": "func f false []",
	} {
		check(t, describe(parse(t, path, "def f(): ...\n")), []string{want})
	}
	for list, want := range map[string]string{
		`__all__ = ["g"]`:                    "func f false []",
		`__all__ = ("f",)`:                   "func f true []",
		"__all__ = ['g']\n__all__ += others": "func f true []",
	} {
		check(t, describe(parse(t, "/r/a.py", list+"\ndef f(): ...\n")), []string{want})
	}
}

// TestDocstring checks that a docstring changes nothing that the size and reuse
// checks measure.
func TestDocstring(t *testing.T) {
	facts := func(doc string) string {
		fn := parse(t, "/r/a.py", "def f(a):\n"+doc+"    if a and b:\n        return g(a)\n").Funcs[0]
		var code []string
		for _, tok := range fn.Code {
			code = append(code, tok.Text)
		}
		return fmt.Sprint(fn.Tokens, code, fn.StmtCount, fn.Complexity, len(fn.CodeLines), len(fn.Comments), len(fn.Blocks[0].Stmts))
	}
	if got, want := facts("    \"\"\"Does it.\n\n    Args:\n        a: The a.\n    \"\"\"\n"), facts(""); got != want {
		t.Errorf("with a docstring %s, without %s", got, want)
	}
}

// TestBodyComments checks that the comments before the first statement and after
// the last one belong to the function, and that docstrings do not.
func TestBodyComments(t *testing.T) {
	f := parse(t, "/r/a.py", `
class C:
    # Above f.
    def f(self, a):  # After the colon.

        # First.
        def g():
            """Doc of g."""
        return g  # After return.

        # Last.

    # In the class.
    def h(self): return 1
    # At the end of the class.
`)
	var got []string
	for _, fn := range f.Funcs {
		for _, cg := range fn.Comments {
			got = append(got, fn.Name+": "+cg.Text)
		}
	}
	check(t, got, []string{"f: After the colon.", "f: First.", "f: After return.", "f: Last."})
}

func TestImports(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	src := `import json, os.path as p
import logging, _thread, _pytest
import yaml.nodes
import shop.cart
from shop import cart as c, total
from . import tools
from ..shop.tools import *
from .gone import x

def f(json):
    from shop.cart import add
    p.join(); shop.cart.count(); c.clear(); total(); add(); json.loads(); print(); local()
    return [local.x() for local in tools.names()]
`
	files := map[string]string{
		".git":                 "",
		"src/shop/__init__.py": "",
		"src/shop/a.py":        src,
		"src/shop/cart.py":     "",
		"src/shop/tools.py":    "",
		"src/shop/logging.py":  "",
		"tests/test_a.py":      "import shop.cart\nimport helper\nimport logging\n",
		"tests/helper.py":      "",
	}
	for name, text := range files {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	short := func(s string) string { return strings.ReplaceAll(s, filepath.Join(dir, "src")+"/", "") }
	imports := func(f *vibekill.File) []string {
		var got []string
		for _, im := range f.Imports {
			got = append(got, strings.TrimSpace(short(im.ModulePath)+" "+im.ImportedName+" "+im.Library))
		}
		return got
	}

	f := parse(t, filepath.Join(dir, "src/shop/a.py"), src)
	check(t, imports(f), []string{
		"json  std", "os.path  std", "logging  std", "_thread  std", "_pytest  _pytest", "yaml.nodes  yaml", "shop/cart", "shop/cart", "shop total",
		"shop/tools", "shop/tools *", "shop/gone x", "shop/cart add",
	})
	var used, calls []string
	for _, ref := range f.UsedExports {
		used = append(used, short(ref.ModulePath)+"."+ref.Name)
	}
	check(t, used, []string{"shop.total", "shop/tools.*", "shop/gone.x", "shop/cart.add", "os.path.join", "shop/cart.count", "shop/cart.clear", "shop/tools.names"})
	for _, c := range f.Funcs[0].Calls {
		calls = append(calls, short(c.CalleeKey))
	}
	check(t, calls, []string{"os.path.join", "shop/cart.count", "shop/cart.clear", "shop.total", "shop/cart.add", ".loads", "shop/a.local", ".x", "shop/tools.names"})

	f = parse(t, filepath.Join(dir, "tests/test_a.py"), files["tests/test_a.py"])
	check(t, imports(f), []string{"shop/cart", dir + "/tests/helper", "logging  std"})
}

func TestGenerated(t *testing.T) {
	for src, want := range map[string]bool{
		"#!/usr/bin/env python\n# Generated by the protocol buffer compiler.  DO NOT EDIT!\nx = 1\n": true,
		"x = 1\n# @generated\n":  false,
		"// @generated\nx = 1\n": false,
	} {
		if got := python.New().Generated([]byte(src)); got != want {
			t.Errorf("Generated(%q) = %v, want %v", src, got, want)
		}
	}
}

func TestFindings(t *testing.T) {
	dir := t.TempDir()
	for name, src := range map[string]string{
		"__init__.py": "",
		"a.py": `#!/usr/bin/env python
"""Shows what the checks report in Python.

Notes
-----
An underline in a docstring is not a divider.
"""

# ------ Helpers ------

def set_name(name):
    """Sets the name."""
    # increment the count
    count += 1
    return other(name)

def forward(a, b):
    return other(a, b)

def keep(a, b=None):
    return other(a, b)

def _load(path):
    try:
        read(path)
    except KeyError:
        pass
    except (OSError, ValueError) as e:
        logger.error("no file")
        raise
    except Exception as e:
        pass  # noqa: S110
    except:
        ...
    if path and not a or (b and c) and d:
        raise LoadError(f"failed to load {path}") from None
    match path:
        case 1: ...
        case _: ...

class Tools:
    def run(self): ...

class Context:
    def __enter__(self): ...

class Red:
    name = "red"
    def __eq__(self, other):
        return isinstance(other, Red) and (self.name, self.size, self.tone) == (other.name, other.size, other.tone)

class Blue:
    name = "blue"
    def __eq__(self, other):
        return isinstance(other, Red) and (self.name, self.size, self.tone) == (other.name, other.size, other.tone)
`,
		"copy.py": `"""Has a loop that is written twice."""
def _first(lines, out, seen, total, size):
    for line in lines:
        if line.startswith("a"):
            out.append(line.strip().lower())
        elif line.startswith("b"):
            out.append(line.strip().upper())
        total = total + len(line) * 2 + len(out) * 3 + size
        seen[line] = total
    print(1)
def _second(lines, out, seen, total, size):
    send(size)
    for line in lines:
        if line.startswith("a"):
            out.append(line.strip().lower())
        elif line.startswith("b"):
            out.append(line.strip().upper())
        total = total + len(line) * 2 + len(out) * 3 + size
        seen[line] = total
    return total
`,
		"test_a.py": `@pytest.mark.skip(reason="later")
def test_a():
    """set_name is not called."""

@pytest.mark.skipif(windows, reason="no fork")
def test_b(): ...
`,
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	checks := slices.Concat(commentChecks(comments.Default()), patterns.Checks(patterns.Default()), reuse.Checks(reuse.Default()))
	r, err := vibekill.Run([]string{dir}, []vibekill.Language{python.New()}, checks, nil)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, f := range r.Findings {
		got = append(got, fmt.Sprintf("%s:%d %s", filepath.Base(f.Pos.File), f.Pos.Line, f.Check))
	}
	check(t, got, []string{
		"a.py:9 comment/divider",
		"a.py:12 comment/repeats-code",
		"a.py:13 comment/repeats-code",
		"a.py:17 pattern/pass-through",
		"a.py:28 error/log-and-return",
		"a.py:31 error/empty-catch",
		"a.py:32 bypass/nolint",
		"a.py:33 error/empty-catch",
		"a.py:35 pattern/long-condition",
		"a.py:36 error/failed-to",
		"a.py:41 pattern/empty-type-methods",
		"copy.py:2 reuse/similar-func",
		"copy.py:3 reuse/copied-block",
		"copy.py:13 reuse/copied-block",
		"copy.py:13 reuse/similar-func",
		"test_a.py:1 bypass/skip-test",
	})
}

// commentChecks returns the comment checks without comment/in-function, which
// replaces the findings of the others inside functions.
func commentChecks(cfg comments.Config) []vibekill.Check {
	return slices.DeleteFunc(comments.Checks(cfg), func(c vibekill.Check) bool { return c.Name == "comment/in-function" })
}
