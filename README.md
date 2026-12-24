# vibekill

`vibekill` is a build check for vibe coding. It checks the changed lines and shows the coding agent where to refactor. Each finding says what to change, and a short prompt after the findings says how to act on them. Go, TypeScript (also TSX) and Java are supported. The code is parsed with Tree-sitter ([`gotreesitter`](https://github.com/odvcencio/gotreesitter)).

## Example

For [the example code](cmd/vibekill/testdata/example), `vibekill check -v` prints:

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
    vibekill judge path/file.go:42:reuse/similar-func -reason "..."
vibekill check -v checks the whole tree, hints included.
```
## Usage

`vibekill check -diff` is added to the lint step of the build. It checks the changes that are not committed. `vibekill check -v` checks all files, hints included.

```sh
go run github.com/tsaarni/vibekill/cmd/vibekill@latest check -diff
```

Errors make the exit code 1. `vibekill check -mark` hides the findings that exist now from `-diff`, and `-diff=main` checks a branch.

| Command | What it does |
|---|---|
| `vibekill check` | Finds problems. |
| `vibekill deps` | Shows which directories import which. |
| `vibekill explain` | Shows which imports the rules allow. |
| `vibekill judge` | Accepts a hint that is wrong. |
| `vibekill config` | Shows the default configuration. |

`vibekill <command> -h` shows the flags of a command.

### Configuration

`.vibekill.yaml` at the repository root changes the defaults in [default.yaml](cmd/vibekill/default.yaml) entry by entry. `vibekill config` prints the defaults, `vibekill config -checks` lists the checks, and `-config` reads another file.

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

- `checks`: each check is `error`, `hint` or `off`.
- `settings`: the limits of the checks, by check name.
- `prompt`: printed after the findings, for the coding agent. An empty prompt prints nothing.
- `overrides`: `checks` and `settings` for some `paths`, `langs` or both. With both, a file must match both, and a later override wins.
  - `paths`: directories relative to the repository root, with their subdirectories. `**` matches any number of directories.
  - `langs`: `go`, `typescript` or `java`.
  - `reuse/copied-block`, `pattern/param-clump`, `pattern/empty-args` and `dependency/rule` compare files across directories, so their settings are only at the top level.

### Import rules

The `imports` setting of `dependency/rule` says which directories may import which. A directory may import only the directories that its line lists. For a web shop with three directories in `src`:

```yaml
settings:
  dependency/rule:
    imports:
      src:
        pages: [cart, tools]    # pages may import cart and tools
        cart: [tools]           # cart may import tools
        tools: []               # tools may import nothing
```

`src` is a section, and its lines are about the directories in it. Another section adds rules for the directories in `cart`:

```yaml
      src/cart:
        view: [..., prices]     # what cart may import, and prices
        prices: []              # nothing, not even tools
```

- A line covers a directory with everything inside it, until a more specific line. Imports inside the directory of one line are not checked.
- `...` adds what the next less specific line for the directory allows, and so on if that line has `...` too. Without `...`, a line allows only what it lists.
- `*` is any directory name, and each directory that matches is on its own. With `features/*: [ui]`, each feature may import `ui`, but no other feature.
- Paths are relative to the section. A path that starts with `/`, such as `/src/log`, is relative to the repository root.
- `.` is the files directly in the section, without its subdirectories. As a section, `.` is the repository root. From any section, `/.` is the files directly in the root.
- The rules are only about directories of the repository. Imports of libraries and of the standard library are not checked, and neither are test files.

`dependency/rule` reports imports that the rules do not allow, and paths in the rules that match no directory. `dependency/unlisted-dir` uses the same rules, and reports directories in a section that have no line in it. They may be left out, such as to start with a part of a large project, and then the section does not check what they import. A listed directory still cannot import them without permission.

This is the architecture of vibekill itself:

```yaml
settings:
  dependency/rule:
    imports:
      .:
        cmd/vibekill: [., check, lang, internal/git]
        # Each language can be added or removed alone. What they share is in
        # lang/internal/ts.
        lang/*: [., lang/internal/ts]
        lang/internal/ts: [.]
        # Each check reads only the shared model, so it can be turned off alone.
        check/*: [.]
        check/deps: [..., internal/git]
        .: [internal/git]
        internal/git: []
```

`vibekill explain` shows what the rules say about one directory, with the line of each rule. The directory need not exist yet:

```text
$ vibekill explain check/deps
check/deps may import
  internal/git  .vibekill.yaml:13 (check/deps)
  .             .vibekill.yaml:12 (check/*)

check/deps may be imported by
  cmd/vibekill  .vibekill.yaml:6 (cmd/vibekill)
```

With two directories, it says whether the first may import the second. The exit code is 1 if it may not:

```text
$ vibekill explain check/deps lang/golang
no: check/deps may import internal/git, .
    .vibekill.yaml:13 (check/deps)
```

To find the structure of a project, `vibekill deps` prints the dependencies that these checks see. It sorts the directories by level: a directory depends only on directories at lower levels, so directories at one level never depend on each other. For each dependency, it shows the number of files that import and the names they use, with the names that the most files use first. Then it lists the external libraries with the directories that use them. For vibekill, shortened:

```text
Dependencies between directories, from the import statements of non-test files, type-only imports included.
Test files are known by name, such as *_test.go and *.test.ts; other files in test directories count as code.
Paths are relative to the repository root, and . is the root.
Directories are listed by level, highest first. A directory with no dependencies is at level 0,
and any other is one level above the highest one it depends on. Directories in a cycle share a level.
Each dependency shows the number of files that import it and the names they use, the most used first.
Each external library shows how many directories use it, and which.

[go] 13 directories

level 4
  cmd/vibekill
    -> .                 5 files  Check, Finding, Result, Language, Changed and 6 more
    -> check/api         1 file   Checks
    ...
level 2
  check/deps
    -> .                 4 files  Pass, Check, Ref, Changed, File and 3 more
    -> internal/git      1 file   Run
    ...
level 0
  internal/git

external libraries, with the directories that use them
  github.com/bmatcuk/doublestar/v4   1/13   cmd/vibekill
  github.com/odvcencio/gotreesitter  4/13   lang/golang, lang/internal/ts, lang/java, lang/typescript
  go.yaml.in/yaml/v3                 1/13   cmd/vibekill
  std                                13/13  all
```

With a directory, it shows only what that directory with its subdirectories imports, and which directories import it:

```text
$ vibekill deps check/deps
[go] check/deps

imports
  .             4 files  Pass, Check, File, Ref, Changed and 5 more
  internal/git  1 file   Run

imported by
  cmd/vibekill  3 files  Rules, Checks, Intro, Print, Rule

external libraries
  std           4 files
```

To write the import rules of a project:

1. Run `vibekill deps`. The levels are a starting point: a directory should import only from lower levels.
2. Write the `imports` of `dependency/rule` in `.vibekill.yaml`, with a comment where a rule is not obvious.
3. Run `vibekill check -v` to see the imports that break the rules now. Change the code, or allow an intended exception with a line for the directory that needs it, such as `cart/legacy: [..., db]`. `vibekill judge` is only for hints.
4. From then on, `vibekill check -diff` in the build reports new imports that break the rules, and `dependency/cycle` reports cycles that are new or grow.

### Judging hints

```sh
vibekill judge net/addr.go:6:reuse/similar-func -reason "parses a flow key, not an address"
```

adds an entry to `.vibekill-judged` at the repository root, which can be committed for review:

```text
reuse/similar-func	net/addr.go	addrPort	net/flow.go:Flow	parses a flow key, not an address
```
The hint is then not shown while the check, file, function and the other function stay the same. Line numbers are not stored, so the code can move. If a name changes, the hint is shown again, and `vibekill judge -prune` removes the old entry. `vibekill judge -list` prints the judged hints at their current positions, so that they are easy to open:

```text
$ vibekill judge -list
net/addr.go:6:1: addrPort looks like Flow at net/flow.go:8 (1.00, both call .Unmap, netip.AddrFromSlice, netip.AddrPortFrom): reuse it if it does the same (reuse/similar-func)
	judged: parses a flow key, not an address
```

## Checks

The name of a check is its group and its rule, such as `reuse/copied-func`. Each check has a default setting: `error` makes the run fail, and `hint` is shown but can be a false positive. With `-diff`, a finding is shown only if one of its lines changed. The setting and limits of each check can be changed in the [configuration](#configuration).

### Comments

| Check | Default | What it reports, and why |
|---|---|---|
| `comment/missing-on-package` | error | Go only: a package with no package comment, or with package comments in more than one file. |
| `comment/missing-on-file` | hint | A file with no comment at the top that tells what the file is about. License headers and tool directives are not counted. If the file has only one type, a comment above that type is enough. |
| `comment/missing` | hint | No comment above a function that is complex or long, or above an exported function with more than a few lines (or with no body). In Go also: an exported type with no comment. Overrides and well-known methods, such as `String` and `Close`, are not reported. |
| `comment/unneeded` | hint | A comment above a function that is short, simple and not exported. Such a function is used only nearby and is quick to read, so a clear name is often enough. The check does not judge the text: keep a comment that gives a reason or a warning, and record it with `vibekill judge`. Test files are not checked. |
| `comment/wrong-name` | hint | The comment above a function or type starts with the name of another function or variable, such as a comment left behind when its function was renamed or moved. In Go also: the comment of an exported name does not start with the name. |
| `comment/too-long` | error | Long comments in function bodies. They are reported when half or more of the comments in the file are long (with `-diff`: in the change). One long comment can be necessary, but many long comments make the code hard to read. Comments above functions and types are not counted. |
| `comment/too-many` | hint | A function, or all functions of a file, with too many comment lines for each line of code. A few comment lines are always allowed. Small files are not measured as a whole. |
| `comment/repeats-code` | error | A one-line comment that only repeats the statement below it (`// increment count` above `count++`). Also a comment above a function or type that only repeats the names in the declaration (`// GetUser gets the user`). Such comments make the code longer but give no new information. |
| `comment/divider` | error | Comments that draw lines or banners, such as `// ---------` or `// ===== Helpers =====`. Files, types and functions already show the sections. |

### Reuse

These checks compare each function with all other functions of the same language in the run. So a copy is found also in a package that is far away.

| Check | Default | What it reports, and why |
|---|---|---|
| `reuse/copied-func` | hint | A function with the same tokens as another function, or a function that is almost a copy of a function with the same name. A small helper is often written again in each file that needs it. When this check reports a function, `reuse/similar-func`, `reuse/copied-block` and `pattern/single-use-func` do not report it. |
| `reuse/copied-block` | hint | A sequence of lines, longer than the limit, that is also in another function, also when names are changed. The shared part should be moved into one function. |
| `reuse/similar-func` | hint | A function, or a branch of a function, that calls mostly the same functions as another function. Rare calls count more than common calls such as `fmt.Errorf`. This often means that the same job was written two times. |
| `reuse/wrapper-bypass` | hint | A direct call to a function that the repository usually calls through a short wrapper. The extra work of the wrapper (logging, defaults, error wrapping) is not done for this call. |

### Size

With `-diff`, these checks report only a file, type or function that is over the limit and that grew in the change. So code that was already too big does not block other work.

| Check | Default | What it reports, and why |
|---|---|---|
| `size/file` | hint | A file with more lines than the limit. A part that belongs together, such as a type and its functions, should be moved to a new file. |
| `size/type` | hint | A struct or class with more methods than the limit. Groups of methods that can be moved to a new type are suggested. |
| `size/func` | hint | A function with a cyclomatic complexity over the limit. Nested functions are not counted, and a `switch` is counted once. The separate jobs of the function should be moved to separate functions. |

### Patterns

| Check | Default | What it reports, and why |
|---|---|---|
| `pattern/long-condition` | hint | A condition of an `if`, loop or `case` that joins more terms than the limit with `&&` or `\|\|`. The condition should get a name, with a function or with variables. Expressions in `return` statements are not counted. |
| `pattern/param-clump` | hint | A group of parameter types that many free functions all take. The group is one concept and should be a struct. |
| `pattern/empty-args` | hint | A call to a function with many parameters, where several arguments are `nil`, `null` or `undefined`. The function should take an options struct, or it should be split. |
| `pattern/one-impl-interface` | hint | An interface with only one type that implements it (in Go, in the same package; in other languages, in the run). The type should be used directly, unless callers need to replace it. |
| `pattern/empty-type-methods` | hint | A struct or class with no fields, that has methods but implements no interface. It is used only to group functions. Plain functions do the same job. |
| `pattern/pass-through` | hint | A function that only calls another function with its own parameters. Callers can call the other function directly. |
| `pattern/getter` | hint | Go only: a method `GetX` that only returns the field `X`. In Go, the name of this method is `X`. |
| `pattern/literal-constructor` | hint | Go only: an unexported `newX` function that only returns a struct literal. The literal should be written where it is used. |
| `pattern/util-package` | hint | A package (Go, Java) or file (TypeScript) with the name `util`, `utils`, `helper`, `helpers`, `common` or `misc`. The name does not tell what the package contains, so unrelated code is put there. Each part should be moved to the package where it belongs. |
| `pattern/single-use-func` | off | A short unexported function with no branches that is called from only one place. This check is off by default, because a helper with a name is often easier to read than its code inlined. |

### Dependencies

| Check | Default | What it reports, and why |
|---|---|---|
| `dependency/cycle` | hint | Directories that depend on each other, directly or through other directories, as the imports of non-test files show. All directories in a cycle must be understood, tested and changed together. Each group of such directories is reported once, at the dependency to break: with `-diff` the one the change added, else the one with the fewest files. The finding lists the cycle, the names used and a fix. With `-diff`, only cycles that are new or grow are reported. Go does not compile package cycles, so this check finds them in TypeScript and Java. |
| `dependency/rule` | error | An import that the [import rules](#import-rules) in the configuration do not allow. The finding cites the rule with what it allows, and lists the names used and a fix. It does nothing without import rules. |
| `dependency/unlisted-dir` | hint | Directories that a section of the import rules does not list, so that the section does not check their imports. With `-diff`, only new directories are reported. |

### API

| Check | Default | What it reports, and why |
|---|---|---|
| `api/new` | hint | Only with `-diff`: a new exported name in a package that other packages import, when no other package uses the name yet. The name should be unexported, unless it is meant to be API. |

### Errors

| Check | Default | What it reports, and why |
|---|---|---|
| `error/empty-catch` | hint | TypeScript, Java: a `catch` block with no statements. The error is hidden. |
| `error/blank-err` | hint | Go: `_ = err`. The error was checked, but then it is ignored. |
| `error/log-and-return` | hint | An error that is logged and then returned (Go) or thrown again (TypeScript, Java). Each layer that does this logs the same error again. An error should be logged only where it is handled. |
| `error/failed-to` | hint | An error message that starts with "failed to". When the error is wrapped a few times, it reads "failed to load: failed to open: failed to read". The message should only tell what was being done, such as "open config". |
| `error/recover` | hint | Go: a call to `recover()`. An error should be returned instead, unless this is a crash boundary such as the request handler of a server. |

### Bypasses

| Check | Default | What it reports, and why |
|---|---|---|
| `bypass/nolint` | hint | A directive that turns off a linter or a type checker: `//nolint`, `//lint:ignore`, `eslint-disable`, `@ts-ignore`, `@ts-expect-error`, `@SuppressWarnings`, `NOSONAR` and similar. The problem that the tool reports should be fixed instead. |
| `bypass/skip-test` | hint | A skipped test: `t.Skip`, `it.skip`, `describe.skip`, `@Disabled`, `@Ignore` and similar. The test should be fixed or deleted. |

## Architecture

![vibekill architecture overview](assets/overview-light.png#gh-light-mode-only)
![vibekill architecture overview](assets/overview-dark.png#gh-dark-mode-only)
