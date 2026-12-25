# Checks

Each check finds one kind of problem. Its name has a group and a rule, such as `reuse/copied-func`.

A check has one of these levels:

- `error`: a finding fails the build.
- `hint`: a finding does not fail the build. It is shown with `-v` or `-diff`.
- `off`: the check does not run.

The tables show the default levels. [Configuration](configuration.md) shows how to change a level or a setting. The notes on [languages](#languages) say which files are read.

With `-diff`, a finding is shown only if one of its lines was changed.

## Comments

| Check | Level | Reports |
|---|---|---|
| `comment/missing-on-package` | error | A Go package without a package comment, or with one in several files. |
| `comment/missing-on-file` | hint | A file without a comment that says what the file is about. |
| `comment/missing` | hint | A function without a comment that is long, complex, or exported and not small. |
| `comment/not-allowed` | error | A comment on a function or field that is not exported. Reports nothing until you configure it. |
| `comment/wrong-name` | hint | A comment that starts with the name of something else. |
| `comment/too-long` | error | Long comments inside functions, if the file has several. |
| `comment/too-many` | hint | Many comment lines for little code. |
| `comment/repeats-code` | error | A comment that only repeats the code, such as `// increment count` above `count++`. |
| `comment/divider` | error | A line or banner, such as `// ===== Helpers =====`. |

**`comment/missing-on-file`**: if the file has only one type, a comment above that type is enough. License headers do not count.

**`comment/missing`**: a function needs a comment if it has 80 lines, a complexity of 20, or 8 lines and is exported. In Go, exported types need one too. Well-known methods such as `String` and `Close`, and special methods in Python such as `__init__`, need one only if they are long or complex.

**`comment/not-allowed`**: this bans comments on functions and fields that are not exported:

```yaml
checks:
  comment/not-allowed:
    unexported: [func, field]
```

- `func` is a function or method. `field` is a field of a struct or class, but not of a TypeScript interface.
- All fields of a type that is not exported count as not exported.
- Directives for compilers and tools, such as `//go:noinline` and `// @ts-ignore`, are allowed.
- The check cannot tell a useful comment from a useless one. To keep a few comments, set the level to `hint` and [dismiss them](configuration.md#false-positives).
- `comment/missing` does not ask for the comments that you ban here.

**`comment/wrong-name`**: this often happens when a function is renamed or moved. In Go, the comment of an exported name must start with that name.

**`comment/too-long`**: one or two long comments are fine. The check reports comments of more than 25 words if a file has at least three of them, and they are at least half of the comments inside its functions.

**`comment/too-many`**: a function may have one comment line for every four code lines, and always two. To allow no comments inside functions, set both limits to 0:

```yaml
checks:
  comment/too-many: {level: error, func: 0, free-lines: 0}
```

Directives and docstrings are still allowed. Test files are checked too. An [override](configuration.md#overrides) can leave them out.

## Code duplication

These checks compare each function with all other functions in the same language.

| Check | Level | Reports |
|---|---|---|
| `reuse/copied-func` | hint | A function that is a copy, or almost a copy, of another one. |
| `reuse/copied-block` | hint | Lines that also appear in another function, even with other names. |
| `reuse/similar-func` | hint | A function that calls mostly the same functions as another one. The two may do the same job. |
| `reuse/wrapper-bypass` | hint | A direct call to a function that the rest of the code calls through a wrapper. |

**`reuse/wrapper-bypass`**: for example, most of the code calls `fetchJSON`, which calls `fetch` and handles its errors. A direct call of `fetch` misses the error handling.

## Code size

| Check | Level | Reports |
|---|---|---|
| `size/file` | hint | A file with more than 800 lines. |
| `size/type` | hint | A struct or class with more than 40 methods. |
| `size/func` | hint | A function with a cyclomatic complexity over 40. The complexity grows with each branch and loop. |

With `-diff`, these checks report only code that is over the limit and grew in the change.

## Code patterns

| Check | Level | Reports |
|---|---|---|
| `pattern/long-condition` | hint | A condition that joins more than 4 terms with `&&` or `\|\|`. Give it a name. |
| `pattern/param-clump` | hint | Four or more parameter types that at least five functions share. Put them in one type. |
| `pattern/empty-args` | hint | A call with two or more `nil`, `null` or `undefined` among at least five arguments. |
| `pattern/one-impl-interface` | hint | An interface that only one type implements. |
| `pattern/empty-type-methods` | hint | A struct or class with methods and no fields, unless it implements an interface or another type builds on it. Use plain functions. |
| `pattern/pass-through` | hint | A function that only calls another one with the same arguments. |
| `pattern/getter` | hint | A Go method `GetX` that only returns the field `X`. Name it `X`. |
| `pattern/literal-constructor` | hint | A Go function `newX` that only returns a literal, such as `T{name: "x"}`. |
| `pattern/util-package` | hint | A package or module with a name that says nothing, such as `util` or `common`. |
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
| `api/new` | hint | A new exported name that no other package uses, in a package that others import. |

This check runs only with `-diff`.

## Error handling

| Check | Level | Reports |
|---|---|---|
| `error/empty-catch` | hint | An empty `catch` in TypeScript, JavaScript or Java, or an `except Exception` in Python that only has `pass`. |
| `error/blank-err` | hint | An error that Go code ignores with `_ = err`. |
| `error/log-and-return` | hint | An error that is logged and also returned or thrown again, so the caller may log it a second time. |
| `error/failed-to` | hint | An error message that starts with "failed to". |
| `error/recover` | hint | A call of `recover()` in Go. Return an error if you can. |

**`error/failed-to`**: errors are often wrapped several times, and the message becomes "failed to load: failed to open: failed to read". Write what the code was doing, such as "open config".

**`error/empty-catch`**: in Python, `except KeyError: pass` is not reported, because it names the error that is expected.

## Suppressed linters and tests

| Check | Level | Reports |
|---|---|---|
| `bypass/nolint` | hint | A comment or annotation that turns off a linter, such as `//nolint`, `# noqa`, `eslint-disable`, `@ts-ignore` or `@SuppressWarnings`. |
| `bypass/skip-test` | hint | A skipped test, such as `t.Skip`, `it.skip`, `@Disabled` or `@pytest.mark.skip`. |

## Languages

### TypeScript and JavaScript

They are checked together as one language, including config files and scripts such as `eslint.config.js`. These are not read:

- minified files (`*.min.js`)
- a JavaScript file next to a TypeScript file of the same name
- files with Flow types, which are skipped with a warning
- scripts in HTML files
- calls of `require` with a computed name

### Python

- A docstring counts as the comment of its function, class or module. Without one, a `#` comment above the function or class counts.
- A name is exported if it, its class and its module have no leading underscore. If the module has `__all__`, only the names in it are exported.
- Test files are `test_*.py`, `*_test.py`, `tests.py` and `conftest.py`.
- `import shop.cart` finds `shop/cart.py` in a directory above the importing file, or in the `src` of one. Changes to `sys.path` are not known, and type stubs (`.pyi`) are not read.
