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
  `system`. It keeps the start and ends in a hash of the full instance. So one symbol can have two different instances
  in two versions.
- A trailing hash does not prove an ID was shortened. `SanitizeSegment` (`entityid.go:331`) ends a name it had to alter
  in a hash of that name alone, so `A.__init__` and `B.__init__` in one Python file both end in `init__-759f8df0`, and
  `_get` on two Go types ends in the same hash twice (run as a scratch test).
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
removed and one added, as today. In Go, 125 of 7,746 methods have no link to their type and 701 link to a type in another file.

Shortening, on the OSH pair with a realistic org and project name. The true pairs come from a second parse under names
so short that nothing is cut. The version labels are set by the test, so one pair of releases covers three cases:

| Version labels | Cut in both | Cut in one | Wrong if text is compared | Wrong with D2 |
| --- | --- | --- | --- | --- |
| `v2.0.3`, `v2.0.7` (same length) | 98 | 0 | 0 | 0 |
| `v1.9.0`, `v1.10.0` (1 byte apart) | 98 | 12 | 110 | 0 |
| `main`, `v2.0.7-rc.1` (7 bytes apart), both directions | 78 | 117 | 195 | 0 |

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
- **A (recommended): compare every instance at the room the longest system segment in the comparison leaves.** An
  instance that fits there is compared as its whole text, so two that fit are never matched by a hash. One that does not
  fit is cut to that room exactly as `Build` cuts it: a whole one from its text, and one already cut from the start it
  kept and the hash it ends in. One helper in `entityid` shares the cutting code with `Build`.
  An instance is taken as already cut only when it does not fit and ends in a hash that its name does not explain.
- B: compare the text as stored. Every symbol in the table's fourth column would show as removed and added.
- C: compare only the hash at the end. It merges the two `__init__` methods again.

**D3. A Java or C++ method whose parameter types change.**
- **A (recommended): removed plus added.** The same rule as a rename.
- B: pair what is left over when one removed and one added share path, scope and name. Keeps today's single "changed"
  entry, but needs a second matching pass and the scope's name, and has to guess among overloads.
  The OSH pair has no such case.

**D4. Confirming a missing symbol.**
- **A (recommended): a miss confirms only when the exact other ID is determined and fits.** The instance must be
  certainly whole (no hash at its end, or the one its name explains), and the ID with the other version's system must
  be within 256 bytes. If shortening or ambiguity prevents that, the entry is counted unconfirmed. `absenceProvable`
  needs no language branch. The prefix, read budget, failed-read and listing rules stay.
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
- A whole instance can end in a hash its name does not explain, such as the setter of a Python property `_x`. This
  matters only when it fits in its own version but not at the longer version's room. It is then read as already cut: it
  can show as removed and added, and two such setters could match only if the version labels differ in length by more
  than the text between the class name and the hash. A missing one is reported unconfirmed.

## Migration Plan

None: the answer is computed on request. Links the on-request pass wrote earlier are not removed.

## Open Questions

None beyond the decisions above.
