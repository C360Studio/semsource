# Design

## Context

All lines at `origin/main` `ec33936`. Revised on the judge's ruling at `sha256:074fbe7727bc` (PR #837).

- **Go's mechanism.** One process-wide registry, authority → registrations by path watcher, each one immutable
  `*golang.View` (`processor/ast-source/peers.go:40`); a reader records one path-only `saw` bit per registration
  (`:53`). `install` (`:76`) marks every frozen reader that missed a first view, which starts its re-link
  (`relink.go:36`). `read` (`:164`) snapshots other paths' views; two claimants give none. `passPeers` (`:214`)
  returns nothing without a Go parser; `installView` (`:238`) installs only after an accepted pass. A watch parse
  reads afresh only for `.go` (`component.go:1241`). The view comes from what each walk parse carried
  (`source/ast/entities.go:427`, `source/ast/golang/peers.go:165`), never from disk afterwards.
- **Frozen re-link.** `relinkGuard` (`relink.go:104`) always calls `CoveredBy` (`:120`), which refuses a nil
  record (`source/ast/golang/inputs.go:43`); `WalkInputs` is nil without a Go parser (`inputs.go:75`,
  `component.go:1176`), so a Java-only frozen path is always refused today.
- **Java's binding.** `typeBinding` (`source/ast/java/calls.go:638`) from `bindWritten` (`:652`): `proved` is a
  canonical name outside the tree (`:739`; `dottedBinding`, `:896`), `withheld` doubt nothing reverses (#830-#836).
  `bareClass` (`:702`) checks nearer bindings (`nearerMayBind`, `:813`; `unreadAncestorIn`, `:1516`) only for a
  cross-root match, so an imported name is proved even where an inherited member type or a type variable binds
  first. `extractImportMap` (`imports.go:23`) merges static and ordinary imports. `oneType` (`:1797`) calls two
  declarations one type when their markers are equal strings.
- **Java's call sites.** `callTargetID` (`:2190`) emits `external:<marker>.<method>` for a type outside the tree;
  `constructorTargetID` (`:2251`) emits nothing then. Records get implicit members (`addImplicit`, `:332`) that take
  part in `selectByArity` (`:1683`) with no entity.
- **Answers.** A `caller` in another repository already carries `linked_by: import_path_and_symbol`
  (`processor/code-context/dependents.go:576`), whatever its language.

## Goals / Non-Goals

Goal: #682's criteria for Java. Non-goals: TypeScript (#803), non-call edges, on-demand imports, calls through a
parent class from another repository (#838), classpath and version models.

## Decisions

### D1 The view: per canonical name, every candidate the owner's resolver collects

At the end of a walk parse the Java parser records, per type the file declares, its canonical name and per method
name `methodCandidates` minus private ones, plus its constructors (`JavaDecls` beside `GoDecls`). Implicit
candidates stay, with no target ID; so does a candidate whose ID the pass did not admit. Selection runs over all of
them, and a call links only when the unique winner has an admitted ID. Keep implicit `Key(String)` and explicit
`Key(int)`. Neither one-argument call emits an edge because two candidates accept one argument. Add `public Key() {
this(0); }` to the same record. Only `new Key()` links to `Key()`. A path declaring a canonical name twice still
counts as declaring it, and blocks every lookup of that name; an unrelated missing ID does not suppress a unique
admitted method. Rejected: declared methods only (misses inherited calls); building after the pass from disk (the
stale-input class PR #587 removed). Cost on osh-core: 13.6 s → 15.8 s per full pass.

### D2 The registry holds a second language

A registration holds a Go view and a Java view; arrivals and reads are tracked per language under the existing
lock, and a first view of one language wakes only frozen readers with a parser of that language. Withdrawing one
view keeps the other (a vanished `go.mod` keeps the Java view); `close` removes both and bars late installs.
`passPeers` reads one snapshot for both, a Java-only path included; a `.java` watch parse reads afresh. The re-link
guard keeps the file-hash and parse-failure checks for every path and applies the Go input checks only to a path
with a Go parser, still refusing a missing record there. A frozen path whose peer stops keeps its snapshot until
another accepted pass. Rejected: a second registry (duplicates locking, re-link and stop).

### D3 Proof at the shared occurrence binding (the judge's ruling)

At the shared occurrence binding, external proof is withheld for a local or type-variable shadow or a possible
nearer inherited member, reusing the existing scope checks; the marker stays as written, and a marker is never
upgraded to proof. A static import keeps its binding but proves nothing (its kind is kept beside the import map). A
repeated receiver keeps its type when every declaration proves the same type, compared on proof in `oneType`, and
is withheld if any is unknown, withheld or different. Only a non-withheld `proved` name with no in-tree class
consults the view: a typed receiver, a static call's type, a `new` type. In-tree bindings always win, so a package
split across repositories links only through an import. This applies to every Java call: on the two trial corpora
it removes 7 in-repo overload edges and 46 markers, and adds none.

### D4 A peer type with an unread ancestor serves no method (option B, the judge's ruling)

| Option | What changes | Cost | Forecloses |
| --- | --- | --- | --- |
| A | Peer candidates as in-tree (#329 Q1 B): an outside ancestor contributes nothing | `log.add("x")` on `Log extends ArrayList<String>` with `add(int)` links to `add(int)`; javac calls `ArrayList.add(E)` | nothing |
| **B** | Withhold peer method selection when an ancestor the index cannot read (a library type, `java.lang` ones included, unless the JDK declares no method on it) could supply a competing method. Constructors are never inherited, so they still link. In-tree policy is unchanged | 251 of 690 links on the trial | nothing |

### D5 Calls through a parent class from another repository: #838

Adopter seam: no setting, no ID change, no reseed. Doing nothing: Java callers gain edges at their next full pass
once both repositories are indexed under one authority.

## Sibling shapes (task 1 proves each with exact edge sets, fixtures compiled with javac 21)

| Shape | Outcome |
| --- | --- |
| B before A; B after A (swept; frozen, Java-only and mixed) | links |
| B removed (its source stops) | no link at A's next pass; a frozen A keeps its snapshot |
| Same canonical name in B and C; twice in B beside C once | none; none |
| Same simple name, different package in B and C | the imported one |
| Overloads by arity, varargs; two same-arity overloads | one link; none |
| Record with implicit `Key(String)`, explicit `Key(int)` and `Key()`: `new Key("abc")`, `new Key(3)` / `new Key()` | none / `Key()` |
| B's type extends a library collection | no method link; constructors link |
| Package split across A and B, bare / imported | none / links |
| A declares the canonical name too | A's own type |
| Wildcard import; static import of a member type; `java.lang` spelling | none |
| Local class, method type variable, or inherited member type named like the import | none |
| Receiver declared in two blocks, same imported type / different types | links / none |
| Implicit default constructor; private method | none |

## Risks / Trade-offs

- Version skew: A links by name to B's last index, not the version A pins (Go's D4; `linked_by` says so).
- Coverage: 439 of the first draft's 1,409 links; #838 holds the largest share of the rest.

## Migration Plan

New edges only; no identity change, no reseed. Rollback is a revert; the next full pass restores the markers.

## Open Questions

- D1, D2 and D5 recommended as written; D3 and D4 B are the judge's ruling. Approving accepts all.
