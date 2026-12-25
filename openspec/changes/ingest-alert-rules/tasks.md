# Example alert rules tell a stalled source from a slow one — tasks

## 0. Approval

- [ ] 0.1 Owner (or judge) approves `proposal.md`, `design.md` and the spec delta. Hold: OPEN-Q proposal awaits owner approval

## 1. Test (`internal/entitypub`; fails on main, where the file does not exist)

- [x] 1.1 `alert_rules_test.go` (D2 A): parse `configs/prometheus/rules/ingest-progress.yml` with `gopkg.in/yaml.v3`;
  gather `newPubMetrics` (`metrics.go:77`) on a real `metric.MetricsRegistry` and check the four expected
  registered counters (published, failed, dropped, retries) are the only metrics rules name. Check each rule
  directly: source extraction before `increase`, matching `on(source, job, instance)`; stalled = positive retry
  increase AND `== 0` published increase (D3 A); slow = both increases positive; loss = failed OR dropped, each
  firing alone (covers the terminal-first-attempt case, `publisher.go:524-530`). Keep YAML, `severity`, `summary`,
  `description` and no-`absent` checks. Each test cites its scenario with `// spec:`.

## 2. Implementation

- [x] 2.1 `configs/prometheus/rules/ingest-progress.yml`: stalled, slow and losing-data rules per D1 A and D3 A,
  with the header semantics (idle, per source, restarts, backpressure, no seed rule per D4 A).
- [x] 2.2 `README.md` (after the port table, metrics port row at :352): one line pointing at the rule file.
- [x] 2.3 `openspec validate --all --strict`, `task verify`, `scripts/ateam test-spec --base origin/main`.

## 3. Review round 1 (PR #866 comment 8072949906)

- [x] 3.1 Sub-query step `[10m:15s]` in all six operands of `configs/prometheus/rules/ingest-progress.yml`, header
  section 3 on the step versus scrape interval, expectation in `alert_rules_test.go` `perSource`; promtool 3.5.0
  fixtures (failed, dropped, running-then-restart) fire at 15s and miss at 1m.
- [x] 3.2 Non-blocking: slow, stalled and loss annotations describe observed counters and point at concurrent loss.

## 4. Archive

- [ ] 4.1 Archive the change after the approving review record.
