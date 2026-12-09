# A Go function call's qualifier binds by the declared package name, not the last path segment

Approved-by:
Track: quick (modifies one `code-call-graph` Requirement; no new Requirement, export, boot or durability change).

## Why

#642, found by round 7 on PR #587 (judge ruling 7534523549, a follow-up under the owner's confidently-wrong rule).
`fileImports` keys each unaliased import by the last segment of its path, so the legacy function lookup
(`callNameToEntityID`) resolves `sdk.Run` through whichever import's path ends in `sdk`. A compiling caller in
`example.org/app` imports `example.org/driver/v2`, which declares `package sdk`, and its own `example.org/app/sdk`,
which declares `package localname`. Go binds `sdk` to the driver. On main at `9ac52a0` the parser still sends
`sdk.Run()` and `sdk.New()` to `sdk-decoy-go-Run` and `sdk-decoy-go-New`. It does so with no replace, under a
replace covering the driver, and under a `go.work`; round 7 saw the same with a peer withholding the driver.

The same key gives blank and dot imports a qualifier they don't bind: base `8bb2e46`'s function-parity recording
sends `actual.F()` into a blank-imported `actual/` (its test comment names #562, which is about something else).

## What Changes

- The legacy lookup keeps base's pick: the file's last import keyed by the qualifier. It refuses that pick when the
  import provably doesn't bind the qualifier:
  - a blank or dot import;
  - an unaliased import whose declared name is known to be another (the admitted in-repository directory's agreed
    package clause, or the name a peer serves);
  - an import other than the one that an alias or a known declared name binds the qualifier to (`uniqueBinding`'s
    count, which methods and constructors already use).
- A refused call keeps its spelled form (`sdk.Run`), base's form for a qualifier no import keys: no edge, no marker.
- The function-parity test excepts 11 recorded base answers across 7 trees by literal, as removals only; the
  prototype adds no target base didn't emit.

## Capabilities

- `code-call-graph`: MODIFIED `Unresolved Go selector calls never produce a wrong edge` (the requirement text, its
  function-kind scenario, and a new scenario for #642's fixture).

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **A refused call is left unlinked, not redirected (recommended).** `sdk.Run()` loses its wrong edge but doesn't
  gain one to the driver, and `actual.F()` doesn't gain one to `v2/`. The other option sends the call to the import
  the qualifier does bind. A prototype of it added seven targets base never emitted, including a `//go:build
  ignore` generator's `F` and an ignored file's `F`, in parity trees built to forbid them. Recovering those edges
  stays a follow-up.
- **Blank and dot imports are refused too (recommended).** It is the same key, and five of the seven trees remove
  only answers reached that way. The other option refuses only the declared-name case and leaves those wrong answers
  pinned.
- **The base recording stays, with 11 named removals.** Every other recorded answer stays pinned, and an added
  target still fails the test.

## Non-goals

Redirecting a refused call; type references' `external:` marker text (`typeNameToEntityID`; markers are inert, and
types already bind through `resolveQualifier`); `packageFuncs` reading build-ignored files; method and constructor
binding, which already use declared names; any ID change or reseed.

## Consumers

SemTeams and SemDragon agents through `code_context` and `code_impact`: a wrong `calls` edge becomes no edge.
