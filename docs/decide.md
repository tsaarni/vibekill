# Decision models

A check can count the words of a comment, but it cannot tell whether the comment is useful. A model can. It can also tell whether a section of your documentation follows your writing rules.

`vibekill decide` sends a statement about a piece of code to a decision model, such as "The comment says nothing that the code does not." The model returns the probability that it is true, and `vibekill` prints a hint if the probability is high.

`vibekill check` never uses a model.

> [!WARNING]
> `vibekill decide` sends your code to Google. Read the [Gemini API terms](https://ai.google.dev/gemini-api/terms) to see how Google uses it.

## Quick start

1. Create an API key for Gemini and set it:

   ```sh
   export GEMINI_API_KEY=...
   ```

2. Download the questions about documentation from the [question library](../skill/decide.md#questions):

   ```sh
   curl -O https://raw.githubusercontent.com/tsaarni/vibekill/main/skill/questions/docs.yaml
   ```

3. Choose a question, and see what it would cost. This sends nothing:

   ```sh
   vibekill decide -config docs.yaml -only docs-unneeded-comment -dry-run
   ```

4. Ask the question:

   ```sh
   vibekill decide -config docs.yaml -only docs-unneeded-comment
   ```

The answers are hints:

```text
client/client.go:23:1: hint: comment says nothing that the code does not: delete it (decide/docs-unneeded-comment)

model: gemini-decision-2
requests: 2
hints: 1
input tokens: 700
cost: under $0.0001 ($0.10 per 1M input tokens, paid tier)
```

The hints are sorted by file. If you ask several questions, the code that matches the most of them comes first.

If a question gives hints in a run over several directories, a table after the hints counts them [by directory](#ad-hoc-questions).

To ask the questions of several files, repeat `-config`. To write questions on the command line, use `-config -`, which reads standard input:

```sh
vibekill decide -config - -dry-run <<'EOF'
questions:
  decide/hidden-write:
    view: function
    statement: The function changes a value that its name says it only reads.
    message: rename the function or remove the change
EOF
```

These hints cannot be hidden with `vibekill dismiss`. If a question gives wrong hints, change its wording or its threshold.

## Project configuration

Copy a question to `.vibekill.yaml`. `vibekill decide` then asks it on every run, without `-config`.

To ask only about the code you have changed, use `vibekill decide -diff`. For the changes of a branch, use `-diff=main`.

If you have several questions, choose some of them with `-only` or `-skip`:

```sh
vibekill decide -only docs-unneeded-comment
```

## Ad-hoc questions

Write a statement that is true when the code has the problem:

```sh
vibekill decide -view function -statement "The function changes a value that its name says it only reads."
```

The model gives each function a score from 0 to 1. A high score means that the statement is probably true. `vibekill` lists the functions with a score of at least 0.5, with the highest first.

Then it counts them by directory. This shows where something happens in the project, and which directory differs from its neighbours:

```text
directory       matches  total
src/cart              0     41
src/orders            6     52
src/orders/pdf        5      9
```

If the model misunderstands the statement, describe the code that should and should not match:

```sh
vibekill decide -view function -statement "The function talks to the network." \
  -true-when "It opens a connection or calls a client that does." \
  -false-when "It only builds a URL or parses a response."
```

At the end, it prints the question as YAML. If the question was useful, copy it to `.vibekill.yaml` and add a name, a message and a threshold.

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
| `view` | The code to ask about. See [Views](#views). |
| `statement` | A statement that is true when the code has the problem. |
| `message` | The text of the hint. |
| `threshold` | The lowest score that gives a hint. Optional, 0.8 by default. |
| `true-when` | Tells the model what code with the problem looks like. Optional. |
| `false-when` | Tells the model what code without the problem looks like. Optional. |
| `exported` | `true` asks only about exported functions, `false` only about the others. Optional, for `comment` and `function`. |
| `paths` | Asks only about code in these files and directories. Optional. |
| `skip-paths` | Asks nothing about code in these files and directories, even if `paths` includes them. Optional. |

`paths` and `skip-paths` are written [as in overrides](configuration.md#paths). For example, `skip-paths: [lang, "**/testdata"]` asks about all code except `lang` and the test data. Directories on the command line narrow this further. `-dry-run` shows how many places each question asks about.

To choose a threshold, run `vibekill decide -v`, which lists the scores of all code. If the hints are right down to a score of 0.7 and mostly wrong below it, use 0.7. Choose it with the same questions that you normally ask together, because the other questions in a request can change a score a little.

### Views

| View | One question for each | The hint is shown at |
|---|---|---|
| `comment` | Function with a comment above it | The comment |
| `function` | Function, with or without a comment, and in TypeScript a statement such as `app.get("/users", (req, res) => ...)` | The function |
| `file` | Code file | Line 1 |
| `test` | Test in a test file | The test |
| `section` | Section of a Markdown file | The heading |

- The model gets the whole function or test with the comment above it, and with its annotations or decorators. It does not get the name of the file.
- For a method in TypeScript, Java or Python, `function` and `comment` also send the header of the class, with its annotations or decorators and base classes. In Python they add the attributes of the class, such as `permission_classes = [IsAdmin]`, but not those inside an `if`. The header of an outer class is not sent. With `-diff`, a change to the header alone does not send the methods.
- In TypeScript and JavaScript, `function` also sends each statement outside a function that passes a function to a call. This includes the route and the middleware of a handler. A file that is wrapped in one call, such as `define([...], function () {...})`, is one piece. Templates such as ``styled.div`...` `` are skipped.
- `function` skips other functions that are part of a value outside a function, such as `const api = { list: () => ... }`, a class field in TypeScript, or a Go variable.
- `comment`, `function` and `file` skip test files. `comment` and `function` skip functions without a body, such as abstract methods.
- `exported` selects only some of the functions of `comment` and `function`. It is an error with the other views.

`test` selects these tests:

| Language | Tests |
|---|---|
| Go | `TestX` functions, but not `TestMain` |
| TypeScript | Calls of `it` and `test`, also with `.only` or `.each` |
| Java | Methods with `@Test`, `@ParameterizedTest` or `@RepeatedTest` |
| Python | Functions and methods in test files with a name that starts with `test` |

Comments inside functions and comments above types cannot be selected.

#### Files

Use `file` for what no single function shows, such as a table outside the functions, or a file that does too much:

```sh
vibekill decide -view file -statement "The file holds two or more unrelated topics."
```

- If `function` can answer the question, use `function`. In a test, `file` missed 6 of the 23 files in which `function` found code that reads files, starts programs or uses the network.
- To look for one thing, start with "At least one function, variable or constant in the file". In a test with three tables outside functions, this found two of them, and "The file contains" found none.
- With `-diff`, one changed line sends the whole file.
- If a request about a file is rejected, the run stops with an error that names the file. Leave that file out with `skip-paths`.

#### Sections

`section` reads `.md` and `.mdx` files. A section is a heading with the text up to the next heading, with its tables and code blocks. The model also gets the headings above it, because a title such as "Options" says little alone. In a test with six READMEs, it recognised 20 of 27 sections about installing with these headings, and 12 without.

This question finds sections of a user manual that name one product, where the manual should fit all of them:

```yaml
questions:
  decide/manual-names-agent:
    view: section
    paths: [docs/manual]
    statement: At least one sentence in the section names a specific coding agent, such as Claude, Copilot or Codex.
    message: describe what is the same for all agents
```

- Write "At least one sentence in the section ..." if one sentence is enough for a hint. Otherwise the model judges the section as a whole and misses it.
- Set `paths`. Without it, every section in the repository is a request, also those of changelogs and old versions. `-dry-run` shows how many there are.
- Directories with a name that starts with a dot are read too, such as `.github` and `.claude`, but not `vendor` and `node_modules`.
- Text before the first heading is a section. A heading without text of its own is left out.
- A file is left out if it starts with an HTML comment that says that it was generated.
- In MDX, a heading right after a tag such as `<Note>`, without an empty line between them, does not start a section.

### Mapping to the Gemini API

Each request has one piece of code and all questions about it. The questions have the type `noul`, for which the model returns a probability.

| vibekill | Gemini Decisions API |
|---|---|
| The code selected by `view` | `input` |
| `statement` | `instructions` |
| `true-when` | `criteria.true_description` |
| `false-when` | `criteria.false_description` |
| Score | `noul` in the answer |

The other fields are used only by `vibekill` and are not sent.

## Cost

Each function, file, test or section is one request with all questions about it, also if the questions come from several `-config` files. Two questions about 100 functions are 100 requests. Views that send the same code share a request, such as `function` and `comment`.

Google counts the code once per request, so another question adds only its own text. To save money, ask the questions that you need in one run. Separate runs send the code again.

`-dry-run` estimates the cost, and `-dry-run -v` also prints the code that would be sent. After a run, the summary shows the tokens that Google counted. The free tier costs nothing.

## Exit codes

- 0: the run succeeded, with or without hints.
- 2: the key is missing or a request failed. No hints are printed.

If the model refuses to answer about some code, none of the questions about it are answered. `vibekill` prints a warning and continues.
