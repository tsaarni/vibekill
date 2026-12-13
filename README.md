# vibekill

`vibekill` checks Go, TypeScript and Java code written by coding agents using Tree-sitter ([`gotreesitter`](https://github.com/odvcencio/gotreesitter)). It finds code that is overcommented, comments that are missing, too long or only repeat the code, silenced linters and skipped tests, swallowed errors, code that repeats a function the repository already has, files and types that keep growing past a size limit, and names exported without need.

Run it on what changed since the last commit, such as after each turn of a coding agent:

```sh
go run github.com/tsaarni/vibekill/cmd/vibekill@latest -diff HEAD ./...
```

```text
net/flow.go:21:3: error: comment has 41 words, max 25; 4 of 5 code comments in this change are long: shorten them (comment-length)

Hints may be false positives. Judge each one and change the code only where it makes the code better.
net/flow.go:12:6: hint: Flow looks like addrPort at net/addr.go:9 (0.72, both call .Unmap, netip.AddrFromSlice, netip.AddrPortFrom): reuse it if it does the same (similar-func)
web/app.ts:14:4: hint: catch block swallows error without handling it (empty-catch)
```

## Supported Languages

- **Go** (`.go`)
- **TypeScript & TSX** (`.ts`, `.tsx`, excluding `.d.ts`)
- **Java** (`.java`)

Mixed Go, TypeScript, and Java repositories are checked in one run automatically, with passes isolated per language. Use `-lang go`, `-lang ts`, or `-lang java` to restrict a run to specific languages.

## Usage & Configuration

- Errors make the exit code `1`. Hints never fail; they point at something worth a look.
- With `-diff HEAD` (or `-diff main` for a whole branch), only findings on changed lines are reported. Shown hints are recorded per worktree in `.git/vibekill-seen` (keyed by check, file, declaration, and message) so consecutive runs only show new hints; `-all` shows repeated hints again. Without `-diff`, the whole tree is checked and hints are hidden unless `-v` is passed.
- Each check is `error`, `hint` or `off`, configured in `.vibekill.yaml` (or `-config path`).
- `vibekill -checks` lists every check with its setting and description; `vibekill -defaults` prints the full default configuration (also in [default.yaml](cmd/vibekill/default.yaml)).
- Use `-disable name1,name2` to skip specific checks on a run.

## Architecture

![vibekill architecture overview](assets/overview-light.png#gh-light-mode-only)
![vibekill architecture overview](assets/overview-dark.png#gh-dark-mode-only)

