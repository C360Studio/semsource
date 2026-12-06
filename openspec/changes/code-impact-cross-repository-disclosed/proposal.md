# code_impact says callers in other indexed repositories are not linked

Approved-by:

Track: design (adds a `fusion-gateway` Requirement and modifies the Go interface note Requirement from #575).

## Why

#576, found in the beta.13 dogfood trial on the mini (2026-12-05): `code_impact` on semengine's
`(*natsclient.Client).SubscribeForRequests` lists nine callers, all in semengine, with `complete: true`. semsource
is indexed on the same instance and calls it (`processor/code-context/component.go:283`, plus integration tests);
none is listed. Nothing in the reply says so, so `complete: true` reads as "no consumer uses this".

The index never links across repositories: every call, reference, implements, extends and embeds edge is minted
inside the caller's own repository, and a call into another module stays an `external:` marker that matches no
entity. The answer is right for the seed's own repository and silent about every other one.

## What Changes

- When the code lens serves more than one indexed repository, each paged seed's dependents carry a fixed `note`,
  on healthy and incomplete reads alike: "This list holds dependents in the seed's own repository only: calls and
  references from other indexed repositories are not linked."
- A Go interface seed's `note` keeps #575's sentence first and adds this one after it, separated by a space.
- `complete` keeps its meaning. A single-repository deployment sees no change. No edge changes.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **The caveat is a `note`, not `complete: false`.** An agent keeps telling "a read failed, retry" from "look in
  the other repository yourself", the same split #575 made.
- **It appears only when another repository is indexed.** A deployment indexing one repository sees no new text;
  one indexing two or more sees the sentence on every `code_impact` seed, whichever repository it is in.
- **One `note` string carries both caveats.** A Go interface on a multi-repository instance reads both sentences
  in one field; consumers already reading `note` need no change, and #575's Requirement now says its sentence
  comes first rather than being the whole value.

## Non-goals

- Linking callers across repositories by import path and symbol (#581).
- Naming the other repositories in the note, or a per-seed check of whether any other repository could call it.
- The `code_impact` description text (it sits near its budget; the note travels with each answer).
- The docs lens: its impact walks no predicates, so it has no dependents to disclose.

## Consumers

SemTeams and SemDragon agents through `code_impact`; #544 DoD 3 re-checks this call on the mini.
