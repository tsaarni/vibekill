---
name: vibekill
description: Check code you write in Go, TypeScript or Java for the habits of coding agents (long comments in code, copied functions, growing files and functions, swallowed errors) and fix what it finds. Use when you start a coding session in a repository, and after each change before you report it done.
---

# vibekill

```sh
# once, if vibekill is not on PATH
go install github.com/tsaarni/vibekill/cmd/vibekill@latest

# before your first edit
vibekill -mark

# after each change, until it reports no findings
vibekill -diff

# a hint that is wrong here, with why the code is right as it is
vibekill -judge path/file.go:42 -reason "..."
vibekill -judge path/file.go:42:similar-func -reason "..."   # when the line has more than one finding
```

For each finding, do what its message says. Errors can't be judged.
