---
name: vibekill
description: "Explore how a codebase works, find what to refactor and suggest how, and write import rules that vibekill enforces (Go, TypeScript, JavaScript, Java, Python, Markdown)."
---

# vibekill

Run the commands at the root of the repository. Give the settings for one run on standard input with `-config -`. With `-config`, `.vibekill.yaml` is not read, except for the models of `vibekill decide`. To keep the project's settings too, use `-config .vibekill.yaml -config -`.

## Ask a model

`vibekill decide` asks a model about the code. It sends the code to Google, or to the server of the `default-model` in `.vibekill.yaml`, and costs money, so ask the user before the first run in a repository.

Read [decide.md](decide.md) before you use it. It answers questions such as:

- Where does this happen, if you do not know what it is called?
- Where does the program touch the outside world?
- Where are the security boundaries?
- Where is a problem that no check knows?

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

### What are the unwritten rules?

```sh
vibekill check -v -only reuse/wrapper-bypass    # helpers that the code is expected to use
vibekill dismiss -list                          # code that looks wrong, and why it is right
vibekill deps                                   # directories that never import each other
```

Suggest a line for `AGENTS.md` or an import rule for each rule that you find. Let the user decide which are intended.

### Which documentation may be out of date?

List the command-line flags that the documentation names:

```sh
grep -rnE --include='*.md' --include='*.mdx' -e '(^|[^[:alnum:]-])--?[a-z]' README.md docs
```

Compare each flag with the help text of the program.

## Find what to refactor

### What does vibekill find here?

```sh
vibekill stats                   # the size of the code and the number of findings of each check
vibekill check -v -only reuse    # the findings of one group
```

`vibekill stats src/cart` counts one part of the project. Run it once for each part and compare the findings per 1000 lines. The `reuse` findings of a part differ from those of the whole project, because only the code that is read is compared.

Read the code behind each finding and suggest refactorings. Do not make them unless the user asks.

### What is close to a limit?

Set a lower limit. 0 turns a limit off:

```sh
vibekill stats -only size/too-big -config - <<'EOF'
checks:
  size/too-big: {file-lines: 0, type-methods: 0, func-complexity: 20}
EOF
```

Try several limits. The lowest one with only a few findings is a limit that the project can keep, and those findings are the next to clean up.

### Is this belief about the design true?

Write it as an import rule. This one says that the cart imports only the tools:

```sh
vibekill check -only dependency/rule -config - <<'EOF'
checks:
  dependency/rule:
    imports:
      src:
        cart: [tools]
EOF
```

- No findings: the belief is true. Suggest the rule for `.vibekill.yaml`, so that it stays true.
- A finding: read the import. Either the belief is wrong, or the code has drifted from the design.

### How much work is a new design?

Write the import rules of the design that you want, and run the same command. Each finding is an import that has to go. The findings are the plan, and the work is done when there are none.

## Suggest how to break a cycle

A `dependency/cycle` finding lists directories that import each other. Look for the imports that cause it:

- Two directories import each other: the side with fewer files is usually the wrong one.
- One directory pulls most others into the cycle: some of its files import directories that import it back. Those files belong in another directory.
- Shared code imports a feature: the names it uses there belong in a lower directory.

The import that a finding names is one place to break the cycle, not always the best one.

For each suggestion, give the imports it removes as file:line, which files go to which directory, and what their callers must change. Skip a suggestion that goes against what AGENTS.md or the README says a directory holds, or that makes the code harder to use.

A level is the current order of the code, not a problem.

## Write import rules

The syntax is described in the [guide](https://github.com/tsaarni/vibekill/blob/main/docs/import-rules.md#rule-syntax).

- Write rules from the intended design. A rule copied from today's graph protects nothing.
- Give each directory only the imports it needs, and a permission as far in as possible.
- Prove that each rule fires: add a violating import in a scratch copy and run `vibekill check -v` there.
- Check a rule with `vibekill explain <dir>`, which shows what the directory may import and what may import it.
