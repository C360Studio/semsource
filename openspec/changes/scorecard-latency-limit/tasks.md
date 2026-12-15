# Scorecard: compare.sh fails on a materially slower question — tasks

## 0. Approval

- [ ] 0.1 Hold: OPEN-Q proposal awaits owner approval

## 1. compare.sh

- [ ] 1.1 Judge each later file against the first by sample median: relative limit (1.5 times and 500 ms) and per-tool
  ceiling. Print id, tool, both medians and the limit crossed; exit 3 after the full report.
- [ ] 1.2 `--accept-latency '<id>=<reason>'`: print accepted questions with their reason; refuse an empty reason or an
  id that is not slow (exit 1).
- [ ] 1.3 Print "latency not judged" with the cause: different or unrecorded machine, different arm, a question
  absent from a file, fewer than three samples.
- [ ] 1.4 Refuse an inventory result by name (exit 1).

## 2. Tests and docs

- [ ] 2.1 `test-matcher.sh` section 15, on committed results: beta.17 to beta.18 relationship exits 3 naming exactly
  R01 and R02; dogfood exits 0. On edited copies: each limit at and just under its boundary, one slow first sample,
  acceptance and its refusals, each not-judged cause, the inventory refusal.
- [ ] 2.2 README: the limits, acceptance, what is not judged, exit codes.
- [ ] 2.3 `scripts/scorecard/test-matcher.sh`, `task lint` and `task ui:image:release:test` pass.

## 3. Close

- [ ] 3.1 Archive this change after the approving review record.
