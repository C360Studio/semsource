# Scorecard: compare.sh fails on a materially slower question

Approved-by:
Track: quick (instrument-only, `skip_specs: true`: adds no Requirement, touches no capability, exported surface,
boot or durability path, or gate file).

## Why

#734. beta.18 kept relationship at 4/7 while R02 went from 1.2 s to 7.1 s (#730), and no check failed. `compare.sh`
prints a median per band and exits 0, so a release can trade speed for score without anyone deciding to. #731 adds
edges that can slow `code_impact` further.

## What Changes

- `compare.sh` takes the first file as the baseline and judges every later file against it, question by question, on
  the median of `latency_samples`. It prints each slow question with both medians, finishes the report, then exits 3.
- `--accept-latency '<id>=<reason>'` (repeatable) accepts one question; the reason is printed in the report, which is
  what we commit. An empty reason, or an id that is not slow, is refused (exit 1).
- It prints "latency not judged" and why when the machines differ or one is unrecorded, when the arms differ, and for
  each question missing from a file or with fewer than three samples. None of these fails the run.
- `test-matcher.sh` gains a section; `README.md` states the limits.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **A question fails at 1.5 times the baseline median and at least 500 ms slower, both together.** beta.17 to beta.18
  fails on R01 (2633 to 4950 ms) and R02 (1186 to 7057 ms) and on none of the 36 dogfood questions. The limit would
  also have failed beta.16, on D09, D10 and X02 (about 0.2 s to 0.7-1.0 s), and beta.17, on R01 and R02. Recommended.
  Without the 500 ms floor, 50 ms changes on fast questions would fail.
- **A question also fails above a fixed ceiling for its tool, whatever the baseline was:** `code_impact` 3000 ms,
  `doc_context` 2500 ms, `code_context`, `code_search` and `graph_search` 1000 ms. This stops small slowdowns adding
  up. Every Intel-mini run so far is under half its ceiling except `code_impact`. **The effect: until #730 is fixed,
  each regrade fails on R01 and R02 unless someone accepts them by name.** Recommended, since it keeps #730 in view.
  The alternative is no ceiling, where beta.18's 7 s becomes the accepted baseline for beta.19.
- **The inventory is not judged; `compare.sh` refuses an inventory file and says so.** It has one timing per way, and
  beta.17 measured twice on one set gave SemSource 4.7 s settled and 9.8 s before that, so any limit loose enough to
  hold would miss most slowdowns. Recommended. The alternative is to repeat each inventory call three times, which
  lengthens every run.

## Non-goals

Making `code_impact` faster (#730). A latency criterion in the v1 gate. Changes to `run.sh`, `inventory.sh`, the
questions or committed results. Running `test-matcher.sh` in CI, which does not run it today.

## Consumers

Whoever regrades a release, and the owner reading the committed comparison.
