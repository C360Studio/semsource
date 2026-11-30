# A version diff confirms each added and removed entry by exact ID

Approved-by:
Judged-by: codex (gpt-6.2-astra, high) sha256:5890e3904281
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

- **Recovery.** Each `added`/`removed` entry's present ID, with its system segment replaced by
  `entityid.ScopedSystemSlug(project, otherVersion)`, is read with the lifecycle pass's exact read
  (`mutClient.ReadAuthoritative`). A hit is a real entity the listing left out: it joins the candidates and the diff is
  computed once more. This also runs when one version listed no entities at all, before the missing-version note
  (`versiondiff_serve.go:107-113`), so a version whose only entity was left out is recovered.
- **Proof of absence.** A miss proves absence only at the ID read. It confirms the entry only when the correspondence
  key determines the other side's ID: the present entity is a Go symbol other than a method (the Go parser builds
  those IDs from path, name and type alone, `source/ast/golang/parser.go:355-427`; it scopes only methods, `:280-294`),
  and both the present ID and the derived one equal `entityid.Build` of that key without shortening. Every other entry
  stays `added`/`removed` but **unconfirmed**, as do failed reads and entries past the budget; the note then says
  `N added/removed entries unconfirmed (entity listing may omit overwritten entities); diff may be incomplete`.
- The interim carries a `// shortcut:` naming semengine#821; it goes when the listing stops omitting keys.

## Capabilities

`version-change-detection`: MODIFIED `Version changeset query` (one paragraph, four scenarios).

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Absence is proved only where the key fixes the ID** (judge ruling on #510). Recommended. Scopes (receivers,
  classes, Svelte namespaces) and overload suffixes are in IDs but not in the key, so a Go method moved from `A.Get` to
  `B.Get`, or an ID shortened at the cap, would be falsely confirmed by a miss. Today only non-method Go symbols are
  provably fixed; other languages' entries are reported unconfirmed until their parsers are checked the same way.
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
  is counted unconfirmed, and the original entry still needs its own proof of absence. Recommended; no second round.

## Non-goals

Fixing the listing (semengine#821, upstream). Confirming `changed`/`unchanged`/`indeterminate` pairs (both sides were
listed). Non-code entities (they carry no `code.artifact.version` and never enter a diff). The rename policy.
