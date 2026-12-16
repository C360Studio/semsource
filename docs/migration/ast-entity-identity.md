# Migration: one entity ID per code declaration

Code entities used to collide: two declarations in one parse could get the same entity ID. The usual cases
were Java overloads, block-scoped TypeScript locals and Go `_` declarations. SemEngine graph-ingest merges same-key
writes per (predicate, source) set, so a collision did not keep the last declaration. It stored a **hybrid**:
predicates from both declarations, with a body picked by a race. After this change every declaration in a parse has
its own ID, or none at all ([#329](https://github.com/C360Studio/semsource/issues/329), OpenSpec change
`fix-ast-id-collisions`).

**This is an identity break. Provision fresh storage and re-ingest.** Existing IDs are not aliased or rewritten
(AGENTS.md rule 1).

## How to migrate

As at the beta.10 cutover: stop the stack, delete the graph state, and start again. Seeding is the first pass of
the normal loop, so there is nothing to export or replay.

```bash
docker compose down -v      # -v removes the NATS volume holding graph state
docker compose up -d
```

Wait for `/source-manifest/status` to report `phase: "ready"` before querying.

An in-place re-ingest is not enough, for two reasons:

- Existing IDs are never aliased or rewritten, so everything stored under a beta.10 ID stays in `ENTITY_STATES`
  next to the new entities.
- A hybrid whose ID survives keeps the other declaration's predicates. Examples are a C/C++ name declared twice in
  one file and a Python getter that shared its ID with its setter. Since
  [#336](https://github.com/C360Studio/semsource/issues/336) a republish removes a predicate its source stopped
  emitting, but only when the process knows the content changed: a watch edit, or a reindex that finds a file's hash
  differs from the one it recorded. The first pass after a start never reconciles, so a restart over beta.10 storage
  leaves the hybrid as it is until that file is next edited. The corpus would look migrated while still serving
  hybrids.

The other post-beta.10 identity breaks (config files, TypeScript `declare module`) ride the same reseed; the
[beta.11 adoption note](../integration/beta11-adoption-note.md) lists them all.

## What changes in identity

- **Java methods and constructors** carry a signature discriminator on every declaration, overloaded or not:
  `...-ModulePermissions-cloneAsTemplatePermission-c6e67c`. It hashes the kind plus the parameter type text, with
  type arguments erased, array dimensions kept, and type variables reduced to their first bound. Renaming a
  parameter or adding a sibling overload does not change it.
- **TypeScript, JavaScript and Svelte** accessor pairs and static members get distinct IDs. Namespace members
  are scoped by their namespace chain: `namespace A.B { export function g() {} }` gives `...-A-B-g`. A member of
  `declare module "m" {}` is scoped by a segment built from the raw specifier, `module-m-4c89ba36-0`, whose
  hash keeps `"foo.bar"`, `"foo/bar"` and `namespace foo.bar` apart
  ([#340](https://github.com/C360Studio/semsource/issues/340)). Members of `declare global {}` stay unscoped. Other
  module-level IDs are unchanged.
- **Python property setters and deleters** get `-setter` and `-deleter` instances (`...-Tokenizer-model-setter`);
  the getter keeps the plain name ([#338](https://github.com/C360Studio/semsource/issues/338)).
- Every other code ID is unchanged in shape. Docs, git and URL entities are not affected by this change. Config-file
  entity IDs changed separately (#348, #375, #384); see the
  [beta.11 adoption note](../integration/beta11-adoption-note.md).

## What you will no longer see

These are deliberate, and each was ruled on #329 or #338.

- **A C/C++ name declared more than once in one file is one entity.** A prototype and its definition, the branches
  of an `#if`, and a redefined `#define` fold together: the definition supplies the facts, otherwise the first in
  source order. Another `#if` branch's calls are not recorded. C++ overloads in a `.h` read by the C parser keep only
  the first overload; declare `cpp` on the watch path to index them.
- **Python `@overload` stubs are not entities when the implementation exists**, and a name bound twice in one scope
  keeps its last binding, the one Python runs.
- **Locals are not entities.** Function-scoped TS/JS/Svelte declarations, local functions included, no longer
  appear, and test-file locals go too. Non-exported members of a namespace declared more than once in the same file
  go too. Each body's private declarations are separately scoped in TypeScript but would share one ID, and calls to
  them emit no edge. So do block-scoped declarations at module level: anything declared inside a module-level
  `if`/`else`, `try`/`catch`, loop, `switch` or bare `{}` block, `var` and classes included. Namespace members are
  kept.
- **IIFE-, AMD- and UMD-wrapped JavaScript indexes as a file only.** Everything inside the wrapper function is
  local, so such a file contributes its file entity and nothing else.
- **Go `func init()` and blank declarations are not entities.** This covers `var _`, `const _`, `func _` and
  `type _`. A function called only from `init` loses that caller edge. A *method* named `init` is still indexed.
- **Same-arity Java overload calls have no edge.** A call binds to the one in-repo overload that accepts its
  argument count. When two overloads take the same count, no edge is emitted rather than a guessed one. A unique
  in-repo match still links when the receiver's hierarchy leaves the repo. On OSH, before a later fix restored
  some edges, this kept 91.9% of Java `calls` edges (23,319 → 21,432).
  Two smaller losses follow from the same rule. An override whose parameter types are spelled differently from the
  base declaration (`foo(T)` on a generic base against `foo(String)` in the subclass, or `foo(List)` against
  `foo(java.util.List)`) counts as a second overload, so a call that both accept emits no edge: 36 call sites on OSH.
  Varargs are stricter than javac: `f(T, Object)` alongside `f(T, String, Object...)` is ambiguous at two
  arguments.
- **Unminified twins of minified assets index as files only.** A vendored `X.js` next to `X.min.js` is a file
  entity. Set `index_vendored_js: true` on the source in `semsource.json` to index it in full again.

## What you gain

- No hybrids: on the 5.1 probe, colliding IDs went from 56 to 0 on dogfood and from 2,264 to 0 on OSH core, with
  zero hybrids after.
- A runtime guard: a duplicate ID inside one parsed file is published once, and the source's status reports it as
  `id_collisions`. Duplicates *across* files, such as `a/b.ts` and `a-b.ts`, which fold to one ID, are caught on the
  initial index and on every reindex: the later file is skipped, and watch edits to it are refused, until the
  surviving file is deleted. Two limits remain. With `index_interval` off, a fold is never released. And a file that
  loses only some symbol IDs to another file, while keeping its own file ID, is not refused on watch.
- Rank-stable results across restarts and source order: the tier 0 R1 check is 36/36, where beta.10 scored 35/36
  ([#324](https://github.com/C360Studio/semsource/issues/324);
  [record](../../scripts/scorecard/results/SUMMARY-fix329-tier0.md)).

## Known follow-ups

- A file edited while SemSource was down keeps the predicates it dropped until its next edit; closing the gap
  depends on upstream semengine#730.
- TypeScript scope segments joined with `-` are not injective: identifiers deliberately spelling a segment's hash
  can share an ID, and the runtime guard keeps the first
  ([#380](https://github.com/C360Studio/semsource/issues/380)).

Fixed since this note was first written: Python, C and C++ collisions
([#338](https://github.com/C360Studio/semsource/issues/338), above); calls inside Java anonymous, local-class and
local interface or enum bodies no longer bind to the enclosing class
([#339](https://github.com/C360Studio/semsource/issues/339), #342); re-ingest drops predicates a source stopped
emitting, on a known content change ([#336](https://github.com/C360Studio/semsource/issues/336), #346).

## Later break: methods of generic Go types (#759)

This one comes after the break above, in the first release that carries
[#759](https://github.com/C360Studio/semsource/issues/759). It needs its own reset: **provision fresh storage and
re-ingest.** Old IDs are not aliased or rewritten.

**What changes.** A method of a generic Go type now has the type's name in its ID, as a plain type's method always had.
`func (v *View[T]) Run()` in `view/view.go` was `...golang.method.view-view-go-Run` and is now
`...golang.method.view-view-go-View-Run`. Type parameters are not part of the ID, so renaming one changes nothing. The
method also links to its type, so `code_impact` on `View` lists `Run`, and `View.Run` in a document can link to it.
A receiver written in parentheses, which `gofmt` removes, changes the same way. No other ID changes.

**Why.** Two generic types in one file that each declare a `Get` shared one ID. The second method was missing, and its
callers were listed under the first.

**How to reset.**

1. Put every source you added at runtime in the config file the stack mounts. The reset empties the retained
   configuration.
2. Stop the stack, remove only SemSource's NATS storage, and start the new release. Items 1 to 3 of the
   [beta.13 adoption note](../integration/beta13-adoption-note.md) give the commands; read the new release for
   `beta.13`.
3. Wait for `/source-manifest/status` to report `phase: "ready"` and `index.ready: true`.
4. Look up every saved entity ID again. A fresh store mints a new platform identity, so all of them change.

**What you see if you upgrade in place.** Nothing refuses the old store and no message names the problem. Observed on a
small store written by the old code and then opened by the new:

- Callers move to the new IDs at the first start, but the old method entities stay.
- **A source indexed once** (`watch: false`, no `index_interval`): the old copy is never marked. A lookup by name
  returns both, and the type and the functions the method calls list it twice. A document that names the method without its
  type keeps its link to the old copy, and a document added later gets no link.
- **A watched source:** the old copies were marked `symbol_removed` at the first sweep, one minute after the start, and
  the document link moved to the new ID. Lookups and `dependents` then leave the old copy out, but the caller list in
  `code_context` still includes it.
