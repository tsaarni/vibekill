# Configuration

`vibekill` reads `.vibekill.yaml` at the root of your repository. Write only what you want to change. Everything else keeps its default.

- `vibekill config` prints all defaults with comments.
- `vibekill config -checks` lists the checks, their levels in your project and the languages that they read.

## Checks

`checks` says how each check behaves:

```yaml
checks:
  pattern/getter: off                         # only the level: error, hint or off
  size/too-big: {file-lines: 1000}            # only a setting
  comment/too-long: {level: hint, words: 40}  # both
```

What you leave out keeps its value. Here, `size/too-big` keeps its level and its other limits.

## Overrides

Use `overrides` to change `checks` for some files or languages:

```yaml
overrides:
  - paths: [web]                          # in web, longer comments are fine
    checks:
      comment/too-long: {words: 40}
  - paths: [web/legacy, "**/testdata"]    # here, comments are not checked for length
    checks: {comment/too-long: off}
  - langs: [typescript]                   # in TypeScript, large code fails the build
    checks: {size/too-big: error}
```

- `paths` and `skip-paths` select [files and directories](#paths).
- `langs` can be `go`, `typescript`, `java`, `python` and `markdown`. `typescript` includes JavaScript.
- An override needs at least one of `paths`, `skip-paths` and `langs`. With several, a file must match them all.
- An override for `langs` cannot turn on or set up a check that reads none of them. [Checks](checks.md) shows what each check reads.
- If several overrides change the same level or setting for a file, the last one wins. Above, `web/legacy` is in `web` too, but the second override turns the check off.

An override can change the level of a check for single files, for example to turn it off in tests:

```yaml
overrides:
  - paths: ["**/*_test.go"]
    checks: {comment/too-many: off}
```

It can change the settings only for whole directories, because a check looks at all files of a directory together. Four checks compare code across directories, so their settings are the same everywhere: `reuse/copied`, `pattern/param-clump`, `pattern/empty-args` and `dependency/rule`.

## Paths

[Overrides](#overrides) and the [questions](decide.md) of `vibekill decide` select code in the same way:

```yaml
paths: [web, "**/testdata"]
skip-paths: [web/legacy, web/cart/data.ts]
```

This selects `web` and all `testdata` directories, but not `web/legacy` or `web/cart/data.ts`. Without `paths`, everything is selected except `skip-paths`.

| Path | Selects |
|---|---|
| `web` | The directory `web` in the root of the repository, with everything in it |
| `web/cart/data.ts` | One file |
| `web/*/old` | `web/cart/old` and `web/shop/old`, but not `web/old` |
| `"*.go"` | Go files directly in the root |
| `"**/*.go"` | All Go files |
| `"app/[id]"` | A directory with the name `[id]`. Only `*` and `**` are special. |

- Put a path in quotes if it starts with `*` or has brackets. YAML needs them.
- A path without `*` must exist. A misspelled path is an error.

[Import rules](import-rules.md#rule-syntax) use the same syntax, but without `**`.

## Agent prompt

The text after the findings is for the coding agent. Set `prompt` to change it, or make it empty to print nothing:

```yaml
prompt: |
  Fix the errors before you continue.
```

## Configuration files

Use `-config` to read another file instead of `.vibekill.yaml`. If you give several, each one changes what the files before it say:

```sh
vibekill check -config base.yaml -config strict.yaml
```

Use `-config -` to read the settings from standard input. This tries a setting on top of the project's own, without a new file:

```sh
vibekill check -config .vibekill.yaml -config - <<'EOF'
checks:
  size/too-big: {file-lines: 300}
EOF
```

## Check selection

Run only some checks with `-only`, or leave some out with `-skip`:

```sh
vibekill check -v -only reuse/copied,size/too-big
vibekill check -v -only reuse    # all checks of the group reuse
```

## Baseline

A baseline hides the findings that the code has now, so that you see only new ones. Record it before you start to work:

```sh
vibekill check -mark
```

After that, `vibekill check -diff` compares your code with the baseline and not with the last commit.

## False positives

To hide a wrong hint, give its place, the name of the check and a reason:

```sh
vibekill dismiss net/addr.go:6:reuse/similar-func -reason "parses a flow key, not an address"
```

The hint is saved in `.vibekill-dismissed`. Commit this file, so that others can review the reasons.

You can move the code within the file, and the hint stays hidden. If you rename the function or the file, the hint is shown again.

- `vibekill dismiss -list` shows the hidden hints and their reasons.
- `vibekill dismiss -prune` removes entries that match no hint any more.

Errors cannot be dismissed.
