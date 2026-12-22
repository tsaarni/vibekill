---
name: vibekill
description: "Find structural refactorings from the dependencies between directories, and write layer rules that vibekill enforces (Go, TypeScript, Java)."
---

# vibekill

`vibekill -v` checks the whole tree, `vibekill -deps` prints the dependencies between directories. The layer and rule syntax is in the README, under "Layers and dependency rules".

- vibekill enforces layers, rules and cycles itself. Do not propose another dependency tool.
- `-deps` says where to look. Open each import at its line before you propose a change.

## Find structural refactorings

Start from the `dependency-cycle` findings of `vibekill -v`, then read `-deps`. These patterns point to real refactorings:

- **An import that goes the wrong way.** In a cycle, the direction with few files against many is usually the mistake: `files -> components  1 file` against `components -> files  10 files`. Move the few names used, or pass them in.
- **A directory that is both top and bottom.** One directory holds the entry point and helpers that most others import, so nearly everything ends up in one cycle. Example: `src/web` holds `main.tsx`, which imports `App`, and `keys.ts`, which 11 directories import. Move the helpers to their own directory.
- **Shared code that imports a feature.** A directory that many use, such as `components`, imports from a feature, such as `user/details`. Move what it uses down.

Levels are the order the code has now. A level is not a problem.

## Write layers and rules

- Write rules from the design the project states, and use `-deps` to check it. A rule copied from today's graph protects nothing.
- A layer with the app shell on top turns a hub directory into findings at the imports to move.
- Prove that each rule fires: add a violating import in a throwaway clone and run `vibekill -v` there.
