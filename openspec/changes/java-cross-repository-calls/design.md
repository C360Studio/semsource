# Design

## Context

All lines at `origin/main` `ec33936`.

- **Go's mechanism.** One process-wide registry, effective authority → registrations by path watcher, each holding
  one immutable `*golang.View` (`processor/ast-source/peers.go:40`). `install` (`:76`) marks every frozen reader
  that missed a first view, which starts its re-link (`relink.go:36`). `read` (`:164`) snapshots every other path's
  view; two claimants give no owner. `passPeers` (`:214`) reads once per pass and returns nothing unless the path
  has a Go parser; `installView` (`:238`) installs only after an uncancelled, accepted pass. The parser sees the
  lookup only during one parse (`component.go:1285`); a watch parse reads afresh only for `.go` (`component.go:1241`).
  The view is built from what each walk parse carried on its result (`source/ast/entities.go:427`,
  `source/ast/golang/peers.go:165`), never from disk afterwards (the round-limit finding on PR #587).
- **Java's binding.** One shared occurrence binding, `typeBinding` (`source/ast/java/calls.go:638`), from
  `bindWritten` (`:652`): `proved` is the canonical name of a type outside the tree, set by a single-type import
  (`:739`, through `resolveJavaTypeIn`, `imports.go:143`), a full name or an import-qualified dotted name
  (`dottedBinding`, `:896`); `withheld` is doubt nothing may reverse (rulings on #830 to #836). `external` is the
  marker a link records and may echo a spelling that proves nothing (`dottedBinding`).
- **Java's call sites.** `callTargetID` (`:2190`) emits `external:<marker>.<method>` for a receiver or static type
  outside the tree (`:2220`, `:2228`); `constructorTargetID` (`:2251`) emits nothing then. In-tree calls collect
  candidates with `methodCandidates` (`:1062`; ancestors outside the tree contribute nothing, #329 Q1 B) and pick by
  `selectByArity` (`:1683`).
- **Answers.** A `caller` in another repository already carries `linked_by: import_path_and_symbol`
  (`processor/code-context/dependents.go:576`), whatever its language.

## Goals / Non-Goals

Goal: #682's three criteria for Java — a call from A into B resolves to B's entity by Go's mechanism; a
two-repository fixture proves it, B indexed after A included; an unresolvable call is never linked to a same-named
symbol of another repository. Non-goals: TypeScript (#803), non-call edges, static and on-demand imports, calls
through an inherited peer parent or field, classpath and version models.

## Decisions

### D1 The view: per canonical name, the candidates the owner's resolver collects (recommended)

| Option | What changes | Cost and blast radius | Forecloses |
| --- | --- | --- | --- |
| **A** | At the end of a walk parse, the Java parser records, per type the file declares, its canonical name and per method name `methodCandidates` minus private and implicit ones, plus explicit constructors, each with the ID `callableID` builds (`JavaDecls` beside `GoDecls`). `BuildView` keeps a name only when every candidate's ID was admitted, drops a canonical name two files declare, and returns nil with no Java file | +2.9 s on an osh-core pass (13.3 → 16.2 s), one snapshot per path | nothing |
| B | Declared methods only | Cheaper; a call on `ISensorModule` to a method `IModule` declares gets no edge | nothing |
| C | Build after the pass from disk | Reintroduces the stale-input class PR #587 removed | correctness |

### D2 The registry holds a second language (recommended)

| Option | What changes | Cost and blast radius | Forecloses |
| --- | --- | --- | --- |
| **A** | A registration holds a Go view and a Java view; a first view of either language is an arrival frozen readers that missed it owe a re-link for. `passPeers` reads one snapshot for both, and a Java-only path reads too. A watch parse of a `.java` file resolves with a fresh read, so an edit does not drop its links until the next sweep. Java lookup: the one view declaring the canonical name, two give none | Go behaviour unchanged (its tests pass unchanged) | nothing |
| B | A second registry | Duplicates locking, re-link and stop handling | nothing |

### D3 What consults the view (fixed by the rulings on #830 to #836)

Only a binding with `proved != ""`, `cm == nil` and not `withheld`: the receiver of a typed variable or field, a
static call's type, and a `new` expression's type. A match selects by `selectByArity`'s rule over the peer's
candidates; no unique match keeps today's marker (calls) or no edge (constructors). An in-tree binding always wins,
so a package split across repositories links only through an import and never by its bare name.

### D4 Overloads on a peer type with an outside ancestor: today's in-tree rule (recommended)

| Option | What changes | Cost and blast radius | Forecloses |
| --- | --- | --- | --- |
| **A** | The peer's candidates are what its own resolver sees; an ancestor outside both repositories contributes nothing, as in-tree | Same risk the owner accepted in-tree (#329 Q1 B) | nothing |
| B | Drop every method name of a peer type with any unread ancestor | Fewer links, measured nowhere | nothing |

### D5 Inherited peer parents: a follow-up (recommended)

A class in A extending B's class calls B's methods unqualified; `methodIDIn` walks only in-tree ancestors. Linking
needs the override comparison of #830 to #834 across two trees. 206 of 917 addon files have such a parent. Option
B, doing it here, roughly doubles the change and its review surface.

Adopter seam: no setting, no ID change, no reseed. Doing nothing after upgrade: Java callers gain edges at their
next full pass once both repositories are indexed under one authority.

## Sibling shapes (task 1 proves each with exact edge sets, fixtures compiled with javac 21)

| Shape | Outcome |
| --- | --- |
| B indexed before A; after A (swept, and frozen via re-link) | links |
| B removed (its source stops) | no link at A's next pass; a frozen A keeps its seed result (Go's D4) |
| Same canonical name in two other repositories | no link |
| Same simple name, different package in B and C | links to the imported one |
| Overloads by arity; two same-arity overloads; varargs | one link; none; Java's arity rule |
| Package split across A and B, bare name / imported name | none / links |
| A declares the canonical name too | A's own type |
| Wildcard import; static import; `java.lang` spelling | none |
| Receiver name withheld (two declarations, shadow) | none |
| Implicit default constructor; private method | none |

## Risks / Trade-offs

- Version skew: A links by name to B's last index, not the version A pins (Go's D4; `linked_by` says so).
- A peer view's memory: 2,457 types and 40,533 method names on osh-core, held once per path.

## Migration Plan

New edges only; no identity change, no reseed. Rollback is a revert; the next full pass restores the markers.

## Open Questions

- D1 A, D2 A, D4 A, D5 A recommended; D3 follows the rulings. Approving accepts all.
