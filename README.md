# vibekill

`vibekill` checks Go, TypeScript and Java code written by coding agents using Tree-sitter ([`gotreesitter`](https://github.com/odvcencio/gotreesitter)). It finds code that is overcommented, comments that are missing, too long or only repeat the code, silenced linters and skipped tests, swallowed errors, code that repeats a function the repository already has, files and types that keep growing past a size limit, and names exported without need.

Run it in the repository on what changed since the last commit, such as after each turn of a coding agent. It checks the current directory, or the directories given as arguments:

```sh
go run github.com/tsaarni/vibekill/cmd/vibekill@latest -diff
```

```text
net/flow.go:21:3: error: comment has 41 words, max 25; 4 of 5 code comments in this change are long: shorten them (comment-length)

Hints may be false positives. Change the code where it makes the code better; record a false positive with -judge file:line -reason why.
net/flow.go:12:6: hint: Flow looks like addrPort at net/addr.go:9 (0.72, both call .Unmap, netip.AddrFromSlice, netip.AddrPortFrom): reuse it if it does the same (similar-func)
web/app.ts:14:4: hint: catch block swallows error without handling it (empty-catch)
```

To have a coding agent run it, give the agent the skill in [skills/vibekill/SKILL.md](skills/vibekill/SKILL.md), for example by copying the directory to `~/.claude/skills/` for Claude Code.

## Supported Languages

- **Go** (`.go`)
- **TypeScript & TSX** (`.ts`, `.tsx`, excluding `.d.ts`)
- **Java** (`.java`)

Mixed Go, TypeScript, and Java repositories are checked in one run automatically, with passes isolated per language. Use `-lang go`, `-lang ts`, or `-lang java` to restrict a run to specific languages.

## Usage & Configuration

- Errors make the exit code `1`. Hints never fail; they point at something worth a look.
- With `-diff`, only findings on lines changed since the last commit are reported; `-diff=main` checks a whole branch. Without `-diff`, the whole tree is checked and hints are hidden unless `-v` is passed.
- `vibekill -mark` records the start of a session: a snapshot of the working tree and its findings, kept in the git directory. `-diff` then checks the lines changed since the mark instead of since the last commit, and leaves out the findings the mark already had. Size ratchets (`big-file`, `big-type`, `big-func`) still report growth.
- `vibekill -judge file:line[:check] -reason "why"` records a hint as a false positive in `.vibekill-judged`, which is committed so reviewers see it. A judgment is keyed by check, file, declaration and message with numbers left out, so it survives line moves. Errors can't be judged. Full runs count judgments that no longer match a finding; `-prune` removes them.
- Each check is `error`, `hint` or `off`, configured in `.vibekill.yaml` (or `-config path`).
- `vibekill -checks` lists every check with its setting and description; `vibekill -defaults` prints the full default configuration (also in [default.yaml](cmd/vibekill/default.yaml)).
- Use `-disable name1,name2` to skip specific checks on a run.

## Architecture

![vibekill architecture overview](assets/overview-light.png#gh-light-mode-only)
![vibekill architecture overview](assets/overview-dark.png#gh-dark-mode-only)

