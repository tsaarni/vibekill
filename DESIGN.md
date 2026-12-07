# vibekill Architecture & Tree-sitter Conversion Plan

`vibekill` converts `govibekill` from Go's `go/parser` + `go/ast` to pure-Go Tree-sitter (`github.com/odvcencio/gotreesitter`) and adds first-class support for **Go**, **TypeScript** (`.ts` / `.tsx`), and **Java** (`.java`).

## 1. Key Design Decisions

### Pure-Go Tree-sitter Runtime
- Use `github.com/odvcencio/gotreesitter` with **per-language grammar subpackages** rather than the monolithic `grammars` catalog:
  - `github.com/odvcencio/gotreesitter/grammars/go` (`golang.Language()`)
  - `github.com/odvcencio/gotreesitter/grammars/typescript` (`typescript.Language()`)
  - `github.com/odvcencio/gotreesitter/grammars/tsx` (`tsx.Language()`)
  - `github.com/odvcencio/gotreesitter/grammars/java` (`java.Language()`)
- **Why:** Zero CGo, no manual `.Close()` memory management, fast cross-compilation, `go 1.23` compatibility, and `go run github.com/tsaarni/vibekill/cmd/vibekill@latest` works out of the box without a C compiler or embedding 200+ unused grammars.
- **Syntax error handling:** Unlike `go/parser`, Tree-sitter recovers and returns a tree with `RootNode().HasError() == true`. Policy:
  - In `Run`, return a parse error (with file and first error node position) when `RootNode().HasError()` is true, matching `govibekill`.
  - In `baseFiles` (git merge-base snapshots), silently skip files that fail to parse or have errors, matching `govibekill`.
- **Parser lifecycle & coordinates:** `gotreesitter.Parser` is not goroutine-safe; each adapter creates/uses parsers sequentially (or per-worker if parallelized later). All tree-sitter 0-based `Point{Row, Column}` coordinates are converted to 1-based `Pos{Line, Column}` at extraction time.
- **Generated files:** Skip generated files in both `Run` and `baseFiles` by checking standard headers (`// Code generated ... DO NOT EDIT.`, `@generated`, `/* Code generated ... DO NOT EDIT. */`).

### Normalized IR + Minimal Language Adapters
Because `govibekill` never used `go/types` or `go/packages`, almost every check can run on a small, normalized syntax IR computed once per file by a language adapter:
- **Core (`vibekill`)**: Defines the IR (`File`, `Func`, `Type`, `DeclSpan`, `CommentGroup`, `Import`, `Export`, `Call`, `StmtInfo`, `Span`), the `Language` interface, the `Pass`/`Check`/`Result` runner, and git `Changed` diffing.
- **Shared Check Packages (`check/comments`, `check/patterns`, `check/reuse`, `check/api`)**: Run against the IR without importing any language-specific parser.
- **Language Adapters (`lang/golang`, `lang/typescript`, `lang/java`)**: Parse source files with `gotreesitter`, populate the IR, resolve module/import paths, track lightweight lexical scopes (replacing `ast.Ident.Obj`), provide builtins/generic-stdlib tables, and emit language-specific syntactic diagnostics (`nolint`, `skip-test`, `failed-to`, `log-and-return`, `blank-err`, `recover`, `empty-catch`).

### Multi-Language Repo Execution
A single repository may contain both Go and TypeScript files.
- `Run` detects each file's language by extension (optionally filtered by `-lang`).
- Directory-scoped passes (`Repo: false`) are grouped by `(dir, lang)`.
- Repo-scoped passes (`Repo: true`, i.e. `reuse`, `api`, and `one-impl-interface`) are grouped by `lang` so Go and TypeScript identifier counts, reuse indices, and export maps never collide.

## 2. Package Layout

```text
github.com/tsaarni/vibekill
├── vibekill.go          # Check, Finding, Pass, Result, Run
├── ir.go                # Pos, Span, File, Func, Type, DeclSpan, CommentGroup, Call, StmtInfo
├── lang.go              # Language interface, Capabilities, GroupComments, IsGenerated helpers
├── diff.go              # Git diff & baseFiles (parameterized by language extensions)
├── check/
│   ├── comments/        # package-doc, doc, comment-length, comment-density, restate, separator
│   ├── patterns/        # pass-through, single-use-func, one-impl-interface, empty-type-methods,
│   │                    # util-package, getter, literal-constructor, log-and-return, failed-to,
│   │                    # blank-err, empty-catch, nolint, skip-test, recover
│   ├── reuse/           # similar-func, wrapper-bypass (TF-IDF over external callees + stmt runs)
│   └── api/             # api-new (new exported names unused by other modules/packages)
├── lang/
│   ├── internal/ts/     # Shared gotreesitter traversal, span, comment & scope helpers
│   ├── golang/          # Go tree-sitter adapter + go.mod import path resolver
│   ├── typescript/      # TS/TSX tree-sitter adapter + relative/index/barrel/tsconfig resolver
│   └── java/            # Java tree-sitter adapter + package/import resolver
└── cmd/vibekill/        # CLI (main.go, config.go, report.go, seen.go, default.yaml)
```

## 3. Normalized IR Summary

- **`Pos` / `Span`**: 1-based `File`, `Line`, `Column`, plus 0-based byte `Offset`. `Pass.Report(span, format, args...)` replaces `token.FileSet`. Checks report narrow spans (`NameSpan` for declarations, `SigSpan` for missing docs) so `-diff` only fires when a declaration's name/signature changed.
- **`DeclSpan`**: Top-level declarations (`Func`, `Type`, `var`/`const`) with `Name` (e.g. `Dial`, `T.Get`, `DefaultTimeout`) and full `Span`, used by `Pass.declName` to populate `Finding.Decl` for `seen` hint deduplication.
- **`CommentGroup`**: Merged consecutive line comments or a single block comment, with raw text, stripped prose text (stripping leading `*` in JSDoc `/** ... */`), and directive classification. Produced by a shared `GroupComments` helper from tree-sitter `comment` nodes. Directive detection does **not** assume "no space after `//`" so TS suppressions like `// eslint-disable-next-line` and `// @ts-ignore` are handled cleanly.
- **`File`**:
  - `Path`, `Lang`, `PackageName`, `ModulePath` (directory import path in Go; normalized file path in TS), `Test`, `Span`
  - `Doc *CommentGroup`, `Comments []*CommentGroup`
  - `Decls []DeclSpan`
  - `Imports []Import`, `Exports []Export`, `UsedExports []ExportRef`
  - `Funcs []*Func`, `Types []*Type`
  - `Idents map[string]int` (per-file identifier counts; aggregated into `Pass.Idents` for Go's package-scoped `single-use-func`, used directly per-file for TS's file-scoped `single-use-func`)
  - `LocalKeys []string` (local function/method/field keys for `reuse` exclusion)
  - `LangFindings []LangFinding` (emitted by adapters for purely syntactic idiom checks: `nolint`, `skip-test`, `failed-to`, `log-and-return`, `blank-err`, `recover`, `empty-catch`)
- **`Func`**:
  - `Name`, `DeclName` (`Dial` or `T.Get`), `Receiver`, `Span`, `NameSpan`, `SigSpan`
  - `Doc *CommentGroup`, `Exported`, `HasBody`, `IsMethod`
  - `Lines`, `Complexity`, `StmtCount`, `Params []string`
  - `DeclIdents []string` (all identifier tokens in the function signature — name, receiver, parameter names/types, return types — for `restateDoc` parity)
  - `Comments []*CommentGroup`, `CodeLines map[int]bool`
  - `Calls []Call`, `Blocks []Block` (for `reuse` part-matching)
  - `StmtsByLine map[int]StmtInfo` (`HeadIdents`, `KindWords` for `restate`)
  - Body shape summaries: `PassThrough bool`, `GetterField string`, `ReturnsLiteral bool`
- **`Type`**:
  - `Name`, `Kind` (`struct`, `interface`, `class`, `type`, `enum`), `Span`, `NameSpan`
  - `Doc *CommentGroup`, `Exported`
  - `DeclIdents []string` (all identifier tokens in the type declaration — name, fields/types, methods — for `restateDoc` parity)
  - `FieldCount int` (for TS classes, includes constructor parameter properties like `constructor(private x: number)`), `Methods []string`, `Implements []string`
- **Lexical scope tracking in adapters:** Both Go and TS adapters maintain a lightweight lexical scope stack over parameters and local variable declarations inside function bodies to replace `ast.Ident.Obj` for `reuse` (skipping local function variables and shadowed imports) and `api-new` (skipping selectors on local variables).

## 4. Check Matrix (Go, TypeScript & Java)

| Check | Default | Go | TypeScript | Java | Notes |
|---|---|---|---|---|---|
| `package-doc` | error | Yes | Skip | Skip | Go-only package comment convention |
| `doc` | error | Yes | Yes | Yes | Go checks `Name` prefix + `interfaceMethods`; TS & Java check JSDoc/Javadoc on complex/long/exported functions & types without name-prefix requirement; Java skips `@Override` and `Object` methods for exported-doc |
| `comment-length` | error | Yes | Yes | Yes | Shared |
| `comment-density` | error | Yes | Yes | Yes | Shared |
| `restate` | error | Yes | Yes | Yes | Shared matcher; per-language `DeclIdents` & `StmtInfo` |
| `separator` | error | Yes | Yes | Yes | Shared |
| `getter` | hint | Yes | Skip | Skip | Go-only (`GetX` → `X`) |
| `pass-through` | hint | Yes | Yes | Yes | Shared |
| `single-use-func` | hint | Yes | Yes | Yes | Go: package-scoped (`Pass.Idents`); TS: file-scoped (`File.Idents`); Java: file-scoped `private` methods |
| `one-impl-interface` | hint | Yes | Yes | Yes | `Repo: true`: Go groups by directory/package; TS & Java check across the repo (`implements` or structural match) |
| `empty-type-methods` | hint | Yes | Yes | Yes | Go: empty `struct` with methods; TS & Java: standalone `class` with no fields, no superclass/interfaces, and methods |
| `literal-constructor` | hint | Yes | Skip | Skip | Go-only (`newX` returning composite literal) |
| `util-package` | hint | Yes | Yes | Yes | Go & Java: package name (deduped per package); TS: dir or file stem |
| `log-and-return` | hint | Yes | Yes | Yes | Go: `if err != nil { log; return err }`; TS: `catch` with console/logger + throw; Java: `catch` with logger/`System.err`/`printStackTrace` + throw |
| `failed-to` | hint | Yes | Yes | Yes | Go: `Errorf`/`New("failed to...")`; TS: `new Error("failed to...")`; Java: `new *Exception`/`*Error("failed to...")` |
| `blank-err` | hint | Yes | Skip | Skip | Go-only (`_ = err`) |
| `empty-catch` | hint | Skip | Yes | Yes | TS & Java empty `catch {}` |
| `nolint` | hint | Yes | Yes | Yes | Go: `//nolint`, `//lint:ignore`; TS: `eslint-disable`, `@ts-ignore`, `@ts-expect-error`, `@ts-nocheck`, `biome-ignore`; Java: `@SuppressWarnings`, `CHECKSTYLE:OFF`, `NOPMD`, `NOSONAR`, `noinspection` |
| `skip-test` | hint | Yes | Yes | Yes | Go: `t.Skip*`; TS: `it.skip`, `test.skip`, `describe.skip`, `xit`, `xtest`, `test.todo`; Java: `@Disabled`, `@Ignore`, `@Test(enabled = false)` |
| `recover` | hint | Yes | Skip | Skip | Go-only (`recover()`) |
| `similar-func` | hint | Yes | Yes | Yes | Shared TF-IDF over external callees + stmt runs |
| `wrapper-bypass` | hint | Yes | Yes | Skip | Shared call-ratio check (skipped for Java methods since all methods have `IsMethod: true`) |
| `api-new` | hint | Yes | Yes | Yes | Shared diff vs `Base`; Go module = dir import path, TS module = per-file path (+ barrel re-exports), Java module = declared package (`public` top-level types) |

## 5. TypeScript Adapter Specifics

- **Files:** `.ts`, `.tsx` (skipping `.d.ts`, `node_modules`, `dist`, `build`, `.next`, `coverage`, hidden dirs). Test files: `*.test.ts(x)`, `*.spec.ts(x)`, or under `__tests__/`.
- **Functions:** `function_declaration`, `method_definition`, and top-level `const`/`let` bindings initialized to `arrow_function` or `function_expression`.
- **Exports & Imports:** Handles `export function/class/interface/type/const`, `export default`, `export { a, b as c }`, `export * from './x'` barrel re-exports, named/aliased/default/namespace imports, relative resolution (`./foo` → `./foo.ts`, `./foo.tsx`, `./foo/index.ts`), and `tsconfig.json` `compilerOptions.paths` / `baseUrl`.
- **Complexity:** `if_statement`, `for_statement`, `for_in_statement`, `while_statement`, `do_statement`, `switch_case`, `catch_clause`, `ternary_expression`, and logical `&&`, `||`, `??`.
- **Builtins / Generic:** Exclude JS/TS globals (`console`, `Object`, `Array`, `Math`, `JSON`, `Promise`, `Error`, `Map`, `Set`, `Number`, `String`, `Boolean`, `Date`, `RegExp`, `parseInt`, `parseFloat`, `setTimeout`, etc.) from `similar-func` external-callee matching.

## 6. Execution Phases

1. **Phase 1 — Architecture & Design** (this document + repo/go.mod setup) → Review & commit.
2. **Phase 2 — Core IR, Runner, Diff & CLI Skeleton** (`vibekill.go`, `ir.go`, `lang.go`, `diff.go`, `cmd/vibekill/*` + unit tests; kept minimal without unused stubs) → Review & commit.
3. **Phase 3 — Go Tree-sitter Adapter & Shared Checks** (`lang/golang`, `comments`, `patterns`, `reuse`, `api` + full test suite ported from `govibekill` for parity) → Review & commit.
4. **Phase 4 — TypeScript Tree-sitter Adapter & TS Checks** (`lang/typescript`, TS idiom checks, `empty-catch`, import/barrel/tsconfig resolution + comprehensive TS test suite) → Review & commit.
5. **Phase 5 — Multi-language Integration, Docs & Final Verification** (mixed Go+TS repo tests, `README.md`, self-check on `vibekill` and `govibekill`, `go test ./...`) → Review & commit.
