# vibekill

`vibekill` is a linter for code written by coding agents. It finds copied functions, comments that repeat the code, functions that have grown too large, and other problems.

It supports Go, TypeScript, JavaScript, Java and Python.

## Quick start

Install `vibekill` with Go:

```sh
go install github.com/tsaarni/vibekill/cmd/vibekill@latest
```

Check all code in the current directory:

```sh
vibekill check -v
```

Files that git ignores are left out, unless you name such a file or directory in the command.

It prints one line for each problem, with the name of the check at the end:

```text
net/flow.go:12:3: error: comment has 30 words, max 25; 3 of 4 code comments in this file are long: shorten them (comment/too-long)
net/addr.go:6:1: hint: addrPort looks like Flow at net/flow.go:8 (1.00, both call .Unmap, netip.AddrFromSlice, netip.AddrPortFrom): reuse it if it does the same (reuse/similar-func)
web/app.ts:6:5: hint: caught error is ignored: handle it or rethrow it (error/empty-catch)
```

- An **error** fails the build.
- A **hint** can be wrong, so it does not fail the build. Hints are shown with `-v` or `-diff`.

After the findings, `vibekill` prints short instructions that tell the agent what to do with them.

To check only the lines you have changed since the last commit, use `-diff`:

```sh
vibekill check -diff
```

Add this command to the lint step of your build. The agent then sees the findings each time it builds.

To check all changes of a branch, use `vibekill check -diff=main`.

If a hint is wrong, hide it with `vibekill dismiss` and say why:

```sh
vibekill dismiss net/addr.go:6:reuse/similar-func -reason "parses a flow key, not an address"
```

The reason is saved in `.vibekill-dismissed`. Commit this file with your code.

To change the level or the limit of a check, create `.vibekill.yaml` at the root of your repository. Write only what you want to change:

```yaml
checks:
  comment/missing: error    # error, hint or off
settings:
  size/file: {lines: 1000}
```

## Commands

| Command | What it does |
|---|---|
| `vibekill check` | Finds problems in the code. |
| `vibekill dismiss` | Hides a wrong hint. |
| `vibekill deps` | Shows which directories import which. |
| `vibekill explain` | Shows which imports your rules allow. |
| `vibekill decide` | Asks a decision model questions about the code. |
| `vibekill config` | Prints the default settings. |

Run `vibekill <command> -h` to see the flags of a command.

## Documentation

- [Checks](docs/checks.md): all checks and what they report.
- [Configuration](docs/configuration.md): levels, limits, overrides and false positives.
- [Import rules](docs/import-rules.md): control which directories may import each other.
- [Decision models](docs/decide.md): find problems that deterministic checks cannot detect.

## Architecture

Each language is parsed into the same model, and the checks read only that model.

![Overview of the architecture](docs/assets/overview-light.png#gh-light-mode-only)
![Overview of the architecture](docs/assets/overview-dark.png#gh-dark-mode-only)
