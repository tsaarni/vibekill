# Import rules

Import rules say which directories may import each other. An import that breaks a rule is an error.

## Basic rules

This example is a web shop with three directories in `src`:

```yaml
settings:
  dependency/rule:
    imports:
      src:
        pages: [cart, tools]    # pages may import cart and tools
        cart: [tools]           # cart may import tools
        tools: []               # tools may import nothing
```

`src` is a section. Each line in it is a rule for one directory in `src` and everything inside that directory.

If a file in `cart` imports `pages`, `vibekill check` reports it:

```text
src/cart/back.ts:1:10: error: src/cart may not import src/pages (dependency/rule)
	rule: .vibekill.yaml:6: src/cart may import src/tools
	uses: page (src/pages/checkout.ts:3)
	fix: move page from src/pages to a directory that src/cart may import, or let the caller pass it in
```

The rules cover only directories of your repository. Libraries and test files are not checked.

## Nested rules

Add a section for a directory to set rules for its subdirectories:

```yaml
      src/cart:
        view: [..., prices]     # what cart may import, and prices
        prices: []              # nothing, not even tools
```

The most specific rule is used. `...` adds everything that the rule above it allows, which here is the rule for `cart`.

## Rule syntax

| Write | Meaning |
|---|---|
| `cart: [tools]` | `cart` may import `tools`. |
| `cart: []` | `cart` may import nothing. |
| `...` | Everything that the less specific rule allows. |
| `features/*: [ui]` | Each directory in `features` may import `ui`. They may not import each other. |
| `/src/log` | A path from the root of the repository. Other paths start from the section. |
| `.` in a section | The files directly in the section, without its subdirectories. |
| `.` as a section | The root of the repository. |
| `/.` | The files directly in the root of the repository. |

The [rules of vibekill itself](../.vibekill.yaml) are a larger example.

## Unlisted directories

You can start with rules for only a part of the project. If a section has no rule for a directory, `dependency/unlisted-dir` gives a hint. The section does not check the imports of that directory. Other directories still need a rule that allows them to import it.

## Adopt import rules

1. Run `vibekill deps` to see how the directories depend on each other now.
2. Write the rules you want in `.vibekill.yaml`.
3. Run `vibekill check -v` to see the imports that break the rules.
4. Fix the code. If you need an exception, write a rule for that directory only, such as `cart/legacy: [..., db]`.

## Dependency graph

`vibekill deps` groups the directories by level. A directory imports only from lower levels, except in a cycle, where all directories have the same level.

```text
level 2
  src/pages
    -> src/cart   1 file  total
    -> src/tools  1 file  format

level 1
  src/cart
    -> src/tools  1 file  format

level 0
  src/tools
```

Each arrow shows how many files import the directory and which names they use. The first line above says that one file in `src/pages` uses `total` from `src/cart`.

Give a directory to see only its dependencies:

```text
$ vibekill deps src/cart
[typescript] src/cart

imports
  src/tools  1 file  format

imported by
  src/pages  1 file  total

external libraries
  none
```

## Rule lookup

`vibekill explain` shows what the rules allow for a directory, and the line of each rule. The directory does not have to exist yet.

```text
$ vibekill explain src/cart
src/cart may import
  src/tools  .vibekill.yaml:6 (src/cart)

src/cart may be imported by
  src/pages  .vibekill.yaml:5 (src/pages)
```

Give two directories to ask whether the first may import the second. The exit code is 1 if it may not.

```text
$ vibekill explain src/cart src/pages
no: src/cart may import src/tools
    .vibekill.yaml:6 (src/cart)
```
