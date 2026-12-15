# Scorecard: compare.sh fails on a materially slower question

Approved-by: Coby Leuschke (2026-12-15) sha256:9f620796c3ed
Track: quick (instrument-only, `skip_specs: true`: adds no Requirement, touches no capability, exported surface,
boot or durability path, or gate file).

## Why

#734. beta.18 kept relationship at 4/7 while R02 went from 1.2 s to 7.1 s (#730), and no check failed. `compare.sh`
prints a median per band and exits 0, so a release can trade speed for score without anyone deciding to. #731 adds
edges that can slow `code_impact` further.

## What Changes

- `compare.sh` takes the first file as the baseline and judges every later file against it, question by question, on
  the median of `latency_samples`. It prints each slow question with both medians, finishes the report, then exits 3.
- `inventory.sh` runs each question's two ways three times and records three timings per question per way. `compare.sh`
  accepts inventory results and judges each question and way by the same rule.
- `--accept-latency '<id>=<reason>'` (repeatable; `<id>/<way>` for the inventory) accepts one slow row; the reason is
  printed in the report, which is what we commit. An empty reason, or a row that is not slow, is refused (exit 1).
- It prints "latency not judged" and why when the machines differ or one is unrecorded, when the arms differ, and for
  each row missing from a file or with fewer than three samples. None of these fails the run.
- `test-matcher.sh` gains a section; `README.md` states the limit.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **A question fails at 1.5 times the baseline median and at least 500 ms slower, both together.** beta.17 to beta.18
  fails on R01 (2633 to 4950 ms) and R02 (1186 to 7057 ms) and on none of the 36 dogfood questions. Recommended.
  Without the 500 ms floor, 50 ms changes on fast questions would fail.
- **Fail only on the combined relative test. To check cumulative drift, use an earlier comparable release as the first
  file.** There is no fixed ceiling per tool: no service target exists to set one from, and an earlier baseline
  already measures accumulated change. The effect: comparing only neighbouring releases can miss a gradual slowdown,
  and beta.19 compared with beta.18 accepts beta.18's 7 s. Recommended; the README says to compare further back.
- **For inventory, record three timings per question per way, retaining the first call's grading and cost. Compare
  matching ways on the same set and machine with the same median rule. Report older single-sample rows as latency not
  judged.** The effect: inventory runs take about three times as long to measure, and the first judged comparison
  needs two new runs, since every committed inventory has one sample. Three repeats absorb one cold call, not a
  stack that is busy throughout, so inventory runs still need a settled stack. A slow `grep-gopls` row means the
  machine or `gopls` slowed, not SemSource. Recommended.

## Non-goals

Making `code_impact` faster (#730). A latency criterion in the v1 gate. Changes to `run.sh`, the questions, the
grading or committed results; `inventory.sh` changes only to repeat and record timings. A live regrade. Running
`test-matcher.sh` in CI, which does not run it today.

## Consumers

Whoever regrades a release, and the owner reading the committed comparison.
