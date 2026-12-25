# Checks

Each check finds one kind of problem. Its name has a group and a rule, such as `reuse/copied-func`.

A check has one of these levels:

- `error`: a finding fails the build.
- `hint`: a finding does not fail the build. It is shown with `-v` or `-diff`.
- `off`: the check does not run.

TypeScript and JavaScript are checked together as one language. This includes config files and scripts, such as `eslint.config.js`. These are not read:

- minified files (`*.min.js`), and JavaScript files next to a TypeScript file of the same name
- files with Flow types, which are skipped with a warning
- scripts in HTML files, and calls of `require` with a computed name

In Python:

- A docstring counts as the comment of its function, class or module. Without a docstring, a `#` comment above the function or class counts.
- A name is exported if it and its class and module have no leading underscore. If the module lists its names in `__all__`, only those are exported.
- Test files are `test_*.py`, `*_test.py`, `tests.py` and `conftest.py`.
- An import is looked up in the repository from the directory above the package, and then from each directory above that one and its `src`. Changes to `sys.path` are not known, and type stubs (`.pyi`) are not read.

The tables show the default levels. To change a level or a limit, see [Configuration](configuration.md).

With `-diff`, a finding is shown only if one of its lines was changed.

## Comments

| Check | Level | Reports |
|---|---|---|
| `comment/missing-on-package` | error | A Go package without a package comment, or with one in several files. |
| `comment/missing-on-file` | hint | A file without a comment that says what the file is about. |
| `comment/missing` | hint | A long, complex or exported function without a comment. |
| `comment/not-allowed` | error | A comment on code that is not exported, where the project allows none. Reports nothing by default. |
| `comment/in-function` | off | Any comment inside a function. |
| `comment/wrong-name` | hint | A comment that starts with the name of something else. |
| `comment/too-long` | error | Long comments inside functions. |
| `comment/too-many` | hint | Many comment lines for little code. |
| `comment/repeats-code` | error | A comment that only repeats the code, such as `// increment count` above `count++`. |
| `comment/divider` | error | A line or banner, such as `// ===== Helpers =====`. |

**`comment/missing-on-file`**: if the file has only one type, a comment above that type is enough. License headers do not count.

**`comment/missing`**: a small exported function needs no comment. In Go, exported types need one. Well-known methods such as `String` and `Close` do not, and neither do special methods such as `__init__` in Python.

**`comment/not-allowed`**: list what may have no comment if it is not exported:

```yaml
settings:
  comment/not-allowed:
    unexported: [func, field]
```

- `func` is a function or method. `field` is a field of a struct or class, but not of a TypeScript interface. A field of a type that is not exported is not exported either.
- Directives for compilers and tools, such as `//go:noinline` and `// @ts-ignore`, are allowed.
- The check does not read the comment. To keep a few comments, set the level to `hint` and [dismiss them](configuration.md#false-positives).
- `comment/missing` does not ask for a comment on what is listed, also if this check is off.

**`comment/in-function`**: turn this on if the names and the code should explain themselves. `comment/too-long` and `comment/too-many` are the milder choice, which allows short comments. While this check is on, those two, `comment/repeats-code` and `comment/divider` do not report the same comments again.

- Directives, docstrings and comments in test files are allowed.
- To keep a few comments, set the level to `hint` and [dismiss them](configuration.md#false-positives). A dismissal holds for one comment, until its first words change.

**`comment/wrong-name`**: this often happens when a function is renamed or moved. In Go, the comment of an exported name must start with that name.

**`comment/too-long`**: a single long comment is fine. The check reports long comments when at least half of the comments in the file are long. Comments above functions and types do not count.

## Code duplication

These checks compare each function with all other functions in the same language.

| Check | Level | Reports |
|---|---|---|
| `reuse/copied-func` | hint | A function that is a copy, or almost a copy, of another one. |
| `reuse/copied-block` | hint | Lines that also appear in another function, even with other names. |
| `reuse/similar-func` | hint | A function that calls mostly the same functions as another one. The two may do the same job. |
| `reuse/wrapper-bypass` | hint | A direct call to a function that the rest of the code calls through a wrapper. |

**`reuse/wrapper-bypass`**: a wrapper often adds logging, defaults or error handling. A direct call misses them.

## Code size

| Check | Level | Reports |
|---|---|---|
| `size/file` | hint | A file with more than 800 lines. |
| `size/type` | hint | A struct or class with more than 40 methods. |
| `size/func` | hint | A function with a cyclomatic complexity over 40. This number grows with each branch and loop. |

With `-diff`, these checks report only code that is over the limit and grew in the change.

## Code patterns

| Check | Level | Reports |
|---|---|---|
| `pattern/long-condition` | hint | A condition that joins more than 4 terms with `&&` or `\|\|`. Give it a name. |
| `pattern/param-clump` | hint | The same group of parameters in many functions. Use a struct. |
| `pattern/empty-args` | hint | A call that passes several `nil`, `null` or `undefined` arguments. |
| `pattern/one-impl-interface` | hint | An interface that only one type implements. |
| `pattern/empty-type-methods` | hint | A struct or class with methods and no fields, unless another type inherits from it or embeds it. Use plain functions. |
| `pattern/pass-through` | hint | A function that only calls another one with the same arguments. |
| `pattern/getter` | hint | A Go method `GetX` that only returns the field `X`. Name it `X`. |
| `pattern/literal-constructor` | hint | A Go function `newX` that only returns a struct literal. |
| `pattern/util-package` | hint | A package or file with a name that says nothing, such as `util` or `common`. |
| `pattern/single-use-func` | off | A short function that is called from one place. |

## Dependencies

| Check | Level | Reports |
|---|---|---|
| `dependency/cycle` | hint | Directories that depend on each other. |
| `dependency/rule` | error | An import that your [import rules](import-rules.md) do not allow. |
| `dependency/unlisted-dir` | hint | A directory that your import rules do not mention. |

**`dependency/cycle`**: the finding names the import to remove and suggests how. With `-diff`, it reports only cycles that are new or have grown. Go does not allow cycles between packages, so this check is mostly for the other languages.

The other two checks do nothing until you write import rules.

## Public API

| Check | Level | Reports |
|---|---|---|
| `api/new` | hint | A new exported name that no other package uses. |

This check runs only with `-diff`.

## Error handling

| Check | Level | Reports |
|---|---|---|
| `error/empty-catch` | hint | An empty `catch` in TypeScript, JavaScript or Java, or an `except Exception` in Python that only has `pass`. |
| `error/blank-err` | hint | An error that Go code ignores with `_ = err`. |
| `error/log-and-return` | hint | An error that is logged and also returned or thrown again. It is then logged more than once. |
| `error/failed-to` | hint | An error message that starts with "failed to". |
| `error/recover` | hint | A call to `recover()` in Go. Return an error if you can. |

**`error/failed-to`**: errors are often wrapped several times, and the message becomes "failed to load: failed to open: failed to read". Write what the code was doing, such as "open config".

**`error/empty-catch`**: in Python, `except KeyError: pass` is not reported, because it names the error that is expected.

## Suppressed linters and tests

| Check | Level | Reports |
|---|---|---|
| `bypass/nolint` | hint | A comment or annotation that turns off a linter, such as `//nolint`, `# noqa`, `eslint-disable`, `@ts-ignore` or `@SuppressWarnings`. |
| `bypass/skip-test` | hint | A skipped test, such as `t.Skip`, `it.skip`, `@Disabled` or `@pytest.mark.skip`. |
