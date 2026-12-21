# A Java nested type written by its full name binds to the in-tree type

Approved-by:
Judged-by: codex (gpt-6.3-astra, medium) sha256:4f4fb637940f

Track: quick (one capability, `code-reference-resolution`; one Requirement's text changes and one scenario is added;
no Requirement added, no exported surface, boot path or gate file). Implements #828.

## Why

`Bus` declares `class Event` and `put(Event)`; `Stream extends Bus` overrides it as `put(lib.Bus.Event)`. Both name
`lib/Bus$Event` (javap), but only the short spelling binds in-tree: the full name probes `lib/Bus/Event.java`, finds
no file, and is taken as an outside type named `lib.Bus.Event`. The two compare as distinct, both declarations stay
candidates, and `Stream.forward`'s call to `put(e)` gets no link (main before #813 linked it). The same full name as a
parent, receiver or field type gives an `external:lib.Bus.Event` marker naming an in-repo type.

## What Changes

- In the shared occurrence resolver (`dottedBinding`), a dotted name whose first segment binds no type in scope (no
  member, type variable, local type, unread ancestor, file type, import or package file of that name) is a full name
  (JLS 6.5.5.2). After its exact file probe fails, its longest prefix of at least two segments naming an in-tree file's
  top-level type binds, and the rest walks by the existing strict member walk (`memberTypePath`, reused through
  `importedType`, which #826 added). A matched prefix whose member is unproved is withheld: no edge, no marker.
- Signature comparison (`paramType`) is unchanged: it reads the same binding, so `lib.Bus.Event` and `Event` written
  inside `Bus` prove one `classKey`. No other lookup is added. `typeRefID` and IDs are untouched.

Trial on osh-core `235c0ea` against `6f04c0b`, every entity and edge: byte-identical (114,168 lines), parse 12.9 s /
12.8 s. osh-core writes no in-tree nested type by its full name outside imports, so nothing there changes.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **The full name binds in every position (recommended).** `dottedBinding` is shared, so `extends lib.Bus.Event`, a
  receiver and a construction typed that way link too, and their wrong `external:` marker goes. Limiting it to
  signatures would need a second lookup, which the #832 ruling forbids.
- **Only a lower-case first segment that binds no type is read as a package (recommended)**, as today's proof of an
  outside full name already requires, and the prefix must have a package (two segments or more), so a default-package
  file never answers for a type a wildcard import supplies. A package spelled with a capital keeps today's behaviour.

## Non-goals

- Full names whose outer is outside the tree (they keep their marker and proof); on-demand imports; overload selection.

## Risk

A wrong binding would give a wrong edge. It binds only after the occurrence rule finds no type of the first segment's
name, and in compiling code the prefix probe matches one file (javac rejects a package clashing with a type).

## Consumers

SemTeams and SemDragon agents through `code_context` and `code_impact`.
