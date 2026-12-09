# Go local fallback honours a covering replace or workspace with no peer registered

Approved-by:
Track: quick (modifies one Requirement in `code-call-graph`; adds no Requirement, no exported surface, no boot or
durability path).

## Why

#641, found by round 7 on PR #587 (judge ruling 7534523549, the owner's confidently-wrong exception). A caller in
module `example.org/one` imports `example.org/one/api`; `api/go.mod` declares the unrelated `example.org/tools`,
and the caller's `go.mod` replaces `example.org/one/api` with `../peer` or an in-repository `./fork`. Go builds
against the replacement, but `api.Run()` and `api.New()` get the nested module's `api/decoy.go` IDs.

The legacy function lookup maps an import to a directory from its path alone (`inRepoImportDir`,
`source/ast/golang/gomod.go:99`). PR #587's fail-closed narrowing (`importUnresolved`, `peers.go:445`) already
refuses that guess when the caller is under a `go.work` or its `go.mod` replaces the import's module, but only while
a peer lookup is registered (`p.peers == nil` returns early). So the wrong ID stands before the first peer seeds,
after the last one stops, and in every single-source deployment, and a call's edge flips as peers come and go.

## What Changes

- `importUnresolved` drops its `p.peers == nil` gate: the narrowing reads the caller's own `go.mod`, `go.work` and
  directories, whatever the registry holds. A function call through a withheld import that is not a package
  directly in the caller's module stays an `external:` marker. Method and constructor resolution already refuse
  nested modules (`methodImportDir`), so for them nothing changes.
- The function-parity test (`function_parity_test.go`, base 8bb2e46's recorded answers) gains one literal,
  named exception for its `NestedModuleIsNotThisModule` tree, whose golden records this wrong answer.

## Capabilities

`code-call-graph`: MODIFIED `Go in-repo cross-package calls resolve to the defining entity` (one sentence, one
scenario).

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Local fallback follows the round-6 narrowing whether or not a peer is registered.** Recommended: one answer
  per caller at every point of the peer lifecycle, and no reading of replace targets, which round 6 chose not to
  decide. The cost: a function call into a nested module under the caller's own module path, from a module that
  replaces it (even the canonical `replace example.org/one/api => ./api`) or under a `go.work`, becomes an
  `external:` marker in single-source deployments too, as it already is while a peer is registered. No checkout on
  this machine has such a layout; the cost is unmeasured on a real corpus. The alternative resolves a local
  replace target without peers: it keeps those edges, but reads replace targets, and the answer then still changes
  when a peer registers.
- **The parity golden stays base's recording, with one named exception.** Recommended: re-recording is impossible
  (the golden is base's answer by construction), and a literal exception keeps every other tree pinned.

## Non-goals

#642 (qualifier bound by last path segment, same resolver); a nested module with another path and no replace
(Go then fetches the import, which no local directory supplies); honouring `GOWORK`; any ID or reseed change.

## Consumers

SemTeams and SemDragon agents through `code_context` and `code_impact`.
