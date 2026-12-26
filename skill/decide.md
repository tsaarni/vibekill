# vibekill decide

Needs an API key. `-dry-run` prints the model and its server, and an error names the variable if the key is missing. Use it to choose what to read in code that is too large to read. Use `grep` or another `vibekill` command if they can find the answer.

```sh
vibekill decide -config <directory of this skill>/questions/errors.yaml -only errors-hidden-failure -dry-run src
vibekill decide -view function -statement "The function decides whether a customer gets a discount." -dry-run src
```

- `-dry-run` prints the cost and sends nothing. Run it first.
- Without `-only`, all questions of the file are asked. Each one costs extra.
- Ask about the same code in one run. A second run pays for the code again. `-config` can be repeated.
- `-diff` asks only about changed code.
- If the wrong code matches, add `-true-when` and `-false-when`.

## Questions

- [architecture.yaml](questions/architecture.yaml): which part of the project does what
- [docs.yaml](questions/docs.yaml): comments and documentation to improve
- [errors.yaml](questions/errors.yaml): problems that the program does not report
- [security.yaml](questions/security.yaml): code to read in a security review

The thresholds are set for Gemini Decision 2, the default model. With another model, check the scores with `-v` and choose them again.

## Matches

- A match is a guess, and code without a match can still have the problem. Read the code and its callers before you report anything.
- Report how many matches you did not read.
- The model sees one function with the header of its class. It does not see callers, base classes, middleware, route tables or settings.
- Not asked about: functions in a value outside a function, such as `const api = { list: () => ... }` or `Run: func() {...}` in a Go variable.

## Security review

1. Ask `security-entry-point,security-access-rule,security-admin-action` about the whole project.
2. Ask the other questions that fit only about the directories that matter.
3. Look for the access check in the callers of code that matches `security-entry-point` or `security-admin-action` but not `security-access-rule`.

## Keep a question

Suggest a useful question for `.vibekill.yaml`. `vibekill decide -diff` then asks it about each change. Use `-v` to see all scores and choose the `threshold`, and `skip-paths` for the places where a match is right.
