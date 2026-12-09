# Go local fallback honours a covering replace or workspace, and the impact note admits the loss

Approved-by:
Judged-by: codex (gpt-6.2-astra, high) sha256:2fb267035755
Track: design (modifies one Requirement in each of `code-call-graph` and `fusion-gateway`). Revised to the
judge's ruling of 2026-12-08 on PR #649 (No at `sha256:0c905667b114`: decision 2 accepted; decision 1 kept,
with its same-repository loss disclosed).

## Why

#641, found by round 7 on PR #587 (judge ruling 7534523549, the owner's confidently-wrong exception). A caller in
module `example.org/one` imports `example.org/one/api`; `api/go.mod` declares the unrelated `example.org/tools`,
and the caller's `go.mod` replaces `example.org/one/api` with `../peer` or an in-repository `./fork`. Go builds
against the replacement, but `api.Run()` and `api.New()` get the nested module's `api/decoy.go` IDs. PR #587's
fail-closed narrowing refuses that guess only while another repository is registered, so the wrong ID stands in
every single-source deployment, and a call's edge flips as peers come and go.

Withholding it costs a real edge: with the canonical `replace example.org/one/api => ./api`, Go does select the
repository's own `api`, and the call becomes `external:`. Asking who calls `api.Run` then returns no caller with
`complete: true`, and today's note speaks only of cross-repository callers (judge ruling 7536663761).

## What Changes

- The local fallback follows the round-6 narrowing whether or not another repository is registered: a function
  call through a replaced or workspace import whose package is not directly in the caller's own module stays
  `external:`. Method and constructor calls already refuse nested modules, so they do not change.
- The note every Go function and method's dependents carry widens from cross-repository callers to callers in
  another module, the same repository's included. `complete` and `linked_by` keep their meanings.
- The function-parity test keeps base 8bb2e46's recording, with one literal exception for the tree that pins
  #641's wrong answer.

## Capabilities

- `code-call-graph`: MODIFIED `Go in-repo cross-package calls resolve to the defining entity`.
- `fusion-gateway`: MODIFIED `Go function and method dependents disclose cross-repository callers that may be
  missing` (note text; one scenario) and `Go function and method dependents disclose uses as a value` (names the
  joined note's second part, after #644).

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **A call through a replaced or workspace import is resolved the same way whether or not another repository is
  indexed.** The unrelated directory is no longer named as the definition; a call into a nested module of the same
  repository that the caller replaces or reaches through a workspace is left unlinked, as it already is while
  another repository is indexed.
- **The impact note admits that loss.** Every Go function and method's dependents say callers in another module,
  including one in the same repository, may be missing under a workspace or a covering replacement; an empty list
  stays complete, and the note is the warning.
- **The base recording of function answers stays, with one named exception** for the fixture that recorded the
  wrong answer; every other recorded answer stays pinned.

## Non-goals

#642 (qualifier bound by last path segment); a nested module with another path and no replace; resolving which
directory a replace selects; honouring `GOWORK`; per-seed detection of a withheld caller; any ID change or reseed.

## Consumers

SemTeams and SemDragon agents through `code_context` and `code_impact`.
