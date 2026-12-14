# Design

Drafted by the developer run for #705 at `23b3e34` (`claude`, `claude-opus-5-5`, `medium`). #709 D2 B and #712's
checked index are in; this settles which fields become entities, how their uses link and what the answer says.

## Context

- **Fields today.** `extractTypeSpec` makes one entity per top-level struct and turns each field's type into a
  `references` (or, embedded, `embeds`) edge of the struct (`source/ast/golang/parser.go:438-465`). No field has an
  ID, so nothing can point at one.
- **The checked index.** `fileCollect.record` resolves each identifier through `types.Info.Uses` and asks
  `checker.target` for an indexed entity (`source/ast/golang/typecheck.go:725-745`, `:790-822`); `target` returns
  nothing for a field (`:795`), and maps every other declaration by file, the line of its name and its name
  (`declKey`, `:117-121`). Uses become `code.relationship.uses`, walked for impact as `used_by`
  (`source/fusion/lens/code/code.go:123`). A use outside the root maps only for functions and methods (`outsideRef`,
  `:831`).
- **IDs.** `NewScopedCodeEntity` builds `<path>-<scope...>-<name>` under the type segment (`source/ast/entities.go:
  135-188`); methods use their receiver as scope.
- **Seeds and notes.** `code_impact` seeds by byte-exact title (`processor/code-context/exact_seed.go:94`); the
  coverage table gives each Go kind its note and leaves `complete` false (`processor/code-context/dependents.go:
  293-302`); a kind without a row gets the provider sentences and no kind sentence.
- **Removal.** A symbol dropped from a live file is marked `symbol_removed` through the file's containment
  (`processor/supersession/containment.go`), which every entity of the file joins (`parser.go:198-206`).
- **Size.** Exported named fields of top-level structs, test files included: semsource 1,372 (3,193 with
  unexported) against 8,622 top-level declarations; semengine 2,012 (5,268) against 14,596.

## Goals / Non-Goals

Goal: I03 C1-C3 found by `code_impact SourceRoots` with no wrong assertion and no other entry lost.
Non-goals: unexported fields, other languages, tag or literal search (#706), cross-repository field uses.

## Decisions

### D1 Which fields become entities
- **A (recommended).** Every exported, named field of a top-level struct type declaration, in test files too. Blank,
  embedded and unexported fields, and fields of nested anonymous struct types, get none. About 14% more Go symbols.
- **B.** Every named field, exported or not: about 36% more Go symbols, and answers about a type's private state.
- Adopter seam: none; a reseed mints the nodes.

### D2 Identity and title
- **A (recommended).** Type `field` (`ast.TypeField`), scope the struct's name, name the field's:
  `...golang.field.config-config-go-Config-SourceRoots`. Title is the bare field name, as for methods, so the exact
  lookup a reader types finds it; `Signature` is `Name Type` (the field's source text without the tag), the doc or
  line comment is its comment, `ContainedBy` its file. The new type segment cannot collide with an existing ID; two
  structs of one file have distinct names, and `A, B int` gives two names on one line, which `declKey` separates.
- **B.** Title `Config.SourceRoots`. No crowding of common names, but `code_impact SourceRoots` stays empty.
- Indexing profile: content, like constants and variables (`entities.go:224-226`), so names and comments are
  searchable; ontology class `PrescriptiveInformationContentEntity` (`source/ontology/ontology.go:62-77`).

### D3 Where a field's uses come from
- **A (recommended).** Only the checker. Existing declaration lookups (`declKey`, used by `owner` and `target`)
  stay unchanged, and field entities never enter `byDecl`: a field and a declaration can share file, line and name
  (`type T struct{ T int }`), and so can an outer and an inner field on one line
  (`type Outer struct{ X int; Inner struct{ X int } }`). For fields only, `target` maps a field `*types.Var`
  through `Origin()` (a generic instance's field to its declaration) and matches the origin identifier's exact
  source position (file, line and column) to an admitted named field entity, whose name column the pass keeps
  beside its declarations without publishing it; an unmatched field (the inner `X`) yields no edge. The same local
  admission applies as for every other target. Every resolved identifier counts: a selector, a promoted selector (the checker resolves it to the
  declaring field), a composite-literal key, an assignment target. The source is the enclosing entity, as today;
  a field's own declaration is a definition, not a use, and records nothing. A field outside the root gets no edge.
- **B.** Also teach the hand resolver selector reads on typed receivers. It needs type inference by hand (#709's
  issue map under D2 A) and would add a second answer to reconcile; no inventory entry needs it.

### D4 What the answer says
- **A (recommended).** A coverage row `golang/field` with `complete` false and the note "In hand-resolved packages,
  this index links no use of a Go struct field, and it links no use from another repository." It follows the
  provider sentences like every Go row.
- **B.** No row: provider sentences only. A field in a hand package would then not say its list is empty by
  construction.

### D5 The struct's own edges
- **A (recommended).** Unchanged: the field's type stays a `references` edge of the struct, so every existing answer
  keeps its edges; the field node has no outgoing edge.
- **B.** Move the type reference onto the field. A more precise graph, but every struct's impact answer changes and
  `references` would need the field-to-struct walk to keep today's closures.

## Risks / Trade-offs

- Common names (`Name`, `ID`, `Config`) gain field seeds in `code_impact`; scored lookups do not collide (checked
  against the corpus), and the inventory rerun shows any loss.
- More entities lengthen seeds and grow the graph by about 14% of Go symbols; the rerun reports seed time.
- An importer not re-checked after a field moves keeps its edge until re-checked; the stale-importer sentence covers
  it.

## Migration Plan

New IDs only: no ID is rewritten, so no storage break. A reseed mints every field; without one, a file's fields
appear when it is next republished.

## Open Questions

Each of D1-D5 needs the owner's ruling. Recommended: D1 A, D2 A, D3 A, D4 A, D5 A.
