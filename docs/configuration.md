# Configuration

`vibekill` reads `.vibekill.yaml` at the root of your repository. Write only what you want to change. Everything else keeps its default.

- `vibekill config` prints all defaults with comments.
- `vibekill config -checks` lists the checks and their levels in your project.

## Checks

`checks` says how each check behaves:

```yaml
checks:
  pattern/getter: off                         # only the level: error, hint or off
  size/file: {lines: 1000}                    # only a setting
  size/func: {level: error, complexity: 20}   # both
```

What you leave out keeps its value. Here, `size/file` keeps its level.

## Overrides

Use `overrides` to change `checks` for some files or languages:

```yaml
overrides:
  - paths: [web]
    checks:
      comment/too-long: {words: 40}
  - paths: [web/legacy, "**/testdata"]
    checks: {comment/too-long: off, comment/missing: off}
  - langs: [typescript]
    checks: {size/func: error}
```

- `paths` and `skip-paths` select [files and directories](#paths).
- `langs` can be `go`, `typescript`, `java` and `python`. `typescript` includes JavaScript.
- A file must match all of `paths`, `skip-paths` and `langs` that the override has. It needs at least one of them.
- If several overrides change the same level or setting for a file, the last one is used.

These checks compare files across directories, so an override cannot change their settings: `reuse/copied-block`, `pattern/param-clump`, `pattern/empty-args` and `dependency/rule`.

Settings apply to whole directories, because a check compares the files of a directory. An override that changes only levels can also select some files of a directory, for example to turn a check off in the tests:

```yaml
overrides:
  - paths: ["**/*_test.go"]
    checks: {comment/too-many: off}
```

## Paths

[Overrides](#overrides) and the [questions](decide.md) of `vibekill decide` select code in the same way:

```yaml
paths: [web, "**/testdata"]
skip-paths: [web/legacy, web/cart/data.ts]
```

- `paths` selects files, and directories with everything in them. Without it, everything is selected.
- `skip-paths` leaves out files and directories, even if `paths` includes them.
- A path is relative to the root of the repository, so `*.go` selects only files directly in the root, and `**/*.go` selects them everywhere.
- `*` matches a part of one name, and `**` matches any number of directories. All other characters are plain, as in `app/[id]`. YAML needs quotes around a path that starts with `*` or has brackets.
- A path without `*` has to exist, so that a misspelled one is found.

[Import rules](import-rules.md#rule-syntax) are written in the same way, but without `**`, as each directory that matches has a rule of its own.

## Agent prompt

The text after the findings is for the coding agent. Set `prompt` to change it, or make it empty to print nothing:

```yaml
prompt: |
  Fix the errors before you continue.
```

## Configuration files

Use `-config` to read another file in place of `.vibekill.yaml`. You can repeat it. A later file changes the entries of an earlier one:

```sh
vibekill check -config base.yaml -config strict.yaml
```

## Check selection

Run only some checks with `-only`, or leave some out with `-skip`:

```sh
vibekill check -only reuse/copied-func,api/new
```

## Baseline

A baseline hides the findings that exist now. Record it before you start to work:

```sh
vibekill check -mark
```

After that, `vibekill check -diff` compares your code with the baseline.

## False positives

Hide a wrong hint with its place, the name of the check and a reason:

```sh
vibekill dismiss net/addr.go:6:reuse/similar-func -reason "parses a flow key, not an address"
```

The hint is saved in `.vibekill-dismissed`. Commit this file, so that others can review the reasons.

You can move the code within the file, and the hint stays hidden. If you rename the function or the file, the hint is shown again.

- `vibekill dismiss -list` shows the hidden hints and their reasons.
- `vibekill dismiss -prune` removes entries that match no hint any more.

Errors cannot be dismissed.
