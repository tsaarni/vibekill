# Configuration

The configuration is read from `.vibekill.yaml` at the root of the repository. Only the changes from the defaults are needed in the file.

- `vibekill config` prints the default configuration with comments.
- `vibekill config -checks` lists the checks with their levels in the current project and the languages they support.

## Checks

The level and the settings of each check are set under `checks`:

```yaml
checks:
  pattern/getter: off                         # only the level: error, hint or off
  size/too-big: {file-lines: 1000}            # only a setting
  comment/too-long: {level: hint, words: 40}  # both
```

Values that are left out are not changed. In this example, the level and the other limits of `size/too-big` stay the same.

## Overrides

The checks can be changed for some files or languages with `overrides`:

```yaml
overrides:
  - paths: [web]                          # longer comments are allowed in web
    checks:
      comment/too-long: {words: 40}
  - paths: [web/legacy, "**/testdata"]    # the length of comments is not checked
    checks: {comment/too-long: off}
  - langs: [typescript]                   # large TypeScript code fails the build
    checks: {size/too-big: error}
```

- Files and directories are selected with [`paths` and `skip-paths`](#paths).
- `langs` can be `go`, `typescript`, `java`, `python` and `markdown`. `typescript` includes JavaScript.
- An override needs at least one of `paths`, `skip-paths` and `langs`. If more than one is given, a file must match all of them.
- A check cannot be turned on or configured for a language that it does not support. The supported languages are listed in [Checks](checks.md).
- If the same level or setting is changed by several overrides, the last one is used. In the example, `web/legacy` matches the first two overrides, and the check is turned off by the second one.

The level of a check can be changed for single files. For example, a check can be turned off in tests:

```yaml
overrides:
  - paths: ["**/*_test.go"]
    checks: {comment/too-many: off}
```

Settings can only be changed for whole directories, because all files in a directory are checked together. Four checks compare code between directories, so their settings cannot be changed with overrides: `reuse/copied`, `pattern/param-clump`, `pattern/empty-args` and `dependency/rule`.

## Paths

Paths are written in the same way in [overrides](#overrides) and in the [questions](decide.md) of `vibekill decide`:

```yaml
paths: [web, "**/testdata"]
skip-paths: [web/legacy, web/cart/data.ts]
```

Here, `web` and all `testdata` directories are selected, except `web/legacy` and `web/cart/data.ts`. If `paths` is left out, everything except `skip-paths` is selected.

| Path | Selects |
|---|---|
| `web` | The directory `web` in the root of the repository and everything in it |
| `web/cart/data.ts` | One file |
| `web/*/old` | `web/cart/old` and `web/shop/old`, but not `web/old` |
| `"*.go"` | Go files directly in the root |
| `"**/*.go"` | All Go files |
| `"app/[id]"` | A directory with the name `[id]`. Only `*` and `**` are special. |

- In YAML, quotes are needed around a path that starts with `*` or contains brackets.
- A path without `*` must exist. Otherwise an error is reported.

The same syntax is used in [import rules](import-rules.md#rule-syntax), but `**` is not supported there.

## Agent prompt

The text printed after the findings is meant for the coding agent. It can be changed with `prompt`. If `prompt` is empty, nothing is printed:

```yaml
prompt: |
  Fix the errors before continuing.
```

## Configuration files

Another file can be used instead of `.vibekill.yaml` with `-config`. The flag can be repeated. Later files override the earlier ones:

```sh
vibekill check -config base.yaml -config strict.yaml
```

With `-config -`, the configuration is read from standard input. This is useful for trying a setting together with the project configuration, without creating a new file:

```sh
vibekill check -config .vibekill.yaml -config - <<'EOF'
checks:
  size/too-big: {file-lines: 300}
EOF
```

## Check selection

Checks can be selected with `-only` and excluded with `-skip`:

```sh
vibekill check -v -only reuse/copied,size/too-big
vibekill check -v -only reuse    # all checks of the group reuse
```

## Baseline

A baseline is used to hide existing findings, so that only new ones are shown. It is recorded before the work is started:

```sh
vibekill check -mark
```

After that, `vibekill check -diff` compares the code with the baseline instead of the last commit.

## False positives

A wrong hint can be hidden with `vibekill dismiss`. The location, the name of the check and a reason are required:

```sh
vibekill dismiss net/addr.go:6:reuse/similar-func -reason "parses a flow key, not an address"
```

The hint is saved in `.vibekill-dismissed`. This file should be committed, so that the reasons can be reviewed by others.

The hint stays hidden if the code is moved within the file. It is shown again if the function or the file is renamed.

- `vibekill dismiss -list` shows the hidden hints and their reasons.
- `vibekill dismiss -prune` removes entries that are no longer needed.

Errors cannot be dismissed.
