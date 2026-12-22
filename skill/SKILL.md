---
name: vibekill
description: "Find structural problems and the refactorings that fix them, and write layer rules that vibekill enforces (Go, TypeScript, Java)."
---

# vibekill

Run `vibekill -v` and `vibekill -deps` at the project root. Each finding is a lead to a place to improve. vibekill sees imports and sizes but not intent, so open the code it names and work out the change that removes the finding.

vibekill already checks cycles, layers and dependency rules. Write any constraint you want to keep as a vibekill layer or rule; the syntax is in the README, under "Layers and dependency rules".

## Find structural refactorings

A `dependency-cycle` finding means the directories in it cannot be understood, tested or changed apart. Find the imports that hold each cycle together:

- When two directories import each other, the direction with fewer files is usually the wrong one, because the many files show which way the design goes.
- When one directory pulls most others into a cycle, look for its files that import upward, into directories that themselves import it. Those files are usually in the wrong place.
- A directory that many others import should depend only on code below it. When it imports a feature, move what it uses down.

The import that a finding names is one place to cut the cycle, not always the best one. Compare it with the patterns above.

For each refactoring, name the files and lines and say what moves where. Then apply the move in a scratch copy and run `vibekill -v` there, to see that the cycle is gone and that no new one appears.

Levels only describe the order the code has now, so a level alone is no reason to change anything.

## Write layers and rules

- Write rules from the design the project intends, and use `-deps` to check it. A rule copied from today's graph accepts every current dependency, so it protects nothing.
- Put the entry point and app shell in the top layer. Then imports from shared code up into the shell become findings at the lines to move.
- Prove that each rule fires: add a violating import in a scratch copy and run `vibekill -v` there.
