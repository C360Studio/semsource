# Design

Drafted by the developer run for #796 at `a10ac26` (`claude`, `claude-opus-5-5`, `medium`). It extends #706's
`go-literal-search` design to the TS/JS and Svelte parsers; the storage, lookup and search seed stay as that design
settled them.

## Context

- **What already exists.** `CodeEntity.SetLiterals` bounds values (dedupe, 1-200 bytes, valid UTF-8, 64 per symbol)
  and `CodeEntity.Triples` emits one `code.literal.pNNN` fact per value, partitioned by FNV-1a
  (`source/ast/literals.go`, `source/ast/entities.go:303-306`). `literalSeedClient` asks graph-index's value filter
  on the query's partition and seeds every live, in-scope holder, whatever its language
  (`processor/code-context/literal_seed.go`). Only the Go parser calls `SetLiterals`
  (`source/ast/golang/parser.go:292-333`); the "Go only" is the parsers', plus the tool text
  (`processor/mcp-gateway/component.go:112`).
- **Where TS/JS entities are minted.** `source/ast/ts/parser.go`: `extractClass` (`:679`), `extractMethod` (`:779`),
  `extractInterface` (`:821`), `extractTypeAlias` (`:858`), `extractEnum` (`:879`), `extractFunction` (`:900`),
  `destructuredEntities` (`:998`) and `simpleDeclaratorEntity` (`:1028`); the file entity in `ParseFile` (`:213`).
  The walk stops below every local scope (`IsLocalScope`, `:484`), so a nested declaration is part of its enclosing
  entity's source, never an entity of its own.
- **Svelte.** `source/ast/svelte/parser.go` keeps its own copies of the function, interface, type alias and
  declarator extractors (`:441-640`) over the one script block it reads (`findScriptContent`, `:239`, first
  `script_element` only), parsed with the TS grammar; the component entity is built in `populateEntities` (`:114`).
- **Tree shape (probed on the pinned smacker grammar).** A quoted string is `string` with `string_fragment` and
  `escape_sequence` children; a template is `template_string` with `string_fragment`, `escape_sequence` and
  `template_substitution` children; string literal types (`"r" | 's'`) and object keys (`{"k-v": 1}`) are `string`
  nodes too.

## Goals / Non-Goals

Goals: every literal an agent copies from ordinary TS/JS/Svelte script source finds the declaration (or module or
component) that spells it, through the existing lookup. Non-goals: markup literals, a second script block, other
languages, substring or case-folded matching, a "not searched" note (proposal § Non-goals).

## Decisions

### D1. One shared collector in `source/ast/ts`

`ts.Literals(node, source, skip func(*sitter.Node) bool) []string` walks `node` in source order and returns each
`string` and `template_string` value, unbounded; `SetLiterals` bounds them as in Go. Decoding: `string_fragment`
text is kept as is; `escape_sequence` decodes JavaScript's single-character escapes (`\n \t \r \b \f \v \0 \\ \' \"
\``), `\xHH`, `\uHHHH` and `\u{H…}`; a line continuation adds nothing; any other escape yields its character, as
JavaScript does. A value holding a lone surrogate is invalid UTF-8 and `BoundLiterals` drops it. Svelte calls the
same function, so both parsers decode alike.

### D2. Templates record each static part

A `template_string` without substitutions is one value. With substitutions, each run of fragments and escapes
between them is its own value (`` `${base}/flowbuilder/flows` `` → `/flowbuilder/flows`;
`` `${a}-${b}` `` → `-`). Literals inside a `${}` are walked like any other expression. Alternative rejected:
skipping templates with substitutions misses the most common way a UI builds a route. Limit, disclosed: a part
that also carries a query string or a second path segment around a substitution is not the bare route.

### D3. Each declaration holds its own source; top-level statements go to the module or component

- function, arrow-function const, method, interface, type alias, enum: the whole declaration node.
- class: the class node with `method_definition` children skipped (`skip`), since each method holds its own;
  field initializers, including arrow-function fields, stay on the class (they are not methods here).
- const/var with a plain name: its declarator (type annotation and initializer). In a destructuring declarator,
  each binding holds literals from its own default expression plus those of the shared initializer. A sibling's
  default stays with that sibling. The binding nodes come from the `CollectPatternBindings` walk both extractors
  already run; in `let { endpoint = "/runs", title = "Runs" } = $props()`, `endpoint` holds `/runs` only and
  `title` holds `Runs` only.
- `.ts`/`.js` file entity: every top-level statement that is not one of the above declarations, nor an
  `import`/`export … from` statement (module specifiers are already import edges). An `export` wrapping a
  declaration counts as that declaration. Svelte component entity: the same rule over the script's top level.
- A declaration inside a namespace is minted with its namespace scope and holds its own source; the namespace
  statement itself is a declaration container, not a top-level statement, so nothing is recorded twice.

### D4. Tool text and nothing else outside the parsers

The `code_search` description's literal sentence is reworded so Go, TypeScript, JavaScript and Svelte symbols are
all found by an exact string literal, and only Go symbols by a struct tag key. The
predicates, bounds, partitions, seed client and ranking guard are unchanged, so the existing guard test still covers
"literals stay out of ranking text".

## Risks / Trade-offs

- **Partition load.** More holders per partition lengthens each lookup (graph-index reads holders one by one;
  busiest 0.92 s at #706). A common UI value (`""` is dropped; `"button"`, `"/"`) could make one partition hot.
  Mitigation: task 3.1 measures the busiest partition with the UI corpus on the mini; if it is not well inside 5 s,
  stop and report before changing partitions.
- **More top-level holders.** A large module's file entity may hit the 64-value cap; values past it are counted in
  the existing debug log (the `BoundLiterals` shortcut).
- **No reseed required.** Facts appear on each file's next publish; IDs are unchanged.

## Migration Plan

None. A deployment sees TS/Svelte literals after its next full parse; a clean reseed gives them everywhere.

## Open Questions

None beyond the proposal's decisions, each with a recommended option.
