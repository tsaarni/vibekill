---
name: vibekill
description: "Find structural problems and suggest refactorings that fix them, and write import rules that vibekill enforces (Go, TypeScript, JavaScript, Java, Python)."
---

# vibekill

Run `vibekill check -v` and `vibekill deps` at the project root. Read the code behind each finding and suggest refactorings. Do not make them.

## Suggest refactorings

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
