# Example alert rules tell a stalled source from a slow one — tasks

## 0. Approval

- [ ] 0.1 Owner (or judge) approves `proposal.md`, `design.md` and the spec delta. Hold: OPEN-Q proposal awaits owner approval

## 1. Test (`internal/entitypub`; fails on main, where the file does not exist)

- [ ] 1.1 `alert_rules_test.go` (D2 A): parse `configs/prometheus/rules/ingest-progress.yml` with `gopkg.in/yaml.v3`;
  register `newPubMetrics` and `NewSeedMetrics` (`metrics.go:77`, `seedmetrics.go:34`) on a real
  `metric.MetricsRegistry`, gather, and check every metric suffix a rule names is registered. Fence: the stalled
  rule requires a retries increase and excludes a published increase (idle; D3); no rule reads
  `publish_backpressure` as the stall signal; no `absent`; every aggregation keeps `source`; every rule has a
  `severity` label, `summary` and `description`. Each test cites its scenario with `// spec:`.

## 2. Implementation

- [ ] 2.1 `configs/prometheus/rules/ingest-progress.yml`: stalled, slow and losing-data rules per D1 A and D3 A,
  with the header semantics (idle, per source, restarts, backpressure, no seed rule per D4 A).
- [ ] 2.2 `README.md:352`: one line pointing at the rule file from the metrics port row.
- [ ] 2.3 `openspec validate --all --strict`, `task verify`, `scripts/ateam test-spec --base origin/main`.

## 3. Archive

- [ ] 3.1 Archive the change after the approving review record.
