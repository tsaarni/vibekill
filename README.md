# vibekill

`vibekill` checks Go, TypeScript and Java code for the habits of coding agents: long comments in code, code regenerated instead of reused, functions and files that keep growing, swallowed errors and silenced linters. It parses with Tree-sitter ([`gotreesitter`](https://github.com/odvcencio/gotreesitter)) and runs after each change, on the lines that changed. On [the example](cmd/vibekill/testdata/example), `vibekill -v` prints:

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

Errors make the exit code 1; hints never fail. Each check is `error`, `hint` or `off` in `.vibekill.yaml`, and the thresholds are set there too. `vibekill -checks` lists the checks and `vibekill -defaults` prints the default configuration ([default.yaml](cmd/vibekill/default.yaml)).

## Checks

Comments:

| Check | Default | Finds |
|---|---|---|
| `comment-length` | error | long comments inside function bodies, when they recur |
| `restate` | error | comments that repeat the code below or the names they document |
| `separator` | error | banner and divider comments |
| `package-doc` | error | packages without a package comment |
| `comment-density` | hint | more comment lines than code needs |
| `doc` | hint | exported, long or complex functions and types without a doc comment |
| `file-doc` | hint | files without a comment at the top that says what they are about |

Reuse:

| Check | Default | Finds |
|---|---|---|
| `copied-func` | hint | functions that copy or nearly copy another |
| `copied-block` | hint | runs of lines that repeat in another function, with names renamed or not |
| `similar-func` | hint | functions that call the same rare functions as one the repository has |
| `wrapper-bypass` | hint | direct calls to a function the repository mostly calls through a wrapper |

Size, as ratchets: with `-diff` they report only growth.

| Check | Default | Finds |
|---|---|---|
| `big-file` | hint | files over 800 lines |
| `big-type` | hint | structs and classes over 40 methods, with method groups to move out |
| `big-func` | hint | functions over complexity 40, not counting nested functions and counting a switch once |

Structure:

| Check | Default | Finds |
|---|---|---|
| `long-condition` | hint | `if`, loop and case conditions of more than 4 terms joined with `&&` or `\|\|` |
| `param-clump` | hint | parameter types that several functions take together, which belong in one struct |
| `empty-args` | hint | calls that leave several arguments of a long parameter list nil or null |
| `one-impl-interface` | hint | interfaces with one implementation |
| `empty-type-methods` | hint | empty structs or classes with methods, used as namespaces |
| `pass-through` | hint | functions that only pass their parameters on to another |
| `getter` | hint | `GetX` methods that only return a field |
| `literal-constructor` | hint | `newX` functions that only return a struct literal |
| `util-package` | hint | packages named util, helper, common or similar |
| `api-new` | hint | new exported names that no other package uses |
| `single-use-func` | off | short functions called from one place |

Errors and tests:

| Check | Default | Finds |
|---|---|---|
| `empty-catch` | hint | catch blocks that swallow the error |
| `blank-err` | hint | errors assigned to `_` |
| `log-and-return` | hint | errors both logged and returned, so they are reported twice |
| `failed-to` | hint | error messages starting with "failed to", which pile up when wrapped |
| `recover` | hint | recovered panics |
| `nolint` | hint | linters and type checkers silenced with a directive |
| `skip-test` | hint | skipped tests |

## Languages

Go (`.go`), TypeScript and TSX (`.ts`, `.tsx`, not `.d.ts`), and Java (`.java`). A mixed repository is checked in one run, each language on its own; `-lang go,ts` restricts it.

## Architecture

![vibekill architecture overview](assets/overview-light.png#gh-light-mode-only)
![vibekill architecture overview](assets/overview-dark.png#gh-dark-mode-only)
