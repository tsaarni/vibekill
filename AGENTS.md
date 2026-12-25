# vibekill

## Design

- Prefer clean design over compatibility in the Go code: change any internal API and update every caller. Keep no aliases, dual fields or deprecation notes. Use one name for one thing everywhere.
- Ask the user before changing the format of `.vibekill.yaml` or `.vibekill-dismissed`.
- When a code change is complete, consider whether the design can be simpler and more elegant, and offer to improve it. Then offer to commit.

## Build and test

- `gofmt -l .` prints nothing, and `go vet ./...`, `go test ./...` and `go run ./cmd/vibekill check -diff .` pass.
- After a change to the output, update the examples in the README and in `docs/`. A test checks the example in the README.

## Tests

- Test what the tool promises its users. Do not keep a test only because a bug or a review finding led to it.
- Prefer adding a case to an existing test. Test a check once, through one language or a stub, and in the other languages only what their parsers add.

## Writing

These rules cover code comments, dismissal reasons, commit messages, the README and the guides in `docs/`.

- Write simple, direct technical English in a neutral tone. Join related facts into normal sentences. Avoid filler words, marketing tone, em dashes in prose, and dramatic contrasts such as "not X, but Y".
- Write each comment as a full sentence with a subject and a verb, such as "The reuse/copied check reports functions that copy another one."
- Write doc comments from the caller's view. Say what it is for, its side effects, failure modes and defaults, and what an empty or zero value means.
- Write commit messages as a short title with no description.
- Keep `docs/decide.md` under 5000 bytes (`wc -c`). It is a reference for coding agents: write only what an agent needs to ask questions correctly and at low cost. To add something, shorten or remove something else.
