## 0. Approval

- [x] 0.1 Owner (or judge) approves `proposal.md` and `design.md`.

## 1. Two-version enumeration (D1)

- [x] 1.1 Test first: a fake `graph.query.prefix` requester in `processor/supersession` that records each request and
  serves two versions of project `p` plus 1,000 unrelated entities. Premise: `serveDiff` lists `c.config.Prefix`
  (`versiondiff_serve.go:80`). Check: `go test -run TestServeDiff_ScopedEnumeration ./processor/supersession/` —
  exactly two requests with patterns `*.*.p-v1.*.*.*` and `*.*.p-v2.*.*.*` (literal), no `prefix`, counts match a
  hand-built fixture; prefix `acme.semsource` gives `acme.semsource.p-v1.*.*.*`; a prefix fixing another system
  sends no request; `v1.0` vs `v1-0` sends one request and no duplicate ID; `max_entities` 3 over 2+2 entities
  returns 3 and the `max_entities` note; an unknown project sends two requests and no exact read.
- [x] 1.2 Implement: a pattern builder from `(prefix, project, version)`, a pattern mode in `queryPrefixAll` checking
  each returned ID with `MatchEntityIDPattern`, distinct patterns listed once under one shared budget. Check: 1.1
  passes; existing `processor/supersession` tests and `TestIntegration_VersionDiff`
  (`internal/governance/version_diff_integration_test.go:38`) pass under `-tags=integration`.

## 2. Versions to try on a miss (D2)

- [x] 2.1 Test first: `cmd/semsource` collects pairs from a component snapshot with two ast-source instances
  (`{a, v2}`, `{a, v1}`, one path with no version, a duplicate, one disabled) — expected `a: [v1 v2]`; in
  `processor/supersession`, the three note cases of the spec delta with literal expected notes, and a retained
  project absent from the list still diffs. Check: `go test ./cmd/semsource/ ./processor/supersession/`.
- [x] 2.2 Implement: collect the pairs beside `sourceScopeSystems`, pass them through `componentWiring` to
  `supersession.Register`, extend the miss note, and update the `code_changes` description
  (`processor/mcp-gateway/component.go:108`). Check: 2.1 passes; `task lint`; `go test ./...`; `task spec:check`.

## 3. Close

- [ ] 3.1 ROADMAP beta.13 bullet; archive this change after the approving review record.

## 4. Review round 1 (REQUEST CHANGES at `f2887f6`, https://github.com/C360Studio/semsource/pull/547#issuecomment-7419892859)

- [x] 4.1 Finding 1: list and derive by the system ast-source stores. Premise: `NewScopedCodeEntity` slugs the scoped
  system again (`source/ast/entities.go:125`), which is not idempotent at the length cap. Fix: `storedSystem` in
  `versiondiff_scope.go`, used by `versionPattern`, `otherSideID` and `absenceProvable`. Check: `TestScopedDiff`
  cases at the cap (72 `a` + `-service`, IDs from `ast.NewCodeEntity`): full listing and recovery of an omitted
  counterpart both report one change; overlay mutants reverting either site are detected.
- [x] 4.2 Finding 2: a non-empty configured prefix must pass SemEngine's literal-prefix validator before it is
  intersected. Check: `TestVersionPattern` (wildcard system and taxonomy, seven segments, an invalid character: error;
  trailing dot: valid; another valid system: no listing) and `TestScopedDiffRefusesANonLiteralPrefix` (no request).
- [x] 4.3 Finding 3: each page asks for no more than the budget left (`PrefixQueryRequest.Limit`). Check:
  `TestListVersionsSharesOneBudget` against a limit-honouring responder: limits 3 then 1 for a budget of three.
- [x] 4.4 Finding 4: a missing-version answer keeps its configuration guidance, and names each version whose listing
  the budget cut short or never started. Check: `TestScopedDiff`, both request orders of `v9` against a truncated
  `v2`, and the earlier skipped-side case.
- [x] 4.5 Finding 5: the boot versions are runtime state the factory sets, not a config field. Check:
  `TestConfiguredVersionsComeOnlyFromTheBootSnapshot` (raw `configured_versions` ignored by the factory without a
  snapshot and by `NewComponent`; the schema omits it; the snapshot still reaches the component).
- [x] 4.6 Non-blocking: the ROADMAP bullet bounds the latency claim to the empty-listing case.

## 5. Review round 2 (REQUEST CHANGES at `49dbe85`, https://github.com/C360Studio/semsource/pull/547#issuecomment-7420368124)

- [x] 5.1 A valid literal prefix near the ID cap must not become a refused pattern. Premise: `versionPattern` appended
  one byte and a dot per open position after validating the prefix, so a 256-byte five-segment prefix sent a
  258-byte pattern that SemEngine refuses (HTTP 400 where base answered 200). Fix: a pattern longer than
  `semtypes.MaxEntityIDBytes` (its length is the shortest ID it can match) is an empty intersection; malformed
  literals still error. Check: `TestScopedDiff` against a responder that validates patterns as graph-ingest does:
  five segments of 254 bytes listed (256-byte pattern), 255 and 256 bytes empty with the normal hint; four segments of
  252 listed (`.*.*`), 253 empty; overlay mutants dropping the check or moving it by one byte are detected.
