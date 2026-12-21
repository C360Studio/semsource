# A Java parent written as `Outer.Inner` links to the nested type

Approved-by:

Track: quick (one capability, `code-reference-resolution`; one Requirement's text and scenarios change, none added; no
exported surface, boot path or gate file). Implements #825.

## Why

`class ArrayParser extends DataBlockProcessor.ArrayProcessor` stores no link: a dotted parent name is read only as a
package name, so `Outer.Inner` becomes an `external:` marker. "What depends on `ArrayProcessor`?" misses every such
subclass, and a call through one misses the parent's methods. osh-core `235c0ea` has six such clauses.

## What Changes

- A dotted name in a type position binds as Java binds it (JLS 6.5.2): when its first segment resolves as a type, by
  the same lookup a bare parent already uses, each later segment is a member type of the one before, declared or
  inherited, found with the existing strict member-type lookup (#813). A segment it cannot prove (two declarations at
  one distance, an unread ancestor before a match, no such member) gives no edge. Only when the first segment is no
  type does the name stay a full package name, as today.
- This is the shared resolver, so a variable or `new` written `Outer.Inner` now types a call too, and a class with such
  a parent walks into it for inherited methods. A field or signature type written `Outer.Inner` (`typeRefID`) and the
  override comparison (`paramType`, #824) are not touched.
- No ID changes. A store gains the links when its sources are next parsed.

Trial on osh-core `235c0ea`: pending, posted on the pull request before the proposal handoff.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **The first segment is a type whenever it resolves as one (recommended; Java's rule).** `Outer.Inner` links to the
  member of the `Outer` in scope, never to a same-named top-level `Inner` or a package `Outer`.
- **An inherited member type counts, proved by the strict lookup (recommended).** `Sub.Inner`, where `Inner` is
  declared on `Sub`'s superclass, links to it; an unread ancestor before the match gives no link.
- **An outer type outside the tree keeps today's marker (recommended).** `Map.Entry` stays `external:Map.Entry`;
  rewriting markers to full names is not needed for #825.

## Non-goals

- A bare parent imported as a nested member type (#826) and a nested parameter type written two ways (#828).
- Field, return and parameter types written `Outer.Inner` (`typeRefID`), and static calls `Outer.Inner.m()`.

## Risk

A wrong first-segment binding would give a wrong edge. Mitigation: the first segment uses the lookup bare parents
already use, and every later segment uses the strict member-type lookup, which gives no edge on doubt.

## Consumers

SemTeams and SemDragon agents through `code_context` and `code_impact`.
