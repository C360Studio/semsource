# A version diff confirms each added and removed entry by exact ID

Approved-by:
Track: quick (modifies one Requirement in `version-change-detection`; adds no Requirement, no exported surface, no boot
or durability path).

## Why

#494. `code_changes`, `graph.query.versionDiff` and `POST /supersession/versionDiff` build the diff from a paged
`graph.query.prefix` listing (`processor/supersession/versiondiff_serve.go:79`, `prefixquery.go:50-108`). That listing
can leave out an entity overwritten while it runs (C360Studio/semengine#821, measured there; still open). A symbol whose
`to` entity is left out is reported `removed`, one whose `from` entity is left out `added`, and every count shifts
(`versiondiff.go:147-158`). Nothing in the answer says so. An exact-ID read is a direct get and did not miss once in
semengine#821's 20,000-read control (row C3); #493 already relies on it for staleness (`lifecycle.go:232`).

## What Changes

- After the listing is diffed, each `added` or `removed` entry's other-side ID is derived from its present entity: the
  same ID with the system segment replaced by `entityid.ScopedSystemSlug(project, otherVersion)`. Code-symbol IDs are
  built that way (`source/ast/entities.go:124-128`, `processor/ast-source/component.go:342`); the instance segment does
  not depend on the version.
- Each derived ID is read with the exact-ID read the lifecycle pass uses (`mutClient.ReadAuthoritative`). An entity
  found there is added to the candidates and the diff is computed once more, so the pair is classified from both
  bodies. Not found confirms the entry.
- An entry stays `added`/`removed` but **unconfirmed** when its ID cannot be derived (the present ID's system segment
  is not `ScopedSystemSlug(project, version)`, or either ID is at the length cap where `entityid.Build` hashes the
  instance), its read fails, or the read budget is spent. The note then says
  `N added/removed entries unconfirmed (entity listing may omit overwritten entities); diff may be incomplete`.
- The interim carries a `// shortcut:` naming semengine#821; it goes when the listing stops omitting keys.

## Capabilities

`version-change-detection`: MODIFIED `Version changeset query` (one paragraph, two scenarios).

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Derive the other side's ID rather than re-list.** Recommended: derive and read by exact ID. A second listing can
  omit the same key again, so it can only lower the rate, never confirm. Deriving trusts how code IDs are built today;
  where the present ID does not match that shape the entry is reported unconfirmed, never silently trusted.
- **Read budget: at most 2,000 exact reads per request** (the default `max_symbols`), sequential, inside the existing
  30 s request deadline. Recommended. A diff between distant versions with more added/removed entries than that is
  answered with the rest unconfirmed and named in the note, instead of running past the deadline.
- **A failed read does not fail the diff.** Recommended: the entry is unconfirmed and counted in the note, as a body
  storage failure is today (`failed_bodies`). The alternative, an error reply, loses a mostly-correct answer.
- **The note carries the count; the response gains no field.** Recommended: note only, so `code_changes`, NATS and HTTP
  consumers see no shape change. The alternative is an additive `unconfirmed` count, which a client could test without
  parsing the note.
- **A found entity is used even if it lands in a different correspondence key** (same instance, different package).
  It exists and was left out, so it joins the diff; any `added`/`removed` entry that only appears in the second pass
  is counted unconfirmed, since its own other side was not read. Recommended; no second round of reads.

## Non-goals

Fixing the listing (semengine#821, upstream). Confirming `changed`/`unchanged`/`indeterminate` pairs (both sides were
listed). Non-code entities (they carry no `code.artifact.version` and never enter a diff). The rename policy.
