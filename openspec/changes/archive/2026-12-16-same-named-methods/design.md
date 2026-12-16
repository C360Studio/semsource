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
  `system`. It keeps the start and adds a hash of the full instance, so one symbol can have two instances.
- A trailing hash does not prove an ID was shortened: `SanitizeSegment` (`entityid.go:331`) ends a name it had to alter
  in a hash of that name alone, so `A.__init__` and `B.__init__` in one file both end in `init__-759f8df0`.
- `otherSideID` (`versiondiff_confirm.go:170`) already swaps the system segment to read the other version's entity.
  `absenceProvable` (`:187`) refuses methods and all other languages, because the key does not fix their ID.
- A Go method's link to its type is missing when the type has several declarations, as with build variants.

Scratch tests (not committed) ran the real parsers over two releases each. "By ID" compares the IDs without `system`:

| Corpus | Added / removed / changed / unchanged today | By ID | Trial change |
| --- | --- | --- | --- |
| nats.go 1.52, 1.56 | 506 / 103 / 897 / 2964 | 538 / 103 / 896 / 3247 | same as by ID |
| testcontainers-go 0.40, 0.45 | 141 / 30 / 367 / 1077 | 141 / 28 / 375 / 1126 | 143 / 30 / 373 / 1126 |
| x/tools 0.52, 0.53 | 216 / 32 / 282 / 12649 | 216 / 32 / 285 / 13436 | same as by ID |
| OSH core 2.0.3, 2.0.7 | 172 / 2 / 48 / 25864 | 180 / 2 / 47 / 27847 | same as by ID |

The testcontainers difference is two files whose package name changed. They stay removed and added, as today. In Go, 125
of 7,746 methods have no link to their type and 701 link to a type in another file.

Shortening, on the OSH pair with realistic names and labels set by the test. The true pairs come from a second parse
under names so short that nothing is cut:

| Version labels | Cut in both | Cut in one | Wrong if text is compared | Wrong with D2 |
| --- | --- | --- | --- | --- |
| `v2.0.3`, `v2.0.7` (same length) | 98 | 0 | 0 | 0 |
| `v1.9.0`, `v1.10.0` (1 byte apart) | 98 | 12 | 110 | 0 |
| `main`, a 40-hex pin (36 bytes apart), both directions | 78 | 3,882 | 3,960 | 0 |

Every form an ID can end in, from a probe file per parser, at 121 path lengths with `main` against a 40-hex pin. All 96
were whole in both versions at some lengths and cut in one at others. D2 gave no wrong and no merged pair, never confused
a whole ID with a cut one, and needs none of this list. "Own hash": a whole ID already ends in eight hex digits, because
the sanitizer altered the text before it.

| Parser | What ends the instance | Own hash |
| --- | --- | --- |
| all, and C has only this (`entities.go:188`) | name after path and scopes: `A-get-bf5faa53`, `Pool-init__-759f8df0`; a file is its path alone | if altered |
| Python (`python/parser.go:400`) | name plus `-setter`, `-deleter`, hashed together: `Pool-connection-setter-9aea0b78` | if altered |
| TypeScript (`ts/parser.go:653`) | name plus `-static`, `-get`, `-set`, hashed together: `A-x-get-5b85f69b`; also `#q`, `[Symbol.iterator]`, quoted names | if altered |
| Java (`java/overloads.go:86`) | method or constructor name, then six hex of its parameter types | never |
| C++ (`cpp/parser.go:424`) | function or method name, then six hex of its parameters | never, unless it has no parameter list |
| Svelte (`svelte/parser.go:706`) | component name from the file name: `page-e39dca96`; script members as above | if altered |

No parser makes a package entity. Folders and repositories carry no version. A file's hash is its path's, not its title's,
but the key holds the path, so one version has one such file.

Overlaps, from a second probe: 18 nested or prefix-sharing scopes, 11 names (`$`, `_x`, `deadbeef`) and 8 accessor endings,
at 131 path lengths, each alone in each version and all together in four, in both list orders. Wrong matches: 365 when any
trailing digest is reused (the last digest's D2), 125 without D2's step 3, 0 with D2.

## Decisions

**D1. What tells two same-named symbols apart.**
- **A (recommended): the ID without its system segment, added to the key.** Works for every parser and on stored data.
  The spec's ban on parsing the ID was about `system`, which is folded and cut; the other segments are exact.
- B: the stored link to the enclosing type. Missing for the 125 methods above, which would stay merged; it changes when a
  type moves to another file; it does not separate Java overloads.
- C: a new stored fact naming the scope. Exact, but a source indexed once would not have it until indexed again.

**D2. Shortened IDs.**
- **A (recommended): ask what `Build` would have stored for the symbol under the longer system, and look for that among
  the IDs stored there.** One helper in `entityid`, sharing the cutting code with `Build`, gives the answers:
  1. The full-text cut first: the instance itself if it fits under the longer system, else its text cut now.
  2. The trailing digest is reused, on the kept start cut further, only when it could be a previous length cut (a hyphen
     and eight hex digits) and is not already explained by the complete sanitized title at the end of the instance,
     including when that title sanitizes to the digest alone, as `$` does (`09fc9608`).
  3. The title counts with any ending the parser put after it: `static $` ends in `static-2d1913f2`, the hash of
     `$-static`. The ending is read off the instance and proved by hashing title plus ending, so no suffix is listed.
  4. Two symbols of one version never take one counterpart. All try step 1 before any tries step 2, a counterpart taken
     is closed, and one that two symbols claim in step 2 goes to neither.

  This is enough: a whole ID has one true answer, step 1; a cut ID has one, step 2, since its digest is the hash of the
  full instance; and the title's hash tells the two apart. The link pass, with more than two versions, compares each
  symbol with the ones of longer systems already grouped.
- B: step 2 without step 3. It pairs `static $` of `A.staticHost` with `static $` of `A` (run through the parser).
- C: compare the text as stored. Wrong for the fourth column of the length table.

**D3. A Java or C++ method whose parameter types change.**
- **A (recommended): removed plus added.** The same rule as a rename.
- B: pair a leftover removed and added entry of one name. Keeps today's single "changed" entry, but needs a second pass
  and has to guess among overloads. The OSH pair has no such case.

**D4. Confirming a missing symbol.**
- **A (recommended): a miss confirms only when the exact other ID is determined and fits.** The ID read is the present
  one with the other version's system. It is the exact one when it is within 256 bytes and either the other system is
  not shorter, or the instance does not end in eight hex digits. Otherwise the entry is counted unconfirmed. This uses the
  same test of the ending as D2 and no name. On the probe forms, every ID it called exact was the stored one.
  `absenceProvable` needs no language branch. The prefix, read budget, failed-read and listing rules stay.
- B: keep the Go-function rule. Correct but says "unconfirmed" about entries that are confirmed.

**D5. The order of the list.** `from_id`, then `to_id`, break ties. No option: the cut at `max_symbols` depends on it.
**Adopter seam.** The JSON is the same with more complete counts. A caller that indexes entries by name and path alone
would overwrite same-named ones; `from_id` and `to_id` are the identity.

## Risks / Trade-offs

- More entries reach `max_symbols` and the 2,000-read limit sooner. Both are already reported.
- **What can still match wrongly, unseen:** two different texts with the same 32-bit hash, the limit stored IDs already
  have. A parser that altered names other than by an ending would add a case; none does, and task 1.3c fails if one starts.
- **What is counted unconfirmed:** a missing symbol whose name ends in its own hash (`__init__`) when the other version's
  system is shorter, any ID that does not fit on the other side, and the claimants D2's step 4 refuses.

## Migration Plan and Open Questions

None. The answer is computed on request. Links the on-request pass wrote earlier are not removed.
