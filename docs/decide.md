# Decision models

Some problems cannot be found by deterministic checks, because they depend on the meaning of the code. For example, the words in a comment can be counted, but a check does not know if the comment is useful. Questions like this can be answered by an AI model. Documentation can be checked in the same way, for example against a set of writing rules.

With `vibekill decide`, a piece of code is sent to a decision model together with a statement, such as "The comment says nothing that the code does not." The model returns the probability that the statement is true. If the probability is high, a hint is printed.

Models are never used by `vibekill check`.

> [!WARNING]
> The code is sent to Google when `vibekill decide` is used. The use of the data is described in the [Gemini API terms](https://ai.google.dev/gemini-api/terms).

## Quick start

1. Create a Gemini API key and set it in the environment:

   ```sh
   export GEMINI_API_KEY=...
   ```

2. Download the questions about documentation from the [question library](../skill/decide.md#questions):

   ```sh
   curl -O https://raw.githubusercontent.com/tsaarni/vibekill/main/skill/questions/docs.yaml
   ```

3. Check the cost of a question. Nothing is sent with `-dry-run`:

   ```sh
   vibekill decide -config docs.yaml -only docs-unneeded-comment -dry-run
   ```

4. Ask the question:

   ```sh
   vibekill decide -config docs.yaml -only docs-unneeded-comment
   ```

The answers are printed as hints:

```text
client/client.go:23:1: hint: comment says nothing that the code does not: delete it (decide/docs-unneeded-comment)

model: gemini-decision-2
requests: 2
hints: 1
input tokens: 700
cost: under $0.0001 ($0.10 per 1M input tokens, paid tier)
```

The hints are sorted by file. If several questions are asked, the code with the most matches is listed first.

If several directories are included, the number of hints [in each directory](#ad-hoc-questions) is shown in a table after the hints.

Questions can be read from several files by repeating `-config`. With `-config -`, they are read from standard input:

```sh
vibekill decide -config - -dry-run <<'EOF'
questions:
  decide/hidden-write:
    view: function
    statement: The function changes a value that its name says it only reads.
    message: rename the function or remove the change
EOF
```

These hints cannot be hidden with `vibekill dismiss`. If the hints are wrong, the wording or the threshold of the question should be changed.

## Project configuration

Questions can be stored in `.vibekill.yaml`. They are then asked on every run of `vibekill decide`, and `-config` is not needed.

With `vibekill decide -diff`, questions are only asked about changed code. The changes in a branch are selected with `-diff=main`.

Questions can be selected with `-only` and excluded with `-skip`:

```sh
vibekill decide -only docs-unneeded-comment
```

## Ad-hoc questions

A question can also be asked directly on the command line. The statement should be true when the code has the problem:

```sh
vibekill decide -view function -statement "The function changes a value that its name says it only reads."
```

Each function is given a score from 0 to 1 by the model. A high score means that the statement is probably true. Functions with a score of at least 0.5 are listed, starting with the highest score.

The number of matches in each directory is shown after the list. This helps to see where something is done in the project, and which directories are different from the others:

```text
directory       matches  total
src/cart              0     41
src/orders            6     52
src/orders/pdf        5      9
```

If the statement is misunderstood by the model, a description of matching and non-matching code can be added:

```sh
vibekill decide -view function -statement "The function talks to the network." \
  -true-when "It opens a connection or calls a client that does." \
  -false-when "It only builds a URL or parses a response."
```

The question is printed as YAML at the end of the output. A useful question can be copied to `.vibekill.yaml`, where a name, a message and a threshold are added to it.

## Question format

```yaml
questions:
  decide/full-sentences:
    view: comment
    statement: The comment above the function has a sentence without a verb.
    message: write the comment as a full sentence
    threshold: 0.8
```

| Field | Meaning |
|---|---|
| `view` | The type of code that the question is about. See [Views](#views). |
| `statement` | A statement that is true when the code has the problem. |
| `message` | The text of the hint. |
| `threshold` | The lowest score that gives a hint. Optional, 0.8 by default. |
| `true-when` | Description of code that has the problem. Optional. |
| `false-when` | Description of code that does not have the problem. Optional. |
| `exported` | With `true`, only exported functions are included. With `false`, only functions that are not exported are included. Optional, for `comment` and `function`. |
| `paths` | Files and directories that are included. Optional. |
| `skip-paths` | Files and directories that are excluded, even if they are included by `paths`. Optional. |

The syntax of `paths` and `skip-paths` is the same [as in overrides](configuration.md#paths). For example, with `skip-paths: [lang, "**/testdata"]`, all code except `lang` and the test data is included. The selection can be limited further by giving directories on the command line. The number of places that each question is asked about is shown with `-dry-run`.

The scores of all code are listed with `vibekill decide -v`, which helps in choosing a threshold. If the hints are correct down to a score of 0.7 and mostly wrong below it, 0.7 is a good threshold. The scores can change slightly depending on the other questions in the same request, so the threshold should be chosen with the same set of questions that is normally used.

### Views

| View | One question for each | The hint is shown at |
|---|---|---|
| `comment` | Function with a comment above it | The comment |
| `function` | Function, with or without a comment, and in TypeScript a statement such as `app.get("/users", (req, res) => ...)` | The function |
| `file` | Code file | Line 1 |
| `test` | Test in a test file | The test |
| `section` | Section of a Markdown file | The heading |

- The whole function or test is sent to the model, together with the comment above it and its annotations or decorators. The file name is not sent.
- For methods in TypeScript, Java and Python, the class header is also sent with `function` and `comment`. It includes the annotations or decorators and the base classes. In Python, class attributes such as `permission_classes = [IsAdmin]` are included too, except those inside an `if`. The header of an outer class is not sent. With `-diff`, methods are not sent if only the class header was changed.
- In TypeScript and JavaScript, `function` also includes statements outside functions where a function is passed to a call. The route and the middleware of a handler are sent with it. If the whole file is wrapped in one call, such as `define([...], function () {...})`, it is sent as one piece. Templates such as ``styled.div`...` `` are skipped.
- Other functions that are part of a value outside a function are skipped by `function`. Examples are `const api = { list: () => ... }`, a class field in TypeScript, and a Go variable.
- Test files are skipped by `comment`, `function` and `file`. Functions without a body, such as abstract methods, are skipped by `comment` and `function`.
- `exported` can only be used with `comment` and `function`. An error is reported if it is used with other views.

The following tests are included in `test`:

| Language | Tests |
|---|---|
| Go | `TestX` functions, but not `TestMain` |
| TypeScript | Calls of `it` and `test`, also with `.only` or `.each` |
| Java | Methods with `@Test`, `@ParameterizedTest` or `@RepeatedTest` |
| Python | Functions and methods in test files with a name that starts with `test` |

Comments inside functions and comments above types cannot be selected.

#### Files

The `file` view is meant for problems that cannot be seen in a single function, such as a table outside the functions, or a file with too many responsibilities:

```sh
vibekill decide -view file -statement "The file holds two or more unrelated topics."
```

- The `function` view should be used when it is enough for the question, because it is more accurate. In one test, `function` found code that reads files, starts programs or uses the network in 23 files. With `file`, 6 of them were missed.
- When a single thing is searched for, the statement should start with "At least one function, variable or constant in the file". In a test with three tables outside functions, two were found with this wording, and none with "The file contains".
- With `-diff`, the whole file is sent even if only one line was changed.
- If a request is rejected, the run is stopped and the name of the file is shown in the error. The file can be excluded with `skip-paths`.

#### Sections

The `section` view is used for `.md` and `.mdx` files. A section consists of a heading and the text up to the next heading, including tables and code blocks. The parent headings are also sent to the model, because a title such as "Options" is not clear alone. In a test with six READMEs, 20 of 27 sections about installation were recognised with the parent headings, and 12 without them.

In this example, the user manual should describe all coding agents in general. The question finds sections where a specific agent is named:

```yaml
questions:
  decide/manual-names-agent:
    view: section
    paths: [docs/manual]
    statement: At least one sentence in the section names a specific coding agent, such as Claude, Copilot or Codex.
    message: describe what is the same for all agents
```

- If one sentence is enough for a hint, the statement should start with "At least one sentence in the section". Otherwise the section is judged as a whole, and single sentences are missed.
- `paths` should be set. Without it, a request is sent for every section in the repository, including changelogs and old versions. The number of requests is shown with `-dry-run`.
- Directories that start with a dot, such as `.github` and `.claude`, are included. `vendor` and `node_modules` are skipped.
- Text before the first heading is treated as a section. Headings without any text of their own are skipped.
- Generated files are skipped if they start with an HTML comment that says they were generated.
- In MDX, an empty line is needed between a tag such as `<Note>` and a heading. Otherwise the heading does not start a new section.

### Mapping to the Gemini API

Each request contains one piece of code and all questions about it. The type of the questions is `noul`, which means that a probability is returned.

| vibekill | Gemini Decisions API |
|---|---|
| The code selected by `view` | `input` |
| `statement` | `instructions` |
| `true-when` | `criteria.true_description` |
| `false-when` | `criteria.false_description` |
| Score | `noul` in the answer |

The other fields are only used by `vibekill` and are not sent.

## Cost

One request is sent for each function, file, test or section. It contains all questions about that code, even if they come from several `-config` files. For example, 100 requests are sent for two questions about 100 functions. If the same code is needed by several views, such as `function` and `comment`, the request is shared.

The code is only counted once per request, so an extra question only adds the cost of its own text. It is cheaper to ask all questions in one run, because the code is sent again in every run.

The cost is estimated with `-dry-run`. With `-dry-run -v`, the code that would be sent is printed too. After a run, the number of tokens counted by Google is shown in the summary. The free tier costs nothing.

## Exit codes

- 0: the run succeeded, with or without hints.
- 2: the key is missing or a request failed. No hints are printed.

If the model refuses to answer questions about a piece of code, a warning is printed and the run continues. None of the questions about that code are answered.
