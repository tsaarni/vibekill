# Ask a model with vibekill decide

`vibekill decide` sends the code to Google, costs money and needs `GEMINI_API_KEY`. Ask the user before the first run in a repository.

## Run a question

Run each question with `-dry-run` first, which sends nothing and shows the cost:

```sh
vibekill decide -config <directory of this skill>/questions/outside-world.yaml -dry-run
vibekill decide -config <directory of this skill>/questions/outside-world.yaml
```

The model gives each function a score from 0 to 1. If the score reaches the threshold of the question, the function matches and gets a hint. A table counts the matches in each directory.

The scores are guesses. Read the code before you say that something is true.

| Question | What it finds | What to do with the answer |
|---|---|---|
| [hidden-error.yaml](questions/hidden-error.yaml) | Functions that hide a failure from their caller | Read each one. Many are intended fallbacks. If the caller needs to know, return the failure, or say in the comment why it is ignored. |
| [unneeded-comment.yaml](questions/unneeded-comment.yaml) | Comments on functions that are not exported and as easy to understand without the comment | Fix: delete the comment. |
| [boolean-parameter.yaml](questions/boolean-parameter.yaml) | Functions with a boolean parameter that switches between two behaviours | Decide for each function whether two functions are better. Many of these parameters are ordinary options, such as `recursive`. |
| [outside-world.yaml](questions/outside-world.yaml) | Functions that use files, other programs or the network themselves | Read it as a map. Compare each directory with its neighbours. If one differs, read its functions and find the reason. |

## Write your own question

To find where something happens when you do not know what it is called, describe what the code does:

```sh
vibekill decide -view function -statement "The function decides whether a customer gets a discount."
```

This lists the functions with a score of at least 0.5, the highest first, and counts them by directory. If none fits, describe the code in other words. If the wrong functions match, describe the code that should and should not match with `-true-when` and `-false-when`.

## Keep a question

Suggest a useful question for the project's `.vibekill.yaml`. `vibekill decide -diff` then asks it about each change.

- Copy the file of the question, or the YAML that `-statement` prints at the end. If `.vibekill.yaml` already has a `questions` section, copy only the lines after `questions:`.
- Change the wording and the threshold to fit the code. To choose a threshold, add `-v`, which lists all scores.
- If the project mostly follows a rule, such as "only `src/api` talks to the network", ask about the rest of the code with `skip-paths: [src/api]`.
