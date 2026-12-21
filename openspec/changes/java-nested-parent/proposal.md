# A Java parent written as `Outer.Inner` links to the nested type

Approved-by:
Judged-by: codex (gpt-6.3-astra, medium) sha256:2ccfed406191

Track: quick (one capability, `code-reference-resolution`; one Requirement's text and scenarios change, none added; no
exported surface, boot path or gate file). Implements #825.

## Why

`class ArrayParser extends DataBlockProcessor.ArrayProcessor` stores no link: a dotted parent name is read only as a
package name, so `Outer.Inner` becomes an `external:` marker. "What depends on `ArrayProcessor`?" misses every such
subclass, and a call through one misses the parent's methods. osh-core `235c0ea` has six such clauses.

## What Changes

- For dotted names, bind the first type at the written occurrence. Stop with no entity edge if a nearer binding cannot
  be excluded, including an unread ancestor that could supply that name or a shadowing type variable. Never retry an
  uncertain type as a package. Retain exact package lookup for full names. Walk subsequent members with the existing
  strict lookup (#813). Keep proven direct and same-type links. Leave bare-parent behavior unchanged.
- The resolver is shared, so a variable, field or `new` written `Outer.Inner` now types a call, and a class with such a
  parent reaches its methods. Signature types (`typeRefID`) and #824's override comparison are untouched; no new IDs.

Trial on osh-core `235c0ea` vs `80637c4`, links to entities, under the earlier unconditional rule (3.1 reruns it):

| | before | lost | gained | after |
|---|---|---|---|---|
| calls | 23,113 | 0 | 419 | 23,532 |
| extends / implements | 1,511 / 613 | 0 / 0 | 6 / 0 | 1,517 / 613 |

The six are the issue's clauses. Of the 419 calls, 397 are `new Outer.Inner(...)`, checked against the caller's text
and the outer's file; 22 were each read in the source. No link changes target; 39 wrong `external:` call markers go.
Parse 12.3 s both. Separately, 24 signature edges to IDs of no entity appear: `typeRefID`'s inert output, accepted.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **The first segment binds only where it is proved at the occurrence (the judge's rule).** `Options.Builder` inside
  a subclass of an unread `lib.Framework` gives no link, since `Framework` could supply `Options`; nor does `T.Inner`
  where a type variable `T` shadows a class. Uncertain is never retried as a package.
- **An inherited member type counts, by the strict lookup (recommended).** `Sub.Inner`, where `Inner` is declared on
  `Sub`'s superclass, links to it. One match at a distance links even beside an ancestor the index cannot read, since
  javac rejects the name if that one declares it too. A match only past such an ancestor gives no link; the lenient
  lookup bare names use would link it, a case not seen on osh-core.
- **An outer type outside the tree keeps today's marker (recommended).** `Map.Entry` stays `external:Map.Entry`.
  An in-tree outer whose member is inherited unproved from outside (`JdkMap.Entry`) gives no edge and no marker.

## Non-goals

- A bare parent imported as a nested member type (#826) and a nested parameter type written two ways (#828).
- Field, return and parameter types written `Outer.Inner` (`typeRefID`), and static calls `Outer.Inner.m()`.
- A full name through a nested type (`p.Outer.Inner`) keeps its `external:` marker, as today; none on osh-core.

## Risk

A wrong first segment would give a wrong edge; it binds only where no nearer binding remains possible.

## Consumers

SemTeams and SemDragon agents through `code_context` and `code_impact`.
