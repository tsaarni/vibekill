# Ask a model with vibekill decide

`vibekill decide` sends the code to Google, costs money and needs `GEMINI_API_KEY`. Ask the user before the first run in a repository. Run each command with `-dry-run` first, which sends nothing and shows the cost.

The model gives each function a score, and the command lists the highest first. The scores are guesses. Read the code before you say that something is true.

## Where does this happen?

Describe what the code does, when you do not know what it is called:

```sh
vibekill decide -view function -statement "The function decides whether a customer gets a discount."
```

Read the functions with the highest scores. If none fits, describe it in other words.

## Where does the program touch the outside world?

```sh
vibekill decide -view function \
  -statement "The function reads or writes files, starts another program or talks to the network." \
  -true-when "Its own body calls the standard library, a system call or a library for that." \
  -false-when "It only calls another function of the project that does it, or works on data that was already read."
```

Without `-true-when` and `-false-when`, the model also marks the functions that call these functions. Add both to your own statement if it marks the wrong functions.

The table by directory shows how many functions are marked and how many were asked about. Compare each directory with its neighbours. If one of them differs, read its functions and find the reason. The same works for any sentence, such as "The function handles money."

If the project mostly follows a rule, such as "only `src/api` talks to the network", suggest the question for `.vibekill.yaml` with `skip-paths: [src/api]`. `vibekill decide -diff` then asks it about each change.

## Where is a problem that no check knows?

```sh
vibekill decide -view function -statement "The function has a boolean parameter that switches it between two different behaviours."
```

Read the functions with the highest scores. Many of these parameters are ordinary options, such as `recursive`, so decide yourself which functions are better as two. If most are right, suggest the question for `.vibekill.yaml`. The command prints it as YAML.

## Use a question from the library

The [question library](questions/README.md) has questions that are ready to use. They report hints instead of a list of scores:

```sh
vibekill decide -config <directory of this skill>/questions/hidden-error.yaml
```
