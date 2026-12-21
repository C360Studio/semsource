# A bare Java parent imported as a nested member type links to it

Approved-by:
Judged-by: codex (gpt-6.3-astra, medium) sha256:49789ae3ccb8

Track: quick (one capability, `code-reference-resolution`; one Requirement's text changes and one scenario is added;
no Requirement added, no exported surface, boot path or gate file). Implements #826.

## Why

`import lib.Events.Listener;` then `interface Subscriber extends Listener` stores no link: the import is probed only
as a file, `lib/Events/Listener.java`, which does not exist, so `Listener` becomes an `external:` marker naming an
in-tree type. "What depends on `Listener`?" misses the subtype, and a call through it misses the parent's methods.
osh-core `235c0ea` has four such clauses.

## What Changes

- A bare name that a single-type import, or a static import, binds to a nested type of an in-tree file binds through
  #825's one first-segment binding (`dottedOuter`), as `Listener` would in `Listener.X`: proved at the occurrence or no
  edge. Its file-level import step resolves the imported name as the file of the full name, else the longest prefix
  naming an in-tree file's top-level type, then the rest by the existing strict member walk (`memberTypePath`).
  No new index or discovery. `resolveClass` is shared, so the name also types receivers, fields, locals and
  constructions. `typeRefID` is untouched; no new IDs.

Trial on osh-core `235c0ea` vs `55384b9`, links to entities (task 3.1 reruns and inspects every change):

| | before | lost | gained | retargeted | after |
|---|---|---|---|---|---|
| calls | 23,515 | 0 | 54 | 0 | 23,569 |
| extends / implements | 1,517 / 613 | 0 / 0 | 3 / 1 | 0 | 1,520 / 614 |

Gains: constructions of imported builders (`SMLHelper`, `SWEHelper`), calls through such receivers, inherited `build()`
through the four new parents. 52 markers naming in-tree nested types go; 5 enum constants' `references` reach their
enum; 20 signature edges to no entity appear (`typeRefID`'s inert output, accepted on #825). Parse 12.8 s / 13.4 s.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **The imported name is proved at the occurrence (recommended).** It binds only where no member type of an enclosing
  type, unread ancestor, type variable or local type could be nearer, as #825 binds `Listener` in `Listener.X`; inside
  `Screen extends lib.Framework` it gives no link. Other bare names' lenient lookup would link it, wrongly if
  `Framework` declares its own `Listener`.
- **An in-tree outer whose member is unproved gives no edge and no marker (recommended)**, as #825 decided for
  `JdkMap.Entry`: the marker would name an in-repo type as third-party. An import leaving the tree keeps its marker.
- **#828 is partly covered, necessarily.** Override comparison (`paramType`) reads `resolveClass`, so #828's
  member-import case (`import lib.Events.Event` against `Events.Event`) now matches; `lib.Bus.Event` stays #828's.

## Non-goals

- On-demand imports (`import lib.Events.*;`), other bare names, and full names through a nested type
  (`p.Outer.Inner`, which keep their marker) behave as today.

## Risk

A wrong binding would give a wrong edge; it binds only where #825's rule proves it, and in compiling code the prefix
probe matches at most one file (javac rejects a package clashing with a type).

## Consumers

SemTeams and SemDragon agents through `code_context` and `code_impact`.
