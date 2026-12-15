# Scorecard: compare.sh fails on a materially slower question — tasks

## 0. Approval

- [x] 0.1 Proposal approved by the owner

## 1. Scripts

- [x] 1.1 `compare.sh`: judge each later file against the first by sample median, failing only at 1.5 times and 500 ms
  slower together. Print id, tool and both medians; exit 3 after the full report.
- [x] 1.2 `--accept-latency '<id>=<reason>'` (`<id>/<way>` for the inventory): print accepted rows with their reason;
  refuse an empty reason or a row that is not slow (exit 1).
- [x] 1.3 Print "latency not judged" with the cause: different or unrecorded machine, different arm, a row absent from
  a file, fewer than three samples.
- [x] 1.4 `inventory.sh`: time three passes per question per way into `latency_samples`; grading, outputs, bytes, calls
  and `latency_ms` stay the first pass's. A failed repeat leaves that way short of three samples and so not judged.
- [x] 1.5 `compare.sh` reads inventory results: found, wrong assertions and bytes per way, then 1.1 to 1.3 on matching
  ways. Refuse an inventory beside a band result, or two different sets (exit 1).

## 2. Tests and docs

- [x] 2.1 `test-matcher.sh` section 15, on committed results: beta.17 to beta.18 relationship exits 3 naming exactly
  R01 and R02; dogfood exits 0. On edited copies: each threshold at and just under its boundary, one slow first
  sample, acceptance and its refusals, each not-judged cause.
- [x] 2.2 Inventory tests: three-sample rows are judged per way, and older single-sample rows report latency not
  judged; a repeat changes neither grading nor cost; a failed repeat is not judged; the refusals in 1.5.
- [x] 2.3 README: the limit, comparing with an earlier release for drift, acceptance, what is not judged, inventory
  repeats, exit codes.
- [x] 2.4 `scripts/scorecard/test-matcher.sh`, `task lint` and `task ui:image:release:test` pass.

## R1. Review round 1 (REQUEST CHANGES at ff79072)

- [x] R1.1 Match inventory sets by the workload recorded (label, pins, questions, keys, commands and calls), not by set
  file name; tested with one set under two names and with other sets under one name.
- [x] R1.2 List both ways of an unscorable question as not judged, also when it failed in both files.
- [x] R1.3 Refuse a blank acceptance id even when the reason holds an equals sign, and check unused ids by count.

## 3. Close

- [ ] 3.1 Archive this change after the approving review record.
