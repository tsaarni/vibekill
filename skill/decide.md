# Use a decision model effectively

`vibekill decide` asks a model whether one statement is true for each function of a project. Use it to choose what to read when there is too much code to read all of it. If the code is short enough to read, such as a small change, read it yourself.

**Use it only for questions that a deterministic tool cannot answer**, because the answer depends on what the code means. If `grep`, a parser, a linter or another `vibekill` command can find the answer, use that: it is free and does not guess.

It sends the code to Google, costs money and needs `GEMINI_API_KEY`. Ask the user before the first run in a repository.

## Steps

1. Choose a [ready question](#ready-questions), or write a statement about one specific thing that the code does:

   ```sh
   vibekill decide -dry-run -view function -statement "The function decides whether a customer gets a discount."
   ```

2. Check the cost that `-dry-run` prints. It sends nothing. Then run the command without it.
3. Read the matches, the highest scores first. The scores are guesses: some matches are wrong and some code is missed, so no match does not prove that there is none.
4. Compare the directories in the table of matches. If one differs from its neighbours, find the reason.
5. If the wrong code matches, describe what should and should not match with `-true-when` and `-false-when`. If nothing fits, use other words.

## What to ask

The model sees one piece of code at a time, without its file name or the rest of the project. Ask only what that piece alone can answer.

| To find | Use |
|---|---|
| What code means or is for, such as "The function decides whether a customer gets a discount." | `vibekill decide` |
| A name, a flag or other fixed text | `grep` |
| Similar code | `vibekill check -v -only reuse` |
| The users of a directory | `vibekill deps <directory>` |
| Documentation that does not match the code | Your own reading |

`-view` sets what one piece is: a `function` with its comment, a `comment` with its function, a `test`, a `section` of a Markdown file, or a whole `file`. Use `file` only for what no single function shows, because it misses more.

## What it costs

You pay for the text that is sent. One question about 1000 functions costs 2 to 3 cents, and each further question sends the code again. To pay less, name the directories to ask about, or use `-diff` to ask only about changed code.

## Ready questions

```sh
vibekill decide -config <directory of this skill>/questions/outside-world.yaml -dry-run
```

| Question | What it finds | What to do with the matches |
|---|---|---|
| [outside-world.yaml](questions/outside-world.yaml) | Functions that use files, other programs or the network themselves | Read the table as a map of the project. |
| [hidden-error.yaml](questions/hidden-error.yaml) | Functions that hide a failure from their caller | Many are intended. If the caller needs to know, return the failure, or say in the comment why it is ignored. |
| [unneeded-comment.yaml](questions/unneeded-comment.yaml) | Comments that say nothing new, on functions that are not exported | Delete the comment. |

## Keep a useful question

Suggest it for the project's `.vibekill.yaml`, so that `vibekill decide -diff` asks it about each change. Copy the file of the question, or the YAML that `-statement` prints.

- To choose the `threshold`, run it with `-v`, which lists all scores.
- For a rule with exceptions, such as "only `src/api` talks to the network", add `skip-paths: [src/api]`.
