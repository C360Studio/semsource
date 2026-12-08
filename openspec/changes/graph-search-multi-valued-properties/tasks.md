# graph_search shows every value of a multi-valued fact — tasks

## 0. Approval

- [ ] 0.1 Hold: OPEN-Q proposal awaits owner approval

## 1. Rendering

- [ ] 1.1 Test first (fails on main): an entity with scope triples `test`, `compile`, a duplicate `compile`, and a
  null renders `compile | test`; a single value renders unchanged; joined values past the cap end in `…` at exactly
  160 bytes. Expected values are literals. Test: `TestMatchPropertiesRenderEveryValue` in
  `processor/mcp-gateway/graph_matches_test.go`.
- [ ] 1.2 `entityProperties` collects every renderable value per predicate, sorts and compacts them, joins with
  ` | `, then truncates; doc comments updated. Existing guards `TestNullResidueNeverMasksARealValue`,
  `TestMatchPropertiesCapsEnforced` and `TestMatchPropertiesExcludeNonAllowlisted` stay green.

## 2. Verify

- [ ] 2.1 `task lint`; `go test -race -count=1 ./processor/mcp-gateway/...`; `go test -race -count=1
  -tags=integration ./processor/mcp-gateway/...`; `ateam test-spec`; `task spec:check`.
- [ ] 2.2 Archive this change after the approving review record.
