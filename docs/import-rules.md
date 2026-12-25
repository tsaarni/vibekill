# Import rules

Import rules say which directories may import each other. `vibekill check` reports an import that breaks a rule as an error.

The examples are from a web shop. Pages use the cart, and both use shared tools. Imports in the other direction are not allowed.

## Dependency graph

`vibekill deps` shows how the directories depend on each other now:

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

Each arrow shows how many files import the directory and which names they use. Here, one file in `src/pages` uses `total` from `src/cart`.

A directory imports only from lower levels. Directories in a cycle share a level.

To see one directory:

```text
$ vibekill deps src/cart
[TypeScript] src/cart

imports
  src/tools  1 file  format

imported by
  src/pages  1 file  total

external libraries
  none
```

## Rule configuration

In `.vibekill.yaml`, list what each directory may import. Describe the structure you want, even if the code does not follow it yet:

```yaml
checks:
  dependency/rule:
    imports:
      src:
        pages: [cart, tools]    # pages may import cart and tools
        cart: [tools]           # cart may import tools
        tools: []               # tools may import nothing
```

`src` is a section. Each line in it is a rule for one directory and everything inside it. Imports of libraries and imports in test files are not checked.

### Nested rules

Add a section for a directory to set rules for its subdirectories:

```yaml
      src/cart:
        view: [..., prices]     # what cart may import, and prices
        prices: []              # nothing, not even tools
```

The most specific rule is used. `...` adds everything that the rule above it allows, which here is the rule for `cart`.

### Unlisted directories

The rules can cover only a part of the project. The imports of a directory without a rule are not checked, and `dependency/unlisted-dir` gives a hint. Other directories still need permission to import it.

### Rule syntax

| Write | Meaning |
|---|---|
| `cart: [tools]` | `cart` may import `tools`. |
| `cart: []` | `cart` may import nothing. |
| `...` | Everything that the less specific rule allows. |
| `features/*: [ui]` | Each directory in `features` may import `ui`. They may not import each other. |
| `/src/log` | A path from the root of the repository. Without the `/`, a path starts from the section. |
| `.` in a section | The files directly in the section, without its subdirectories. |
| `.` as a section | The root of the repository. |
| `/.` | The files directly in the root of the repository. |

The [rules of vibekill itself](../.vibekill.yaml) are a larger example.

## Violations

`vibekill check -v` reports each import that breaks a rule. Here, a file in `cart` imports `pages`:

```text
src/cart/back.ts:1:10: error: src/cart may not import src/pages (dependency/rule)
	rule: .vibekill.yaml:6: src/cart may import src/tools
	uses: page (src/pages/checkout.ts:3)
	fix: move page from src/pages to a directory that src/cart may import, or let the caller pass it in
```

To allow an exception, write a rule for that directory only. For example, `cart/legacy: [..., db]` lets `cart/legacy` import what `cart` may import, and also `db`.

## Rule lookup

`vibekill explain` shows what the rules allow for a directory, and the line of each rule. The directory does not have to exist yet.

```text
$ vibekill explain src/cart
src/cart may import
  src/tools  .vibekill.yaml:6 (src/cart)

src/cart may be imported by
  src/pages  .vibekill.yaml:5 (src/pages)
```

With two directories, it says whether the first may import the second. The exit code is 1 if it may not.

```text
$ vibekill explain src/cart src/pages
no: src/cart may import src/tools
    .vibekill.yaml:6 (src/cart)
```
