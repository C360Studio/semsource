# code_impact says the index does not link calls across repositories

Approved-by:

Track: design (adds a `fusion-gateway` Requirement and modifies the Go interface note Requirement from #575).
Revised to the judge's ruling of 2026-12-06 on PR #587 (No at `sha256:0f88c2f5822b`: keep D1, replace D2 with an
unconditional sentence, keep D3 as two fixed values).

## Why

#576, found in the beta.13 dogfood trial on the mini (2026-12-05): `code_impact` on semengine's
`(*natsclient.Client).SubscribeForRequests` lists nine callers, all in semengine, with `complete: true`. semsource
is indexed on the same instance and calls it (`processor/code-context/component.go:283`, plus integration tests);
none is listed. Nothing in the reply says so, so `complete: true` reads as "no consumer uses this".

The index never links across repositories: every call, reference, implements, extends and embeds edge is minted
inside the caller's own repository, and a call into another module stays an `external:` marker that matches no
entity. The answer is right for the seed's own repository and silent about every other one.

## What Changes

- Every paged code impact seed's dependents carry a `note` on healthy and incomplete reads alike. A Go interface
  seed's note is #575's sentence, one space, then "This index does not link calls across repositories."; every
  other code seed's note is that sentence alone.
- `complete` keeps its meaning. The docs lens is unchanged. No edge changes.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **The caveat is a `note`, not `complete: false`.** An agent keeps telling "a read failed, retry" from "look in
  the other repository yourself": retrying a healthy read cannot recover a cross-repository call.
- **Every code impact seed carries it, whatever the repository count.** Every `code_impact` answer gains one
  sentence, including on an instance indexing a single repository; the sentence claims nothing about which
  repositories are indexed or whether a caller exists.
- **One `note` string carries both caveats.** A Go interface reads #575's sentence first, then this one; consumers
  already reading `note` need no change, and #575's Requirement now says its sentence comes first rather than
  being the whole value.

## Non-goals

- Linking callers across repositories by import path and symbol (#581).
- Naming the other repositories, or a per-seed check of whether another repository could call it.
- The `code_impact` description text (it sits near its budget; the note travels with each answer).
- The docs lens: its impact walks no predicates, so it has no dependents to disclose.

## Consumers

SemTeams and SemDragon agents through `code_impact`; #544 DoD 3 re-checks this call on the mini.
