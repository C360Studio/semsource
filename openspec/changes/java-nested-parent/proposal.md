# A Java parent written as `Outer.Inner` links to the nested type

Approved-by:

Track: quick (one capability, `code-reference-resolution`; one Requirement's text and scenarios change, none added; no
exported surface, boot path or gate file). Implements #825.

## Why

`class ArrayParser extends DataBlockProcessor.ArrayProcessor` stores no link: a dotted parent name is read only as a
package name, so `Outer.Inner` becomes an `external:` marker. "What depends on `ArrayProcessor`?" misses every such
subclass, and a call through one misses the parent's methods. osh-core `235c0ea` has six such clauses.

## What Changes

- A dotted type name binds as Java binds it (JLS 6.5.2): a first segment that resolves as a type, by the lookup bare
  parents use, is one, and each later segment is a member type of the one before, declared or inherited, found by the
  strict member-type lookup (#813). A segment it cannot prove gives no edge. Otherwise the name is a full name, as today.
- The resolver is shared, so a variable, field or `new` written `Outer.Inner` now types a call, and a class with such a
  parent reaches its methods. Signature types (`typeRefID`) and the override comparison (#824) are not touched. No ID
  changes; a store gains the links when its sources are next parsed.

Trial on osh-core `235c0ea` against `origin/main` `80637c4` (local branch, not in this PR), links to entities:

| | before | lost | gained | after |
|---|---|---|---|---|
| calls | 23,113 | 0 | 419 | 23,532 |
| extends / implements | 1,511 / 613 | 0 / 0 | 6 / 0 | 1,517 / 613 |

The six are the issue's clauses, each to its nested type. Of the 419 calls, 397 are `new Outer.Inner(...)`, each
checked against the caller's text and the outer's file; 22 go through a variable, field or parent written that way,
each read in the source. No link changes target. 39 `external:Outer.Inner.m` call markers go: in-tree types they
misreported. Parse time 12.3 s on both.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **The first segment is a type whenever it resolves as one (recommended; Java's rule).** `Outer.Inner` links to the
  member of the `Outer` in scope, never to a same-named top-level `Inner` or a package `Outer`.
- **An inherited member type counts, by the strict lookup (recommended).** `Sub.Inner`, where `Inner` is declared on
  `Sub`'s superclass, links to it. One match at a distance links even beside an ancestor the index cannot read, since
  javac rejects the name if that one declares it too. A match only past such an ancestor gives no link; the lenient
  lookup bare names use would link it, a case not seen on osh-core.
- **An outer type outside the tree keeps today's marker (recommended).** `Map.Entry` stays `external:Map.Entry`;
  rewriting markers to full names is not needed for #825.

## Non-goals

- A bare parent imported as a nested member type (#826) and a nested parameter type written two ways (#828).
- Field, return and parameter types written `Outer.Inner` (`typeRefID`), and static calls `Outer.Inner.m()`.
- A full name through a nested type (`p.Outer.Inner`) keeps its `external:` marker, as today; none on osh-core.

## Risk

A wrong first segment would give a wrong edge; it uses the lookup bare parents already use.

## Consumers

SemTeams and SemDragon agents through `code_context` and `code_impact`.
