# vibekill

## Design

- Prefer clean design over compatibility in the Go code: change any internal API and update every caller. Keep no aliases, dual fields or deprecation notes. Use one name for one thing everywhere.
- Ask the user before changing the format of `.vibekill.yaml` or `.vibekill-judged`.

## Build and test

- `gofmt -l .` prints nothing, and `go vet ./...`, `go test ./...` and `go run ./cmd/vibekill -diff .` pass.
- After a change to the output, `go test ./cmd/vibekill -run ReadmeExample -update` rewrites the README example.

## Writing

Write simple, direct technical English. No filler words, marketing tone, em dashes in prose, or dramatic contrasts such as "not X, but Y". This covers code comments, judgment reasons, commit messages and the README.

Write doc comments from the caller's view: what it is for, side effects, failure modes, defaults, what an empty or zero value means.

## Commits

Commit messages are a short title with no description. When a change is complete, offer to commit it and suggest the title.
