# vibekill

`vibekill` checks Go, TypeScript (including TSX) and Java code for the habits of coding agents: long comments in code, code regenerated instead of reused, functions and files that keep growing, swallowed errors and silenced linters. It parses with Tree-sitter ([`gotreesitter`](https://github.com/odvcencio/gotreesitter)), checks a repository that mixes these languages in one run, and runs after each change, on the lines that changed. On [the example](cmd/vibekill/testdata/example), `vibekill -v` prints:

```text
net/flow.go:12:3: error: comment has 30 words, max 25; 3 of 4 code comments in this file are long: shorten them (comment-length)
net/flow.go:15:2: error: comment has 28 words, max 25; 3 of 4 code comments in this file are long: shorten them (comment-length)
net/flow.go:17:2: error: comment has 26 words, max 25; 3 of 4 code comments in this file are long: shorten them (comment-length)

Hints may be false positives. Change the code where it makes the code better; record a false positive with -judge file:line -reason why.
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
```

## Usage

To try it, run it in a repository. `-diff` checks the uncommitted changes; `-v` instead checks the whole tree, hints included:

```sh
go run github.com/tsaarni/vibekill/cmd/vibekill@latest -diff
```

The workflow is in the agent skill [skills/vibekill/SKILL.md](skills/vibekill/SKILL.md).

Errors make the exit code 1; hints never fail. Each check is `error`, `hint` or `off` in `.vibekill.yaml`, and the thresholds are set there too. `vibekill -checks` lists the checks and `vibekill -defaults` prints the default configuration ([default.yaml](cmd/vibekill/default.yaml)). `-lang go,ts` checks only the languages given.

## Checks

Each check reports `error` (fails the run) or `hint` (worth a look, may be a false positive) by default. With `-diff`, a finding counts only if a line it covers changed. Limits are set in `.vibekill.yaml`; `vibekill -defaults` prints them.

### Comments

| Check | Default | What it reports, and why |
|---|---|---|
| `comment-length` | error | Long comments inside function bodies, once several of them make up half or more of the comments in the file (with `-diff`: in the change). One long comment can be needed; long comments everywhere are a habit. Doc comments are not counted. |
| `restate` | error | A one-line comment whose words only repeat the statement below it (`// increment count` above `count++`), or a doc comment that only repeats the names in its declaration (`// GetUser gets the user`). They add reading without adding information. |
| `separator` | error | Banner and divider comments such as `// ---------` or `// ===== Helpers =====`. Files, types and functions show the sections already. |
| `package-doc` | error | Go only: a package without a package comment, or with one in more than one file. |
| `comment-density` | hint | A function, or the functions of a file, with more comment lines per code line than the limit. A few comment lines are always allowed, and small files are not measured as a whole. |
| `doc` | hint | No doc comment on a complex or long function, or on an exported function that is more than a few lines (or has no body). In Go also an exported type without a doc, and an exported name whose doc doesn't start with the name. Overrides and well-known methods such as `String` and `Close` are exempt. |
| `file-doc` | hint | A file without a comment at the top saying what it is about. License headers and tool directives don't count; a doc comment on the file's only type does. |

### Reuse

These compare every function with all others of the same language in the run, so they find a copy in a distant package.

| Check | Default | What it reports, and why |
|---|---|---|
| `copied-func` | hint | A function whose tokens equal another function's, or that nearly copies a function of the same name. Agents tend to write a small helper again in each file that needs it. Where it reports, `similar-func`, `copied-block` and `single-use-func` stay quiet. |
| `copied-block` | hint | A run of lines, over the length limit, that repeats in another function, also when names are renamed. Move the shared part into one function. |
| `similar-func` | hint | A function, or a branch of one, that calls mostly the same functions as an existing function, weighted so that rare calls count more than common ones like `fmt.Errorf`. A strong sign the same job was written twice. |
| `wrapper-bypass` | hint | A direct call to a function that the repository calls through a short wrapper far more often, so the wrapper's extra work (logging, defaults, error wrapping) is skipped here. |

### Size

These are ratchets: with `-diff` they report only a file, type or function that is over the limit and grew in the change, so code that is already big doesn't block unrelated work.

| Check | Default | What it reports, and why |
|---|---|---|
| `big-file` | hint | A file over the line limit. Move a part that belongs together, such as a type and its functions, to its own file. |
| `big-type` | hint | A struct or class over the method limit, with a suggestion of method groups to move to their own type. |
| `big-func` | hint | A function over the cyclomatic complexity limit, not counting nested functions and counting a `switch` once. Give its separate jobs their own functions. |

### Structure

| Check | Default | What it reports, and why |
|---|---|---|
| `long-condition` | hint | An `if`, loop or `case` condition joining more terms than the limit with `&&` or `\|\|`. Name what it checks with a function or variables. Returned expressions are not counted. |
| `param-clump` | hint | A group of parameter types that many free functions all take. The group is one concept and belongs in a struct. |
| `empty-args` | hint | A call to a function with a long parameter list that passes several arguments as `nil`, `null` or `undefined`. Give it an options struct or split it. |
| `one-impl-interface` | hint | An interface with exactly one implementing type (in Go, in the same package; elsewhere in the run). Use the type itself unless callers need to swap it. |
| `empty-type-methods` | hint | A struct or class without fields that has methods but implements no interface, used only as a namespace. Plain functions do the same. |
| `pass-through` | hint | A function whose body only calls another function with its own parameters. Callers can call that one directly. |
| `getter` | hint | Go only: a method `GetX` that only returns field `X`. Go names it `X`. |
| `literal-constructor` | hint | Go only: an unexported `newX` function that only returns a struct literal. Write the literal where it is used. |
| `util-package` | hint | A package (Go, Java) or file (TypeScript) named exactly `util`, `utils`, `helper`, `helpers`, `common` or `misc`. The name says nothing about the contents, so unrelated code collects there. Move each part to the package it belongs to. |
| `api-new` | hint | Only with `-diff`: a new exported name in a package that other packages import, which no other package uses yet. Unexport it unless it is meant as API. |
| `single-use-func` | off | A short unexported function without branches that is called from one place. Off by default because a named helper often reads better than its body inlined. |

### Errors and tests

| Check | Default | What it reports, and why |
|---|---|---|
| `empty-catch` | hint | TypeScript, Java: a `catch` block with no statements, which hides the error. |
| `blank-err` | hint | Go: `_ = err`, which throws away an error that was already checked for. |
| `log-and-return` | hint | An error that is logged and then returned (Go) or rethrown (TypeScript, Java). Each layer that does this logs it again. Log it only where it is handled. |
| `failed-to` | hint | An error message starting with "failed to". Wrapped a few times it reads "failed to load: failed to open: failed to read". Say only what was being done, such as "open config". |
| `recover` | hint | Go: a call to `recover()`. Return an error instead, unless this is a crash boundary such as a server's request handler. |
| `nolint` | hint | A directive that silences a linter or type checker: `//nolint`, `//lint:ignore`, `eslint-disable`, `@ts-ignore`, `@ts-expect-error`, `@SuppressWarnings`, `NOSONAR` and similar. Fix what the tool reports. |
| `skip-test` | hint | A skipped test: `t.Skip`, `it.skip`, `describe.skip`, `@Disabled`, `@Ignore` and similar. Fix the test or delete it. |

## Architecture

![vibekill architecture overview](assets/overview-light.png#gh-light-mode-only)
![vibekill architecture overview](assets/overview-dark.png#gh-dark-mode-only)
