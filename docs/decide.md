# Decision models

This guide is a reference for coding agents. `vibekill decide` sends code and statements about it to a decision model. The model scores each statement from 0 (false) to 1 (true), and a high score is printed as a hint. It is meant for questions about the meaning of code, which deterministic checks cannot answer. `vibekill check` never uses a model.

## Usage

The model is `default-model` in the [configuration](configuration.md#decision-models). The API key is read from `GEMINI_API_KEY`, or `OPENROUTER_API_KEY` or `TYPESAFE_API_KEY` for models on these servers. `-dry-run` needs no key, sends nothing and prints the estimated cost.

All questions about the same code should be asked in one run. Each function, file, test or section is one request with all its questions, and the code is paid for once per request. A second run pays for the code again. Several questions can be given in a heredoc:

```sh
vibekill decide -config - -dry-run src <<'EOF'
questions:
  decision/hidden-write:
    view: function
    statement: The function changes a value that its name says it only reads.
    message: rename the function or remove the change
  decision/mixed-tasks:
    view: function
    statement: The function does two or more unrelated tasks.
    message: split the function
EOF
```

A single statement can be tried without a file. Code with a score of at least 0.5 is listed and counted by directory, and the question is printed as YAML:

```sh
vibekill decide -view function -statement "The function talks to the network." \
  -true-when "It opens a connection or calls a client that does." \
  -false-when "It only builds a URL or parses a response." src
```

| Flag | Effect |
|---|---|
| `-config file` | Reads questions from a file instead of `.vibekill.yaml`. Can be repeated. `-` is standard input. |
| `-model openrouter-jev` | Asks another model. |
| `-only`, `-skip` | Select or exclude questions by name, separated by commas. |
| `-diff`, `-diff=main` | Asks only about code changed since the last commit, or in the branch. |
| `-v` | Lists all scores. With `-dry-run`, prints the code that would be sent. |

Ready-made questions are in the [question library](../skill/decide.md#questions). Questions in `.vibekill.yaml` are asked on every run without `-config`.

The hints cannot be dismissed. If they are wrong, the statement or the threshold should be changed.

The exit code is 0 with or without hints, and 2 if the key is missing or a request failed. If the model refuses to answer about some code, a warning is printed and the run continues.

## Question format

| Field | Meaning |
|---|---|
| `view` | The type of code to ask about. |
| `statement` | A statement that is true when the code has the problem. |
| `message` | The text of the hint. |
| `threshold` | The lowest score that gives a hint. The default is 0.8. |
| `true-when`, `false-when` | Descriptions of code that has or does not have the problem. Optional. |
| `exported` | `true` selects only exported functions, `false` only the others. Only for `comment` and `function`. |
| `paths`, `skip-paths` | Files and directories to include or exclude, [as in overrides](configuration.md#paths). |

The threshold is chosen from the scores printed with `-v`. It fits only one model, so it must be chosen again if the model is changed. The other questions in a request can change a score slightly, so the usual set of questions should be asked together.

## Views

| View | Selects |
|---|---|
| `comment` | Functions with a comment above them |
| `function` | Functions, and in TypeScript also statements that pass a function to a call, such as `app.get("/users", (req, res) => ...)` |
| `file` | Code files |
| `test` | Tests in test files |
| `section` | Sections of `.md` and `.mdx` files, with the headings above them |

- The code is sent with its comment and its annotations or decorators, but without the file name. Methods in TypeScript, Java and Python also get the class header.
- `comment`, `function` and `file` skip test files. `comment` and `function` skip functions without a body.
- `function` skips functions inside a value, such as `const api = { list: () => ... }`, a class field in TypeScript or a Go variable.
- Comments inside functions and above types cannot be selected.
- `function` is more accurate than `file`. `file` is meant for what no single function shows, such as a table outside the functions. With `-diff`, one changed line sends the whole file.
- For `file`, a statement about one thing should start with "At least one function, variable or constant in the file". For `section`, it should start with "At least one sentence in the section". Otherwise the text is judged as a whole and single cases are missed.
- `section` should be limited with `paths`, because every section in the repository is a request, also in changelogs. Generated files and headings without text are skipped.
