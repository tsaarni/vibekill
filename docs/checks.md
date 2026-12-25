# Checks

Each check finds one kind of problem. The name of a check consists of a group and a rule, for example `reuse/copied`.

A check has one of these levels:

- `error`: a finding fails the build.
- `hint`: a finding does not fail the build. It is shown with `-v` or `-diff`.
- `off`: the check does not run.

The default levels are listed in the tables below. Levels and settings can be changed in the [configuration](configuration.md).

The "Reads" column lists the languages that are supported by the check. TypeScript includes JavaScript. The files that are read are described in [Languages](#languages).

With `-diff`, a finding is only shown if one of its lines was changed.

## Comments

| Check | Level | Reads | Reports |
|---|---|---|---|
| `comment/missing-on-package` | error | Go | A package without a package comment, or with one in several files. |
| `comment/missing-on-file` | hint | all code | A file without a comment that says what the file is about. |
| `comment/missing` | hint | all code | A function without a comment that is long, complex, or exported and not small. |
| `comment/not-allowed` | error | all code | A comment on a function or field that is not exported. Reports nothing until it is configured. |
| `comment/wrong-name` | hint | all code | A comment that starts with a wrong name. |
| `comment/too-long` | error | all code | Long comments inside functions, if the file has several. |
| `comment/too-many` | hint | all code | Many comment lines for little code. |
| `comment/adds-nothing` | error | all code | A comment that only repeats the code, such as `// increment count` above `count++`, or a line or banner, such as `// ===== Helpers =====`. |

**`comment/missing-on-file`**: if the file has only one type, a comment above that type is enough. License headers are not counted as comments.

**`comment/missing`**: a function needs a comment if it has 80 lines, a complexity of 20, or 8 lines and is exported. In Go, exported types need one too. Well-known methods such as `String` and `Close`, and special methods in Python such as `__init__`, only need one if they are long or complex.

**`comment/not-allowed`**: comments on functions and fields that are not exported can be forbidden:

```yaml
checks:
  comment/not-allowed:
    unexported: [func, field]
```

- `func` is a function or method. `field` is a field of a struct or class, but not of a TypeScript interface.
- If a type is not exported, its fields are not exported either.
- Directives for compilers and tools, such as `//go:noinline` and `// @ts-ignore`, are allowed.
- Useful comments are reported too, because the check does not understand the text. If some comments are kept, the level can be set to `hint` and the findings can be [dismissed](configuration.md#false-positives).
- Comments that are forbidden here are not required by `comment/missing`.

**`comment/wrong-name`**: this often happens when a function is renamed or moved. In Go, the comment of an exported name must start with that name.

**`comment/too-long`**: one or two long comments are allowed. Comments with more than 25 words are reported if there are at least three of them in the file, and they make up at least half of the comments inside its functions.

**`comment/too-many`**: one comment line is allowed for every four lines of code. Two comment lines are always allowed. Comments inside functions are forbidden completely when both limits are set to 0:

```yaml
checks:
  comment/too-many: {level: error, func: 0, free-lines: 0}
```

Directives and docstrings are still allowed. Test files are checked too, but they can be excluded with an [override](configuration.md#overrides).

## Code duplication

Each function is compared with all other functions in the same language.

| Check | Level | Reads | Reports |
|---|---|---|---|
| `reuse/copied` | hint | all code | A function that is a copy, or almost a copy, of another one. Also lines that appear in another function, even with other names. |
| `reuse/similar-func` | hint | all code | A function that calls mostly the same functions as another one. The two may do the same job. |
| `reuse/wrapper-bypass` | hint | all code | A direct call to a function that the rest of the code calls through a wrapper. |

**`reuse/copied`**: copied lines are reported if they have at least 60 tokens and 5 lines. With `tokens: 0`, only copies of whole functions are reported.

**`reuse/wrapper-bypass`**: for example, `fetchJSON` calls `fetch` and handles its errors, and most of the code uses `fetchJSON`. If `fetch` is called directly, the errors are not handled.

## Code size

| Check | Level | Reads | Reports |
|---|---|---|---|
| `size/too-big` | hint | all code | A file with more than 800 lines, a struct or class with more than 40 methods, or a function with a cyclomatic complexity over 40. The complexity grows with each branch and loop. |

With `-diff`, code is only reported if it is over the limit and the change made it larger.

Each limit has its own setting. A limit is turned off with 0:

```yaml
checks:
  size/too-big: {file-lines: 1000, type-methods: 0, func-complexity: 20}
```

## Code patterns

| Check | Level | Reads | Reports |
|---|---|---|---|
| `pattern/long-condition` | hint | all code | A condition that joins more than 4 terms with `&&` or `\|\|`. It should be given a name. |
| `pattern/param-clump` | hint | all code | Four or more parameter types that are shared by at least five functions. They can be combined into one type. |
| `pattern/empty-args` | hint | all code | A call with two or more `nil`, `null`, `undefined` or `None` among at least five arguments. |
| `pattern/one-impl-interface` | hint | Go, TypeScript and Java | An interface that only one type implements. |
| `pattern/empty-type-methods` | hint | all code | A struct or class with methods and no fields, unless it implements an interface or another type builds on it. Plain functions are enough. |
| `pattern/pass-through` | hint | all code | A function that only calls another one with the same arguments. |
| `pattern/getter` | hint | Go | A method `GetX` that only returns the field `X`. It should be named `X`. |
| `pattern/literal-constructor` | hint | Go | A function `newX` that only returns a literal, such as `T{name: "x"}`. |
| `pattern/util-package` | hint | all code | A package or module with a name that is too general, such as `util` or `common`. |
| `pattern/single-use-func` | off | all code | A short function that is called from one place. |

## Dependencies

| Check | Level | Reads | Reports |
|---|---|---|---|
| `dependency/cycle` | hint | all code | Directories that depend on each other. |
| `dependency/rule` | error | all code | An import that is not allowed by the [import rules](import-rules.md). |
| `dependency/unlisted-dir` | hint | all code | A directory that is missing from the import rules. |

**`dependency/cycle`**: the finding shows which import should be removed and suggests how to do it. With `-diff`, only new cycles and cycles that have grown are reported. Cycles between packages are not allowed in Go, so this check is mostly useful for other languages.

The other two checks are only used when import rules are configured.

## Public API

| Check | Level | Reads | Reports |
|---|---|---|---|
| `api/new` | hint | all code | A new exported name that no other package uses, in a package that others import. |

This check is only run with `-diff`.

## Error handling

| Check | Level | Reads | Reports |
|---|---|---|---|
| `error/ignored` | hint | all code | An error that is ignored: `_ = err` in Go, an empty `catch`, or an `except Exception` that only has `pass`. |
| `error/log-and-return` | hint | all code | An error that is logged and also returned or thrown again, so the caller may log it a second time. |
| `error/failed-to` | hint | all code | An error message that starts with "failed to". |
| `error/recover` | hint | Go | A call to `recover()`. An error should be returned instead, if possible. |

**`error/failed-to`**: errors are often wrapped several times, which leads to messages such as "failed to load: failed to open: failed to read". A short description of the operation is enough, for example "open config".

**`error/ignored`**: in Python, `except KeyError: pass` is not reported, because the expected error is named.

## Suppressed linters and tests

| Check | Level | Reads | Reports |
|---|---|---|---|
| `bypass/nolint` | hint | all code | A comment or annotation that turns off a linter, such as `//nolint`, `# noqa`, `eslint-disable`, `@ts-ignore` or `@SuppressWarnings`. |
| `bypass/skip-test` | hint | all code | A skipped test, such as `t.Skip`, `it.skip`, `@Disabled` or `@pytest.mark.skip`. |

## Documents

| Check | Level | Reads | Reports |
|---|---|---|---|
| `doc/broken-link` | hint | Markdown | A link to a file or heading that does not exist. |

**`doc/broken-link`**: links and images are checked in `.md` files, but not in `.mdx` files or HTML tags. Web addresses are not checked.

- Paths are relative to the directory of the file. A path that starts with `/` is relative to the root of the repository.
- Paths are case-sensitive, as on GitHub. This is also true on computers where file names are not case-sensitive.
- Links to headings are written as on GitHub, for example `#exit-codes` for "Exit codes".
- With `-diff`, links on changed lines are reported, and also all links to files that were deleted or renamed in the change. Links to renamed headings are only found reliably without `-diff`.

If a website is generated from the files, the links may not be file paths. The check can be turned off for those files:

```yaml
overrides:
  - paths: [site]
    checks: {doc/broken-link: off}
```

## Languages

### TypeScript and JavaScript

TypeScript and JavaScript are checked together as one language. Config files and scripts such as `eslint.config.js` are included. The following are not read:

- minified files (`*.min.js`)
- a JavaScript file next to a TypeScript file of the same name
- files with Flow types, which are skipped with a warning
- scripts in HTML files
- calls of `require` with a computed name

### Markdown

Both `.md` and `.mdx` files are read. Directories that start with a dot, such as `.github`, are included. Markdown files and the code blocks in them are not read by the checks for code. Generated files are skipped if they start with an HTML comment that says they were generated.

### Python

- A docstring is used as the comment of a function, class or module. If a function or class has no docstring, the `#` comment above it is used.
- A name is exported if it, its class and its module have no leading underscore. If the module has `__all__`, only the names in it are exported.
- Test files are `test_*.py`, `*_test.py`, `tests.py` and `conftest.py`.
- For `import shop.cart`, the file `shop/cart.py` is searched for in the directories above the importing file, and in their `src` directories. Changes to `sys.path` are not detected, and type stubs (`.pyi`) are not read.
