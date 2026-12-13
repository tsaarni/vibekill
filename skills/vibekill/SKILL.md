---
name: vibekill
description: Checks Go, TypeScript and Java changes for the habits of coding agents, such as long comments, regenerated code and growing functions. Use it whenever you change code in these languages, before you report the work done or commit, even if the user does not mention vibekill.
compatibility: Needs the vibekill command on PATH and a git repository.
---

# vibekill

```sh
vibekill -mark     # before your first edit, so that findings the code has now don't count as yours
vibekill -diff     # after each change: checks only what changed since the mark
```

Run `vibekill -diff` until it reports no findings, then report the work done. Small checks after each change are easier to act on than one at the end.

## Findings

Errors fail the run: fix them. Hints point at code worth a second look and can be wrong. Read the code a hint points at, then do what its message says where that makes the code clearer or removes a duplicate. Where it would not, record why the code is right:

```sh
vibekill -judge path/file.go:42 -reason "..."               # the one finding on the line
vibekill -judge path/file.go:42:similar-func -reason "..."  # one of several on the line
```

Judgments go to `.vibekill-judged`, which is committed and read by reviewers, so the reason says why the code is right here; "too much work" is not one. Don't make a hint go away without making the code better: renaming, inlining a helper or moving code to fall under a limit leaves the problem and hides it from the reviewer.

## Other runs

- `vibekill -diff=main` checks a whole branch, such as before opening a pull request.
- `vibekill -mark` again when you start a new task in the same worktree.
