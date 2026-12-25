# vibekill

`vibekill` is a linter for code written by coding agents. It finds copied functions, comments that repeat the code, functions that have grown too large, and other problems.

It supports Go, TypeScript, JavaScript, Java and Python. It also finds broken links in Markdown files.

## Quick start

`vibekill` is installed with Go:

```sh
go install github.com/tsaarni/vibekill/cmd/vibekill@latest
```

All code in the current directory is checked with:

```sh
vibekill check -v
```

One line is printed for each problem, with the name of the check at the end:

```text
net/flow.go:12:3: error: comment has 30 words, max 25; 3 of 4 code comments in this file are long: shorten them (comment/too-long)
net/addr.go:6:1: hint: addrPort looks like Flow at net/flow.go:8 (1.00, both call .Unmap, netip.AddrFromSlice, netip.AddrPortFrom): reuse it if it does the same (reuse/similar-func)
web/app.ts:6:5: hint: caught error is ignored: handle it or rethrow it (error/ignored)
```

- An **error** fails the build. The exit code is 1.
- A **hint** may be wrong, so it does not fail the build. Hints are only shown with `-v` or `-diff`.

Short instructions for the coding agent are printed after the findings.

Files ignored by git and other git worktrees are skipped, unless they are named in the command.

With `-diff`, only the lines changed since the last commit are checked:

```sh
vibekill check -diff
```

This command can be added to the lint step of the build, so that the agent sees the findings every time it builds the project.

All changes in a branch are checked with `vibekill check -diff=main`.

A wrong hint can be hidden with `vibekill dismiss`. A reason is required:

```sh
vibekill dismiss net/addr.go:6:reuse/similar-func -reason "parses a flow key, not an address"
```

The reason is saved in `.vibekill-dismissed`, which should be committed with the code.

The checks are configured in `.vibekill.yaml` at the root of the repository. Only the changes from the defaults are needed in the file:

```yaml
checks:
  comment/missing: error              # the level: error, hint or off
  size/too-big: {file-lines: 1000}    # a setting
```

## Commands

| Command | What it does |
|---|---|
| `vibekill check` | Finds problems in the code. |
| `vibekill dismiss` | Hides a wrong hint. |
| `vibekill stats` | Counts lines, functions and the findings of each check. |
| `vibekill deps` | Shows the imports between directories. |
| `vibekill explain` | Shows which imports are allowed by the import rules. |
| `vibekill decide` | Asks a decision model questions about the code and the documentation. |
| `vibekill config` | Prints the default configuration. |

The flags of a command are listed with `vibekill <command> -h`.

## Documentation

- [Checks](docs/checks.md): list of all checks.
- [Configuration](docs/configuration.md): levels, settings, overrides and false positives.
- [Import rules](docs/import-rules.md): rules for imports between directories.
- [Decision models](docs/decide.md): problems that cannot be found by deterministic checks.

## Architecture

All languages are parsed into a shared model. The checks only use this model.

![Overview of the architecture](docs/assets/overview-light.png#gh-light-mode-only)
![Overview of the architecture](docs/assets/overview-dark.png#gh-dark-mode-only)
