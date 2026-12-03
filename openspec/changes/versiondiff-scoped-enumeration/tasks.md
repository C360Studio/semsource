## 0. Approval

- [ ] 0.1 Owner (or judge) approves `proposal.md` and `design.md`. Hold: OPEN-Q proposal awaits owner approval

## 1. Two-version enumeration (D1)

- [ ] 1.1 Test first: a fake `graph.query.prefix` requester in `processor/supersession` that records each request and
  serves two versions of project `p` plus 1,000 unrelated entities. Premise: `serveDiff` lists `c.config.Prefix`
  (`versiondiff_serve.go:80`). Check: `go test -run TestServeDiff_ScopedEnumeration ./processor/supersession/` —
  exactly two requests with patterns `*.*.p-v1.*.*.*` and `*.*.p-v2.*.*.*` (literal), no `prefix`, counts match a
  hand-built fixture; prefix `acme.semsource` gives `acme.semsource.p-v1.*.*.*`; a prefix fixing another system
  sends no request; `v1.0` vs `v1-0` sends one request and no duplicate ID; `max_entities` 3 over 2+2 entities
  returns 3 and the `max_entities` note; an unknown project sends two requests and no exact read.
- [ ] 1.2 Implement: a pattern builder from `(prefix, project, version)`, a pattern mode in `queryPrefixAll` checking
  each returned ID with `MatchEntityIDPattern`, distinct patterns listed once under one shared budget. Check: 1.1
  passes; existing `processor/supersession` tests and `TestIntegration_VersionDiff`
  (`internal/governance/version_diff_integration_test.go:38`) pass under `-tags=integration`.

## 2. Versions to try on a miss (D2)

- [ ] 2.1 Test first: `cmd/semsource` collects pairs from a component snapshot with two ast-source instances
  (`{a, v2}`, `{a, v1}`, one path with no version, a duplicate, one disabled) — expected `a: [v1 v2]`; in
  `processor/supersession`, the three note cases of the spec delta with literal expected notes, and a retained
  project absent from the list still diffs. Check: `go test ./cmd/semsource/ ./processor/supersession/`.
- [ ] 2.2 Implement: collect the pairs beside `sourceScopeSystems`, pass them through `componentWiring` to
  `supersession.Register`, extend the miss note, and update the `code_changes` description
  (`processor/mcp-gateway/component.go:108`). Check: 2.1 passes; `task lint`; `go test ./...`; `task spec:check`.

## 3. Close

- [ ] 3.1 ROADMAP beta.13 bullet; archive this change after the approving review record.
