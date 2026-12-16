# Design: match symbols across versions by entity ID

Drafted by claude (claude-opus-5-5, medium), the implementing run. Lines are at `b91d227`.

## Context

- `corrKey` (`processor/supersession/correspondence.go:51`) is org, project, path, name, type, package.
  `diffCandidates` (`versiondiff.go:114`) keeps one candidate per version for each key (`newestOf`, `:203`), so others
  with the same key are dropped without a count. `desiredEdges` (`edges.go:44`) groups by the same key.
- The change list is sorted by path, package, name and status (`versiondiff.go:182`). Entries that tie come out in map
  order. Today only a function and a method of one name tie; after this change same-named methods do.
- An ID is `{org}.{platform}.{system}.{domain}.{type}.{instance}`. Only `system` holds the version
  (`entityid.CodeSystemSlug`, `entityid/entityid.go:266`). `instance` is path, enclosing scopes and name
  (`ast.BuildScopedInstanceID`, `source/ast/entities.go:188`), plus a parameter-type hash in Java
  (`java/overloads.go:86`) and C++ (`cpp/parser.go:424`), and a setter or deleter suffix in Python.
- `Build` shortens an instance when the ID passes 256 bytes (`entityid.go:71`), at a point that depends on the length of
  `system`. It ends the result in a hash of the full instance. So one symbol can have two different instances in two
  versions, but always the same hash.
- `otherSideID` (`versiondiff_confirm.go:170`) already swaps the system segment to read the other version's entity.
  `absenceProvable` (`:187`) refuses methods and all other languages, because the key does not fix their ID.
- A Go method's link to its type is missing when the type has several declarations, as with build variants, and points
  into the type's own file when that is another one.

Counts from a scratch test that ran the real parsers over two releases each and called `diffCandidates` (not committed).
"By ID" compares the entity IDs without `system`, independently of `corrKey`:

| Corpus | Added / removed / changed / unchanged today | By ID | Trial change |
| --- | --- | --- | --- |
| nats.go 1.52, 1.56 | 506 / 103 / 897 / 2964 | 538 / 103 / 896 / 3247 | same as by ID |
| testcontainers-go 0.40, 0.45 | 141 / 30 / 367 / 1077 | 141 / 28 / 375 / 1126 | 143 / 30 / 373 / 1126 |
| x/tools 0.52, 0.53 | 216 / 32 / 282 / 12649 | 216 / 32 / 285 / 13436 | same as by ID |
| OSH core 2.0.3, 2.0.7 | 172 / 2 / 48 / 25864 | 180 / 2 / 47 / 27847 | same as by ID |

The testcontainers difference is two files whose package name changed. The key keeps the package, so they stay one
removed and one added, as today. Under a realistic org and project name 208 OSH IDs were shortened, and all of them
matched. In Go, 125 of 7,746 methods have no link to their type and 701 link to a type in another file.

## Goals / Non-Goals

Goals: no symbol left out of a diff because another shares its name; every language; existing stores. Non-goals: see
the proposal.

## Decisions

**D1. What tells two same-named symbols apart.**
- **A (recommended): the ID without its system segment, added to the key.** Works for every parser and on stored data.
  The spec's ban on parsing the ID was about `system`, which is folded and cut; the other segments are exact.
- B: the stored link to the enclosing type. Missing for the 125 methods above, which would stay merged; it changes when a
  type moves to another file, which would turn its unchanged methods into removed and added; it does not separate Java
  overloads.
- C: a new stored fact naming the scope. Exact, but a source indexed once would not have it until indexed again.

**D2. Shortened IDs.**
- **A (recommended): compare instances by the hash of their full text**, which a shortened one ends in. One exported
  helper in `entityid`, next to the code that shortens, also says whether the ID was shortened.
- B: compare the text. Versions `v1.9.0` and `v1.10.0` would show every shortened symbol as removed and added.

**D3. A Java or C++ method whose parameter types change.**
- **A (recommended): removed plus added.** The same rule as a rename. Both entries are adjacent in the list.
- B: pair what is left over when one removed and one added share path, scope and name. Keeps today's single "changed"
  entry, but needs a second matching pass and the scope's name, and has to guess among overloads.
  The OSH pair has no such case.

**D4. Confirming a missing symbol.**
- **A (recommended): a miss confirms when neither ID was shortened.** `absenceProvable` becomes one check, and the
  Go-only branch and its helper go.
- B: keep the Go-function rule. Correct but says "unconfirmed" about entries that are confirmed.

**D5. The order of the list.** `from_id`, then `to_id`, break ties. No option: the response is documented as
deterministic, and the cut at `max_symbols` depends on the order.

**Adopter seam.** A caller who never reads this gets the same JSON with more complete counts. One that indexes entries by
name and path alone would overwrite same-named ones; `from_id` and `to_id` are the identity.

**Spec shape.** The requirement *Version changeset query* is over the 500-character limit the spec check puts on a
changed requirement, so the delta splits it in three. Only the matching rule, the order of the list and the confirming
rule change; the other sentences moved or are already stated by a scenario.

## Risks / Trade-offs

- A diff lists more entries, so a large one reaches `max_symbols` sooner. The cut is already reported.
- More one-sided entries mean more exact reads. The existing limit of 2,000 is unchanged.
- An instance can end in eight hex digits without being shortened, for example a file named `+page.svelte`. It still
  matches its other version; a miss on it is reported unconfirmed. Only if the other version's ID is also shortened would
  the pair show as removed and added.

## Migration Plan

None: the answer is computed on request. Links the on-request pass wrote earlier are not removed.

## Open Questions

None beyond the decisions above.
