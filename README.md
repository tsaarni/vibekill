# vibekill

`vibekill` is a build check for vibe coding. It guides the coding agent to make better decisions and to refactor the code. The tool checks the changed lines and shows where the code can be made better. Each finding tells the agent what to change, and a short prompt after the findings tells it how to act on them. Go, TypeScript (also TSX) and Java are supported, also together in one repository. The code is parsed with Tree-sitter ([`gotreesitter`](https://github.com/odvcencio/gotreesitter)).

## Example

For [the example code](cmd/vibekill/testdata/example), `vibekill -v` prints:

```text
net/flow.go:12:3: error: comment has 30 words, max 25; 3 of 4 code comments in this file are long: shorten them (comment-length)
net/flow.go:15:2: error: comment has 28 words, max 25; 3 of 4 code comments in this file are long: shorten them (comment-length)
net/flow.go:17:2: error: comment has 26 words, max 25; 3 of 4 code comments in this file are long: shorten them (comment-length)

net/addr.go:6:1: hint: addrPort looks like Flow at net/flow.go:8 (1.00, both call .Unmap, netip.AddrFromSlice, netip.AddrPortFrom): reuse it if it does the same (similar-func)
net/flow.go:8:1: hint: Flow has 4 comment lines for 6 code lines (0.67), max 0.25: comment only what the code cannot say (comment-density)
net/flow.go:8:1: hint: Flow looks like addrPort at net/addr.go:6 (1.00, both call .Unmap, netip.AddrFromSlice, netip.AddrPortFrom): reuse it if it does the same (similar-func)
web/app.ts:6:5: hint: catch block swallows error without handling it: handle it or rethrow it (empty-catch)

Checked 5 functions, not counting tests.
  check                  findings  setting
  comment-length                3  error    FAILED
  comment-density               1  hint
  empty-catch                   1  hint
  similar-func                  2  hint

How to act on these findings:
- Errors: fix them.
- Hints may be false positives: change the code where it makes it better.
- Where a hint is wrong, record a judgment with its position and why the
  code is right here ("too much work" is not a reason):
    vibekill -judge path/file.go:42:similar-func -reason "..."
vibekill -v checks the whole tree, hints included.
```
## Usage

The tool is run in a git repository. `-diff` checks only the changes that are not committed. `-v` checks all files and also shows the hints:

```sh
go run github.com/tsaarni/vibekill/cmd/vibekill@latest -diff
```

### In the build

`vibekill -diff` is added to the lint step of the build. After the findings, a short prompt is printed. The prompt tells the agent what to do with the findings (see the end of the output above). The prompt is set with `prompt` in `.vibekill.yaml`. With `prompt: ""`, no prompt is printed.

### Judging hints

A hint that is wrong (a false positive) is recorded with `-judge`:

```sh
vibekill -judge net/addr.go:6:similar-func -reason "parses a flow key, not an address"
```

The judgment is added to `.vibekill-judged` as one line. The file can be committed with the change, so that reviewers can read the judgments in the pull request. Each line has the check, the file, the function, what else the hint is about, and the reason:

```text
similar-func	net/addr.go	addrPort	net/flow.go:Flow	parses a flow key, not an address
```
A hint is not shown if its first four fields are the same as in a line of the file. Line numbers and the text of the message are not compared. If `addrPort` gets a new name, or the hint names a function other than `Flow`, the line does not match. Then the hint is shown again, and the old line is stale. `vibekill -prune` removes stale lines.

`vibekill -mark` records the findings that exist now. After that, `-diff` does not show them. `-diff=main` checks all changes of a branch.

Errors make the exit code 1. Hints never make the run fail. Each check is set to `error`, `hint` or `off` in `.vibekill.yaml`. The limits are also set there. `vibekill -checks` lists the checks. `vibekill -defaults` prints the default configuration ([default.yaml](cmd/vibekill/default.yaml)). With `-lang go,ts`, only the given languages are checked.

## Checks

Each check has a default setting: `error` makes the run fail, and `hint` is shown but can be a false positive. With `-diff`, a finding is shown only if one of its lines changed. The limits are set in `.vibekill.yaml`. `vibekill -defaults` prints them.

### Comments

| Check | Default | What it reports, and why |
|---|---|---|
| `comment-length` | error | Long comments in function bodies. They are reported when half or more of the comments in the file are long (with `-diff`: in the change). One long comment can be necessary, but many long comments make the code hard to read. Doc comments are not counted. |
| `restate` | error | A one-line comment that only repeats the statement below it (`// increment count` above `count++`). Also a doc comment that only repeats the names in the declaration (`// GetUser gets the user`). Such comments make the code longer but give no new information. |
| `separator` | error | Comments that draw lines or banners, such as `// ---------` or `// ===== Helpers =====`. Files, types and functions already show the sections. |
| `package-doc` | error | Go only: a package with no package comment, or with package comments in more than one file. |
| `comment-density` | hint | A function, or all functions of a file, with too many comment lines for each line of code. A few comment lines are always allowed. Small files are not measured as a whole. |
| `doc` | hint | No doc comment on a function that is complex or long, or on an exported function with more than a few lines (or with no body). In Go also: an exported type with no doc comment, and an exported name whose doc comment does not start with the name. Overrides and well-known methods, such as `String` and `Close`, are not reported. |
| `file-doc` | hint | A file with no comment at the top that tells what the file is about. License headers and tool directives are not counted. If the file has only one type, a doc comment on that type is enough. |

### Reuse

These checks compare each function with all other functions of the same language in the run. So a copy is found also in a package that is far away.

| Check | Default | What it reports, and why |
|---|---|---|
| `copied-func` | hint | A function with the same tokens as another function, or a function that is almost a copy of a function with the same name. A small helper is often written again in each file that needs it. When this check reports a function, `similar-func`, `copied-block` and `single-use-func` do not report it. |
| `copied-block` | hint | A sequence of lines, longer than the limit, that is also in another function, also when names are changed. The shared part should be moved into one function. |
| `similar-func` | hint | A function, or a branch of a function, that calls mostly the same functions as another function. Rare calls count more than common calls such as `fmt.Errorf`. This often means that the same job was written two times. |
| `wrapper-bypass` | hint | A direct call to a function that the repository usually calls through a short wrapper. The extra work of the wrapper (logging, defaults, error wrapping) is not done for this call. |

### Size

With `-diff`, these checks report only a file, type or function that is over the limit and that grew in the change. So code that was already too big does not block other work.

| Check | Default | What it reports, and why |
|---|---|---|
| `big-file` | hint | A file with more lines than the limit. A part that belongs together, such as a type and its functions, should be moved to a new file. |
| `big-type` | hint | A struct or class with more methods than the limit. Groups of methods that can be moved to a new type are suggested. |
| `big-func` | hint | A function with a cyclomatic complexity over the limit. Nested functions are not counted, and a `switch` is counted once. The separate jobs of the function should be moved to separate functions. |

### Structure

| Check | Default | What it reports, and why |
|---|---|---|
| `long-condition` | hint | A condition of an `if`, loop or `case` that joins more terms than the limit with `&&` or `\|\|`. The condition should get a name, with a function or with variables. Expressions in `return` statements are not counted. |
| `param-clump` | hint | A group of parameter types that many free functions all take. The group is one concept and should be a struct. |
| `empty-args` | hint | A call to a function with many parameters, where several arguments are `nil`, `null` or `undefined`. The function should take an options struct, or it should be split. |
| `one-impl-interface` | hint | An interface with only one type that implements it (in Go, in the same package; in other languages, in the run). The type should be used directly, unless callers need to replace it. |
| `empty-type-methods` | hint | A struct or class with no fields, that has methods but implements no interface. It is used only to group functions. Plain functions do the same job. |
| `pass-through` | hint | A function that only calls another function with its own parameters. Callers can call the other function directly. |
| `getter` | hint | Go only: a method `GetX` that only returns the field `X`. In Go, the name of this method is `X`. |
| `literal-constructor` | hint | Go only: an unexported `newX` function that only returns a struct literal. The literal should be written where it is used. |
| `util-package` | hint | A package (Go, Java) or file (TypeScript) with the name `util`, `utils`, `helper`, `helpers`, `common` or `misc`. The name does not tell what the package contains, so unrelated code is put there. Each part should be moved to the package where it belongs. |
| `api-new` | hint | Only with `-diff`: a new exported name in a package that other packages import, when no other package uses the name yet. The name should be unexported, unless it is meant to be API. |
| `single-use-func` | off | A short unexported function with no branches that is called from only one place. This check is off by default, because a helper with a name is often easier to read than its code inlined. |

### Errors and tests

| Check | Default | What it reports, and why |
|---|---|---|
| `empty-catch` | hint | TypeScript, Java: a `catch` block with no statements. The error is hidden. |
| `blank-err` | hint | Go: `_ = err`. The error was checked, but then it is ignored. |
| `log-and-return` | hint | An error that is logged and then returned (Go) or thrown again (TypeScript, Java). Each layer that does this logs the same error again. An error should be logged only where it is handled. |
| `failed-to` | hint | An error message that starts with "failed to". When the error is wrapped a few times, it reads "failed to load: failed to open: failed to read". The message should only tell what was being done, such as "open config". |
| `recover` | hint | Go: a call to `recover()`. An error should be returned instead, unless this is a crash boundary such as the request handler of a server. |
| `nolint` | hint | A directive that turns off a linter or a type checker: `//nolint`, `//lint:ignore`, `eslint-disable`, `@ts-ignore`, `@ts-expect-error`, `@SuppressWarnings`, `NOSONAR` and similar. The problem that the tool reports should be fixed instead. |
| `skip-test` | hint | A skipped test: `t.Skip`, `it.skip`, `describe.skip`, `@Disabled`, `@Ignore` and similar. The test should be fixed or deleted. |

## Architecture

![vibekill architecture overview](assets/overview-light.png#gh-light-mode-only)
![vibekill architecture overview](assets/overview-dark.png#gh-dark-mode-only)
