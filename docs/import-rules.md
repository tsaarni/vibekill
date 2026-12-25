# Import rules

Import rules define which imports are allowed between directories. An import that breaks a rule is reported as an error by `vibekill check`.

A web shop is used as an example in this guide. The pages use the cart, and both use shared tools. Imports in the other direction are not allowed.

## Dependency graph

The current dependencies between directories are shown with `vibekill deps`:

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

The number of importing files and the imported names are shown for each arrow. Here, `total` from `src/cart` is used by one file in `src/pages`.

Directories only import from lower levels. Directories that form a cycle are on the same level.

The dependencies of a single directory can be shown too:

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

The allowed imports of each directory are listed in `.vibekill.yaml`. The rules should describe the intended structure, even if the code does not follow it yet:

```yaml
checks:
  dependency/rule:
    imports:
      src:
        pages: [cart, tools]    # pages may import cart and tools
        cart: [tools]           # cart may import tools
        tools: []               # tools may import nothing
```

In this example, `src` is a section. Each line in the section is a rule for one directory and its subdirectories. Library imports and imports in test files are not checked.

### Nested rules

Rules for subdirectories are added in a separate section:

```yaml
      src/cart:
        view: [..., prices]     # same as cart, and also prices
        prices: []              # nothing, not even tools
```

The most specific rule is used. Everything allowed by the less specific rule is included with `...`. Here, that is the rule for `cart`.

### Unlisted directories

Rules are not required for every directory. If a directory has no rule, its imports are not checked, and a hint is given by `dependency/unlisted-dir`. Other directories that have rules still need permission to import it.

### Rule syntax

| Syntax | Meaning |
|---|---|
| `cart: [tools]` | `cart` may import `tools`. |
| `cart: []` | `cart` may import nothing. |
| `...` | Everything allowed by the less specific rule. |
| `features/*: [ui]` | Each directory in `features` may import `ui`, but not the other directories in `features`. |
| `/src/log` | A path from the root of the repository. Without the `/`, a path is relative to the section. |
| `.` in a section | The files directly in the section, without its subdirectories. |
| `.` as a section | The root of the repository. |
| `/.` | The files directly in the root of the repository. |

A larger example can be found in the [configuration of vibekill itself](../.vibekill.yaml).

## Violations

Each import that breaks a rule is reported by `vibekill check -v`. In this example, `pages` is imported by a file in `cart`:

```text
src/cart/back.ts:1:10: error: src/cart may not import src/pages (dependency/rule)
	rule: .vibekill.yaml:6: src/cart may import src/tools
	uses: page (src/pages/checkout.ts:3)
	fix: move page from src/pages to a directory that src/cart may import, or let the caller pass it in
```

Exceptions are made by adding a rule for a single directory. For example, with `cart/legacy: [..., db]`, the directory `cart/legacy` may import `db` in addition to everything allowed for `cart`.

## Rule lookup

The rules for a directory are shown with `vibekill explain`, together with the line number of each rule. The directory does not need to exist yet.

```text
$ vibekill explain src/cart
src/cart may import
  src/tools  .vibekill.yaml:6 (src/cart)

src/cart may be imported by
  src/pages  .vibekill.yaml:5 (src/pages)
```

If two directories are given, the command shows whether the first one may import the second one. The exit code is 1 if the import is not allowed.

```text
$ vibekill explain src/cart src/pages
no: src/cart may import src/tools
    .vibekill.yaml:6 (src/cart)
```
