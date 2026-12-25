# Decision models

Some problems depend on what the code means, which a deterministic algorithm cannot determine. One example is whether a comment tells the reader anything that the code does not.

`vibekill decide` uses a decision model to find such problems. The model gets a statement about the code and returns the probability that it is true.

`vibekill check` never uses a model.

> [!WARNING]
> `vibekill decide` sends your code to Google. Read the [Gemini API terms](https://ai.google.dev/gemini-api/terms) to see how Google uses it.

## Quick start

1. Create an API key for Gemini and set it:

   ```sh
   export GEMINI_API_KEY=...
   ```

2. Download a question from the [question library](../decide/questions):

   ```sh
   curl -O https://raw.githubusercontent.com/tsaarni/vibekill/main/decide/questions/unneeded-comment.yaml
   ```

3. See what it would cost. This sends nothing:

   ```sh
   vibekill decide -config unneeded-comment.yaml -dry-run
   ```

4. Ask the question:

   ```sh
   vibekill decide -config unneeded-comment.yaml
   ```

The answers are hints:

```text
client/client.go:23:1: hint: comment says nothing that the code does not: delete it (decide/unneeded-comment)

model: gemini-decision-2
requests: 2
hints: 1
input tokens: 700
cost: under $0.0001 ($0.10 per 1M input tokens, paid tier)
```

To ask several files of questions, repeat `-config`.

## Project configuration

Copy a question to `.vibekill.yaml`. `vibekill decide` then asks it on every run, without `-config`.

To ask only about the code you have changed, use `vibekill decide -diff`. For the changes of a branch, use `-diff=main`.

If you have several questions, choose some of them with `-only` or `-skip`:

```sh
vibekill decide -only unneeded-comment
```

## Ad-hoc questions

Write a statement that is true when the code has the problem:

```sh
vibekill decide -view function -ask "The function changes a value that its name says it only reads."
```

The model gives each function a score from 0 to 1. A high score means that the statement is probably true. `vibekill` lists the functions with a score of at least 0.5, with the highest first.

It then prints the question as YAML. If the question was useful, copy it to `.vibekill.yaml` and add a name, a message and a cutoff.

## Question format

```yaml
questions:
  decide/full-sentences:
    view: comment
    statement: The comment above the function has a sentence without a verb.
    message: write the comment as a full sentence
    cutoff: 0.8
```

| Field | Meaning |
|---|---|
| `view` | The code to ask about. See [Views](#views). |
| `statement` | A statement that is true when the code has the problem. |
| `message` | The text of the hint. |
| `cutoff` | The lowest score that gives a hint. Optional, 0.8 by default. |
| `true-when` | Describes code that has the problem. Optional. |
| `false-when` | Describes code that does not have the problem. Optional. |
| `exported` | `true` asks only about exported functions, `false` only about the others. Optional, for `comment` and `function`. |
| `paths` | Asks only about code in these directories. Optional. |
| `skip-paths` | Asks nothing about code in these directories, even if `paths` includes them. Optional. |

`paths` and `skip-paths` are written like the [`paths` of an override](configuration.md#overrides). For example, this asks about all code except `lang` and the test data:

```yaml
    skip-paths: [lang, "**/testdata"]
```

If you also give directories on the command line, `vibekill decide` asks only about code that is in both. To see how many places each question asks about, use `-dry-run`.

To choose a cutoff, run `vibekill decide -v`. It lists all scores. Pick the score below which most of the code is fine.

### Views

| View | One question for each | The hint is shown at |
|---|---|---|
| `comment` | Function with a comment above it | The comment |
| `function` | Function, with or without a comment | The function |
| `test` | Test in a test file | The test |

- The model gets the whole function or test with the comment above it.
- `comment` and `function` skip test files, and functions without a body, such as abstract methods.
- `exported` selects only some of the functions of `comment` and `function`. It is an error with `test`.

`test` selects these tests:

| Language | Tests |
|---|---|
| Go | `TestX` functions, but not `TestMain` |
| TypeScript | Calls of `it` and `test`, also with `.only` or `.each` |
| Java | Methods with `@Test`, `@ParameterizedTest` or `@RepeatedTest` |
| Python | Functions and methods in test files with a name that starts with `test` |

Comments inside functions and comments above types cannot be selected.

### Mapping to the Gemini API

Each request has one question of the type `noul`, for which the model returns a probability.

| vibekill | Gemini Decisions API |
|---|---|
| The code selected by `view` | `input` |
| `statement` | `instructions` |
| `true-when` | `criteria.true_description` |
| `false-when` | `criteria.false_description` |
| Score | `noul` in the answer |

The other fields are used only by `vibekill` and are not sent.

## Cost

Each question about each function, comment or test is one request. More questions therefore cost more.

`-dry-run` estimates the cost, and `-dry-run -v` also prints the code that would be sent. After a run, the summary shows the tokens that Google counted. The free tier costs nothing.

## Exit codes

- 0: the run succeeded, with or without hints.
- 2: the key is missing or a request failed. No hints are printed.

If the model refuses to answer about some code, `vibekill` prints a warning and continues.

These hints cannot be hidden with `vibekill dismiss`.
