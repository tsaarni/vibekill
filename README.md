# vibekill

`vibekill` is a linter for code written by coding agents. It gets the agent to go back and clean up things it would otherwise not pay attention to, such as copied functions, unnecessary comments and functions that have grown too large. It is normally run as part of the build and checks only the changed lines.

Go, TypeScript (including TSX) and Java are supported. The code is parsed with Tree-sitter, using [`gotreesitter`](https://github.com/odvcencio/gotreesitter).

## Example

The following is printed by `vibekill check -v` for [the example code](cmd/vibekill/testdata/example):

```text
net/flow.go:12:3: error: comment has 30 words, max 25; 3 of 4 code comments in this file are long: shorten them (comment/too-long)
net/flow.go:15:2: error: comment has 28 words, max 25; 3 of 4 code comments in this file are long: shorten them (comment/too-long)
net/flow.go:17:2: error: comment has 26 words, max 25; 3 of 4 code comments in this file are long: shorten them (comment/too-long)

net/addr.go:6:1: hint: addrPort looks like Flow at net/flow.go:8 (1.00, both call .Unmap, netip.AddrFromSlice, netip.AddrPortFrom): reuse it if it does the same (reuse/similar-func)
net/flow.go:8:1: hint: Flow has 4 comment lines for 6 code lines (0.67), max 0.25: comment only what the code cannot say (comment/too-many)
net/flow.go:8:1: hint: Flow looks like addrPort at net/addr.go:6 (1.00, both call .Unmap, netip.AddrFromSlice, netip.AddrPortFrom): reuse it if it does the same (reuse/similar-func)
web/app.ts:6:5: hint: catch block swallows error without handling it: handle it or rethrow it (error/empty-catch)

Checked 5 functions, not counting tests.
  check                        findings  setting
  comment/too-long                    3  error    FAILED
  comment/too-many                    1  hint
  error/empty-catch                   1  hint
  reuse/similar-func                  2  hint

How to act on these findings:
- Errors: fix them.
- Hints may be false positives: change the code where it makes it better.
- dependency/rule and dependency/cycle: change the code, not .vibekill.yaml.
  If a rule looks wrong, ask the user.
- Where a hint is wrong, record why the code is right here:
    vibekill dismiss path/file.go:42:reuse/similar-func -reason "..."
vibekill check -v checks the whole tree, hints included.
```

## Usage

`vibekill check -diff` is meant to be run in the lint step of a build, where it checks the changes that have not been committed yet:

```sh
go run github.com/tsaarni/vibekill/cmd/vibekill@latest check -diff
```

The exit code is 1 when errors are found. Hints do not affect it. The changes of a whole branch can be checked with `-diff=main`. Findings that already exist can be left out of later `-diff` runs by running `vibekill check -mark` first.

Single checks are run with `-only` and skipped with `-skip`, such as `vibekill check -only reuse/copied-func,api/new`. The exit code then depends only on the checks that were run.

| Command | Purpose |
|---|---|
| `vibekill check` | Checks the code and prints the findings. |
| `vibekill decide` | Asks a decision model about the code, and needs an API key. |
| `vibekill deps` | Shows which directories import which. |
| `vibekill explain` | Shows which imports are allowed by the import rules. |
| `vibekill dismiss` | Hides a hint that is wrong, with a reason. |
| `vibekill config` | Shows the default configuration. |

The flags of each command are shown by `vibekill <command> -h`.

### Configuration

The default configuration is in [default.yaml](cmd/vibekill/default.yaml), and it is also printed by `vibekill config`. Single entries can be changed in a `.vibekill.yaml` file at the repository root, and the defaults are used for everything else. Other files can be given with `-config`, which can be repeated. A later file changes the entries of an earlier one. The names of the checks are listed by `vibekill config -checks`.

```yaml
checks:
  comment/missing: error
settings:
  size/file: {lines: 1000}
overrides:
  - paths: ["**/testdata", examples]
    checks: {comment/missing: off, comment/too-long: hint}
  - langs: [typescript]
    settings:
      comment/too-long: {words: 40}
```

- `checks`: the level of each check, which is `error`, `hint` or `off`.
- `settings`: the limits of the checks, by check name.
- `prompt`: the text that is printed for the coding agent after the findings. Nothing is printed if it is empty.
- `questions`: the questions of [`vibekill decide`](#asking-a-decision-model). The checks do not use them.
- `overrides`: different `checks` and `settings` for some `paths`, `langs` or both. If both are given, a file must match both. If a file matches several overrides, the last one is used.
  - `paths`: directories relative to the repository root, including their subdirectories. `**` matches any number of directories.
  - `langs`: `go`, `typescript` or `java`.
  - The settings of `reuse/copied-block`, `pattern/param-clump`, `pattern/empty-args` and `dependency/rule` cannot be overridden, because these checks compare files across directories.

### Import rules

The directories that may import each other are defined in the `imports` setting of `dependency/rule`. A directory may import only the directories that are listed for it. The following example is for a web shop with three directories in `src`:

```yaml
settings:
  dependency/rule:
    imports:
      src:
        pages: [cart, tools]    # pages may import cart and tools
        cart: [tools]           # cart may import tools
        tools: []               # tools may import nothing
```

Here `src` is a section, and each line in it is for one directory in `src`. Rules for the directories in `cart` can be added in another section:

```yaml
      src/cart:
        view: [..., prices]     # what cart may import, and prices
        prices: []              # nothing, not even tools
```

- A line applies to a directory and everything inside it, except where there is a more specific line. Imports between files that are covered by the same line are not checked.
- `...` stands for everything that is allowed by the next less specific line. If that line also contains `...`, the line after it is included in the same way. Without `...`, only the listed directories are allowed.
- `*` matches any directory name, and each matching directory is treated separately. With `features/*: [ui]`, each feature may import `ui`, but the features may not import each other.
- Paths are relative to the section. A path that starts with `/`, such as `/src/log`, is relative to the repository root.
- `.` stands for the files directly in the section, without its subdirectories. When it is used as the name of a section, it stands for the repository root. The files directly in the root can be referred to as `/.` in any section.
- The rules apply only to directories of the repository. Imports of libraries and of the standard library are not checked, and test files are not checked either.

Imports that are not allowed by the rules are reported by `dependency/rule`, and so are paths in the rules that do not match any directory. Directories that have no line in their section are reported by `dependency/unlisted-dir`. It is possible to leave directories out, for example when the rules are first written for only a part of a large project. The imports of such a directory are not checked by that section, but the listed directories still need permission to import it.

The import rules of `vibekill` itself are:

```yaml
settings:
  dependency/rule:
    imports:
      .:
        cmd/vibekill: [., check, decide, lang, internal/git]
        # Each language can be added or removed alone. What they share is in
        # lang/internal/treesitter.
        lang/*: [., lang/internal/treesitter]
        lang/internal/treesitter: [.]
        # Each check reads only the shared model, so it can be turned off alone.
        check/*: [.]
        check/deps: [..., internal/git]
        # The questions are independent of the checks.
        decide: [.]
        .: [internal/git]
        internal/git: []
```

The rules for one directory are shown by `vibekill explain`, together with the line where each rule is defined. The directory does not have to exist yet:

```text
$ vibekill explain check/deps
check/deps may import
  internal/git  .vibekill.yaml:13 (check/deps)
  .             .vibekill.yaml:12 (check/*)

check/deps may be imported by
  cmd/vibekill  .vibekill.yaml:6 (cmd/vibekill)
```

When two directories are given, the output says whether the first may import the second. The exit code is 1 if the import is not allowed:

```text
$ vibekill explain check/deps lang/golang
no: check/deps may import internal/git, .
    .vibekill.yaml:13 (check/deps)
```

The current structure of a project is shown by `vibekill deps`. The directories are sorted by level, and each directory depends only on directories at lower levels. Directories that form a cycle are at the same level. For each dependency, the output shows how many files import it and which names they use, with the most used names first. The external libraries are listed at the end, with the directories that use them. The output for `vibekill` is shown here in a shortened form:

```text
Dependencies between directories, from the import statements of non-test files, type-only imports included.
Test files are known by name, such as *_test.go and *.test.ts; other files in test directories count as code.
Paths are relative to the repository root, and . is the root.
Directories are listed by level, highest first. A directory with no dependencies is at level 0,
and any other is one level above the highest one it depends on. Directories in a cycle share a level.
Each dependency shows the number of files that import it and the names they use, the most used first.
Each external library shows how many directories use it, and which.

[go] 14 directories

level 4
  cmd/vibekill
    -> .                         7 files   Check, Finding, Result, ChangedSince, Language and 6 more
    -> check/api                 1 file    Checks
    ...
level 2
  check/deps
    -> .                         5 files   Pass, Check, File, Ref, Changed and 5 more
    -> internal/git              1 file    Run
    ...
level 0
  internal/git

external libraries, with the directories that use them
  github.com/bmatcuk/doublestar/v4   1/14   cmd/vibekill
  github.com/odvcencio/gotreesitter  4/14   lang/golang, lang/internal/treesitter, lang/java, lang/typescript
  go.yaml.in/yaml/v3                 1/14   cmd/vibekill
  std                                14/14  all
```

When a directory is given, the output is limited to what is imported by that directory and its subdirectories, and to the directories that import it:

```text
$ vibekill deps check/deps
[go] check/deps

imports
  .             5 files  Pass, Check, File, Ref, Changed and 5 more
  internal/git  1 file   Run

imported by
  cmd/vibekill  3 files  Rules, Checks, Dirs, Intro, Print and 1 more

external libraries
  std           5 files
```

The import rules for an existing project can be written in these steps:

1. The levels are listed with `vibekill deps`. They are a good starting point, because a directory should normally import only from lower levels.
2. The rules are written to `.vibekill.yaml`, with a comment where the reason for a rule is not obvious.
3. The imports that break the rules are listed with `vibekill check -v`. Either the code is changed, or an intended exception is allowed with a separate line for the directory, such as `cart/legacy: [..., db]`. These findings are errors, so they cannot be hidden with `vibekill dismiss`.
4. When `vibekill check -diff` is part of the build, new imports that break the rules are reported by `dependency/rule`, and cycles that are new or have grown are reported by `dependency/cycle`.

### Dismissing hints

A hint can be about code that is fine as it is. Such a hint can be hidden with `vibekill dismiss`:

```sh
vibekill dismiss net/addr.go:6:reuse/similar-func -reason "parses a flow key, not an address"
```

The hint and the reason are stored in `.vibekill-dismissed` at the repository root. The file can be committed, so that the reasons can be reviewed with the code:

```text
reuse/similar-func	net/addr.go	addrPort	net/flow.go:Flow	parses a flow key, not an address
```

The hint stays hidden as long as the names of the check, the file and the functions stay the same. Line numbers are not stored, so the code can be moved within the file. If one of the names changes, the hint is shown again, and the old entry can be removed with `vibekill dismiss -prune`. The hidden hints are listed with their current positions by `vibekill dismiss -list`:

```text
$ vibekill dismiss -list
net/addr.go:6:1: addrPort looks like Flow at net/flow.go:8 (1.00, both call .Unmap, netip.AddrFromSlice, netip.AddrPortFrom): reuse it if it does the same (reuse/similar-func)
	dismissed: parses a flow key, not an address
```

### Asking a decision model

Some problems depend on the meaning of the code, such as a comment that only repeats the function below it. `vibekill decide` asks a decision model about them. It is separate from `vibekill check`, which does not use a model.

It asks only the questions that the project has in the `questions` section of `.vibekill.yaml`. There are none by default. A question is a statement that is true when the code has the problem:

```yaml
questions:
  decide/full-sentences:
    view: comment
    statement: "The comment above the function breaks this rule: Write each comment as a full sentence with a subject and a verb."
    message: "write the comment as a full sentence"
```

The directory [questions](decide/questions) has questions that can be copied from, such as `decide/unneeded-comment`. With that one in the file, a run looks like this:

```sh
export GEMINI_API_KEY=...
vibekill decide -diff
```

```text
client/client.go:23:1: hint: comment says nothing that the code does not: delete it (decide/unneeded-comment)

model: gemini-decision-2
requests: 2
hints: 1
input tokens: 700
cost: under $0.0001 ($0.10 per 1M input tokens, paid tier)
```

The code is sent to Google. With a key of the free tier, Google may use it to improve its products. The number of requests and their estimated cost are shown by `vibekill decide -diff -dry-run`, which sends nothing and needs no key. With `-v`, it also prints the questions and the code that would be sent. After a run, the tokens are those that Google counted, and the price is calculated from them. A key of the free tier costs nothing.

- With `-diff`, only code with changed lines is sent. It is compared with `HEAD`, also after `vibekill check -mark`. The changes of a whole branch are selected with `-diff=main`.
- With `-only`, only the named questions are asked, such as `vibekill decide -only full-sentences`. With `-skip`, they are skipped.
- Each question about each piece of code is a request of its own, so the cost grows with the number of questions. The answer to a question does not depend on the other questions.
- The findings are hints, so the exit code is 0. It is 2 if the key is missing or a request fails, and then no hints are printed. Code that the model refuses to answer about is skipped with a warning.
- The hints cannot be hidden with `vibekill dismiss`.

| Field | Meaning |
|---|---|
| `view` | The code that the question is about: `comment` for each comment above a function, `function` for each function, or `test` for each test. The model reads the whole function or test with its comment. Only `test` selects code in test files. |
| `statement` | A statement that is true when the code has the problem. The model returns the probability that it is true. |
| `message` | The text of the hint. |
| `exported` | Optional, for `comment` and `function`. `true` selects only exported functions, and `false` only the others. |
| `true-when`, `false-when` | Optional. Descriptions of code for which the statement is true or false. |
| `cutoff` | Optional. The lowest probability that gives a hint, from 0 to 1. The default is 0.8. |

The probabilities are listed by `vibekill decide -v`, which helps to choose the cutoff.

#### Asking once

A question can be asked once, for example to review a directory, without adding it to the project. `-config` takes a file with a `questions` section, such as one saved from [questions](decide/questions). It can be repeated to ask the questions of several files. The questions of the project are then not asked:

```sh
vibekill decide -config hidden-error.yaml -config weak-test.yaml internal/
```

A new question can be tried on the command line:

```sh
vibekill decide -view function -ask "The function changes a value that its name says it only reads." internal/
```

It has no cutoff, so the code with a probability of at least 0.5 is listed, with the highest first. The question is then printed in the format of `.vibekill.yaml`, to be copied if it was useful.

## Checks

The name of a check consists of a group and a rule, as in `reuse/copied-func`. The build fails if a check with the level `error` reports something. Findings with the level `hint` are only shown, because they can be false positives. With `-diff`, a finding is shown only if at least one of its lines was changed. The level and the limits of each check can be changed in the [configuration](#configuration).

### Comments

| Check | Default | What is reported, and why |
|---|---|---|
| `comment/missing-on-package` | error | A Go package that has no package comment, or that has package comments in more than one file. |
| `comment/missing-on-file` | hint | A file that has no comment at the top to describe what the file is about. License headers and tool directives are not counted. If the file has only one type, a comment above that type is enough. |
| `comment/missing` | hint | A complex or long function that has no comment above it. Exported functions are reported already when they have more than a few lines, or when they have no body. In Go, exported types without a comment are reported too. Overrides and well-known methods, such as `String` and `Close`, are not reported. |
| `comment/unneeded` | hint | A comment above a function that is short, simple and not exported. Such a function is used only nearby and is quick to read, so a clear name is often enough. The text of the comment is not evaluated, so a comment that gives a reason or a warning should be kept, and the hint can be hidden with `vibekill dismiss`. Test files are not checked. |
| `comment/wrong-name` | hint | The comment above a function or type starts with the name of another function or variable, such as a comment left behind when its function was renamed or moved. In Go, the comment of an exported name is also reported if it does not start with that name. |
| `comment/too-long` | error | Long comments inside functions, when at least half of the comments in the file are long. With `-diff`, only the comments in the change are considered. One long comment can be necessary, but many long comments make the code hard to read. Comments above functions and types are not counted. |
| `comment/too-many` | hint | A function, or all functions of a file, that has too many comment lines compared to the amount of code. A few comment lines are always allowed, and small files are not measured as a whole. |
| `comment/repeats-code` | error | A one-line comment that only repeats the statement below it (`// increment count` above `count++`). A comment above a function or type is also reported if it only repeats the names in the declaration (`// GetUser gets the user`). Such comments make the code longer without adding information. |
| `comment/divider` | error | Comments that draw lines or banners, such as `// ---------` or `// ===== Helpers =====`. Files, types and functions already divide the code into sections. |

### Reuse

These checks compare each function with all other functions of the same language, so copies are found in distant packages as well.

| Check | Default | What is reported, and why |
|---|---|---|
| `reuse/copied-func` | hint | A function with the same tokens as another function, or a function that is almost a copy of a function with the same name. One shared function can be used instead. When this check reports a function, `reuse/similar-func`, `reuse/copied-block` and `pattern/single-use-func` do not report it. |
| `reuse/copied-block` | hint | A sequence of lines, longer than the limit, that also appears in another function, even if the names are different. The shared part should be moved into one function. |
| `reuse/similar-func` | hint | A function, or a branch of a function, that calls mostly the same functions as another function. Rare calls count more than common calls such as `fmt.Errorf`. The two functions may do the same job. |
| `reuse/wrapper-bypass` | hint | A direct call to a function that the repository usually calls through a short wrapper. The extra work of the wrapper (logging, defaults, error wrapping) is not done for this call. |

### Size

With `-diff`, these checks report only a file, type or function that is over the limit and that grew in the change. Code that was already too big does not block other work.

| Check | Default | What is reported, and why |
|---|---|---|
| `size/file` | hint | A file with more lines than the limit. A part that belongs together, such as a type and its functions, should be moved to a new file. |
| `size/type` | hint | A struct or class with more methods than the limit. The finding suggests groups of methods that could be moved to a new type. |
| `size/func` | hint | A function with a cyclomatic complexity over the limit. Nested functions are not counted, and a `switch` is counted once. The separate jobs of the function should be moved to separate functions. |

### Patterns

| Check | Default | What is reported, and why |
|---|---|---|
| `pattern/long-condition` | hint | A condition of an `if`, loop or `case` that joins more terms than the limit with `&&` or `\|\|`. The condition should get a name, with a function or with variables. Expressions in `return` statements are not counted. |
| `pattern/param-clump` | hint | A group of parameter types that many free functions all take. The group is one concept and should be a struct. |
| `pattern/empty-args` | hint | A call to a function with many parameters, where several arguments are `nil`, `null` or `undefined`. The function should take an options struct, or it should be split. |
| `pattern/one-impl-interface` | hint | An interface with only one type that implements it (in Go within the same package, in other languages within all checked files). The type should be used directly, unless callers need to replace it. |
| `pattern/empty-type-methods` | hint | A struct or class that has methods but no fields, and that implements no interface. It is used only to group functions, and plain functions would do the same job. |
| `pattern/pass-through` | hint | A function that only calls another function with its own parameters. Callers can call the other function directly. |
| `pattern/getter` | hint | A Go method `GetX` that only returns the field `X`. By convention, such a method is named `X` in Go. |
| `pattern/literal-constructor` | hint | An unexported Go function `newX` that only returns a struct literal. The literal should be written where it is used. |
| `pattern/util-package` | hint | A package (Go, Java) or file (TypeScript) with the name `util`, `utils`, `helper`, `helpers`, `common` or `misc`. The name does not describe the contents. Each part should be moved to the package where it belongs. |
| `pattern/single-use-func` | off | A short unexported function with no branches that is called from only one place. This check is off by default, because a helper with a good name is often easier to read than the same code written inline. |

### Dependencies

| Check | Default | What is reported, and why |
|---|---|---|
| `dependency/cycle` | hint | Directories that depend on each other, directly or through other directories. Imports in test files are not counted. All directories in a cycle must be understood, tested and changed together. Each group of such directories is reported once, at the dependency that should be removed. This is the dependency with the fewest files, or with `-diff` the one that was added in the change. The finding shows the cycle, the names that are used and a suggested fix. With `-diff`, only cycles that are new or have grown are reported. Cycles between packages are not allowed by the Go compiler, so the check is mainly useful for TypeScript and Java. |
| `dependency/rule` | error | An import that is not allowed by the [import rules](#import-rules). The finding shows the rule, the names that are used and a suggested fix. Nothing is reported if no import rules are defined. |
| `dependency/unlisted-dir` | hint | Directories that are not listed in their section of the import rules, which means that their imports are not checked by that section. With `-diff`, only new directories are reported. |

### API

| Check | Default | What is reported, and why |
|---|---|---|
| `api/new` | hint | A new exported name that is not used by any other package, in a package that others import. The name should not be exported unless it is meant to be part of the API. This check works only with `-diff`. |

### Errors

| Check | Default | What is reported, and why |
|---|---|---|
| `error/empty-catch` | hint | A `catch` block with no statements in TypeScript or Java. The error is hidden. |
| `error/blank-err` | hint | An error that is discarded with `_ = err` in Go. |
| `error/log-and-return` | hint | An error that is logged and then returned (Go) or thrown again (TypeScript, Java). If this is done in several layers, the same error is logged several times. An error should be logged only where it is handled. |
| `error/failed-to` | hint | An error message that starts with "failed to". When the error is wrapped a few times, it reads "failed to load: failed to open: failed to read". The message should only describe what was being done, such as "open config". |
| `error/recover` | hint | A call to `recover()` in Go. An error should normally be returned instead. An exception is code that has to survive any crash, such as the request handler of a server. |

### Bypasses

| Check | Default | What is reported, and why |
|---|---|---|
| `bypass/nolint` | hint | A comment or annotation that turns off a linter or a type checker, such as `//nolint`, `//lint:ignore`, `eslint-disable`, `@ts-ignore`, `@ts-expect-error`, `@SuppressWarnings`, or `NOSONAR`. The reported problem should be fixed instead. |
| `bypass/skip-test` | hint | A test that is skipped, for example with `t.Skip`, `it.skip`, `describe.skip`, `@Disabled` or `@Ignore`. The test should be fixed or deleted. |

## Architecture

![vibekill architecture overview](assets/overview-light.png#gh-light-mode-only)
![vibekill architecture overview](assets/overview-dark.png#gh-dark-mode-only)
