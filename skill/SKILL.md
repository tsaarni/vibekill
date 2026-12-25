---
name: vibekill
description: "Explore how a codebase works, find what to refactor and suggest how, and write import rules that vibekill enforces (Go, TypeScript, JavaScript, Java, Python, Markdown)."
---

# vibekill

Run the commands at the root of the repository. Settings for one run go in a file outside the repository, such as `/tmp/try.yaml`. With `-config`, `.vibekill.yaml` is not read. To keep the project's settings too, use `-config .vibekill.yaml -config /tmp/try.yaml`.

`vibekill decide` sends the code to Google, costs money and needs `GEMINI_API_KEY`. Ask the user before the first run in a repository. `-dry-run` sends nothing and shows the cost.

The model's scores are guesses. Read the code before you say that something is true.

## Understand the code

### What are the parts, and what do I read first?

```sh
vibekill deps
```

Read from level 0 up. Each directory then uses only what you have already read. The names after an arrow are the ones that others use most.

### Who notices if I change this directory?

```sh
vibekill deps src/cart
```

`imported by` lists the directories and the names that they use. With many users, plan the change in steps that each keep the old names working.

### Where does this happen?

Describe what the code does, when you do not know what it is called:

```sh
vibekill decide -dry-run -view function -statement "The function decides whether a customer gets a discount."
vibekill decide -view function -statement "The function decides whether a customer gets a discount."
```

Read the functions with the highest scores. If none fits, describe it in other words.

### Where does the program touch the outside world?

```sh
vibekill decide -view function -statement "The function reads or writes files, starts another program or talks to the network."
```

The table by directory shows how many functions are marked and how many were asked about. Compare each directory with its neighbours. If one of them differs, read its functions and find the reason. The same works for any sentence, such as "The function handles money."

If the model marks the wrong functions, add `-true-when` and `-false-when` with a description of the code.

If the project mostly follows a rule, such as "only `src/api` talks to the network", suggest the question for `.vibekill.yaml` with `skip-paths: [src/api]`. `vibekill decide -diff` then asks it about each change.

### What are the unwritten rules?

```sh
vibekill check -v -only reuse/wrapper-bypass    # helpers that the code is expected to use
vibekill dismiss -list                          # code that looks wrong, and why it is right
vibekill deps                                   # directories that never import each other
```

Suggest a line for `AGENTS.md` or an import rule for each rule that you find. Let the user decide which are intended.

## Find what to refactor

### What does vibekill find here?

```sh
vibekill stats                   # the size of the code and the number of findings of each check
vibekill check -v -only reuse    # the findings of one group
```

`vibekill stats src/cart` counts one part of the project. Run it once for each part and compare the findings per 1000 lines. The `reuse` findings of a part differ from those of the whole project, because only the code that is read is compared.

Read the code behind each finding and suggest refactorings. Do not make them unless the user asks.

### What is close to a limit?

Set a lower limit in `/tmp/try.yaml`:

```yaml
checks:
  size/too-big: {file-lines: 0, type-methods: 0, func-complexity: 20}   # 0 turns a limit off
```

```sh
vibekill stats -only size/too-big -config /tmp/try.yaml
```

Try several limits. The lowest one with only a few findings is a limit that the project can keep, and those findings are the next to clean up.

### Is this belief about the design true?

Write it as an import rule in `/tmp/try.yaml`. This one says that the cart imports only the tools:

```yaml
checks:
  dependency/rule:
    imports:
      src:
        cart: [tools]
```

```sh
vibekill check -only dependency/rule -config /tmp/try.yaml
```

- No findings: the belief is true. Suggest the rule for `.vibekill.yaml`, so that it stays true.
- A finding: read the import. Either the belief is wrong, or the code has drifted from the design.

### How much work is a new design?

Write the import rules of the design that you want, and run the same command. Each finding is an import that has to go. The findings are the plan, and the work is done when there are none.

### Where is a problem that no check knows?

```sh
vibekill decide -view function -statement "The function has a boolean parameter that switches it between two different behaviours."
```

Read the functions with the highest scores. If most are right, suggest the question for `.vibekill.yaml`. The command prints it as YAML.

### Which documentation may be out of date?

The model reads one section at a time and does not see the code. Use it to find the sections to compare:

```sh
vibekill decide -view section -statement "At least one sentence in the section names a command-line flag that starts with a dash." README.md docs
```

Compare those sections with the program yourself. Start a question about sections with "At least one sentence in the section".

## Suggest how to break a cycle

A `dependency/cycle` finding lists directories that import each other. Look for the imports that cause it:

- Two directories import each other: the side with fewer files is usually the wrong one.
- One directory pulls most others into the cycle: some of its files import directories that import it back. Those files belong in another directory.
- Shared code imports a feature: the names it uses there belong in a lower directory.

The import that a finding names is one place to break the cycle, not always the best one.

For each suggestion, give the imports it removes as file:line, which files go to which directory, and what their callers must change. Skip a suggestion that goes against what AGENTS.md or the README says a directory holds, or that makes the code harder to use.

A level is the current order of the code, not a problem.

## Write import rules

`vibekill config` shows the syntax.

- Write rules from the intended design. A rule copied from today's graph protects nothing.
- Give each directory only the imports it needs, and a permission as far in as possible.
- Prove that each rule fires: add a violating import in a scratch copy and run `vibekill check -v` there.
- Check a rule with `vibekill explain <dir>`, which shows what the directory may import and what may import it.
