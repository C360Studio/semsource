# Most document passages fit what the default Tier 1 model reads — tasks

## 0. Approval

- [ ] 0.1 Hold: OPEN-Q proposal awaits owner approval

## 1. Measurement (the mini, isolated compose project, high ports)

- [ ] 1.1 Corpus: `git archive` of the branch base minus `scripts/scorecard/`; `test-matcher.sh`,
  `check-discrimination.py` and `check-composition.py` pass on it.
- [ ] 1.2 Baseline: image from the branch base, fresh graph, Tier 1 (`mvp.json`), `run.sh` with default repeats;
  `down -v`.
- [ ] 1.3 Candidate: the same with `ceiling: 1500`; `down -v`; `compare.sh` per band.
- [ ] 1.4 Re-count passages over 512 tokens with the model's tokenizer on this repository and SemEngine alpha.18's
  docs at the shipped bounds.
- [ ] 1.5 Results summary under `scripts/scorecard/results/` and on #787.

## 2. Change (as the decision rule in `proposal.md` says)

- [ ] 2.1 `handler/doc/splitter.go`: `defaultBounds.ceiling` 1,500 if the rule holds; comments state the window.
- [ ] 2.2 Tests that pin the 2,000-byte target move with it; a test asserts ordinary prose splits at the target.
- [ ] 2.3 `configs/tiers/README.md` Tier 1 status: the 512-token window and the measured share over it.
- [ ] 2.4 Spec Purpose and the `splitter.go` comment carry the re-counted share.

## 3. Verification

- [ ] 3.1 `task verify`, `task lint` (exit code), `task spec:check`, `scripts/ateam test-spec --base origin/main`.
- [ ] 3.2 Related shapes checked before review: long prose, prose beside a fence, settings blocks, AsciiDoc and
  plain text all still tile and respect the maximum at the new target.

## 4. Archive

- [ ] 4.1 Archive the change after the approving review record.
