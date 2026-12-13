# Scorecard: the inventory takes a question set and headlines wrong assertions — tasks

## 1. Set file and runner

- [x] 1.1 `scripts/scorecard/inventory-rel.json`: `label`, `version` 2001 (the rel-v1 domain), `questions[]` with
  `id`, `question`, `key`, `grep_gopls[]` (`allow`, `cmd`) and `semsource[]` (`tool`, `args`). Move the existing
  question in unchanged (four steps, three calls, key `results/rel-v1/inventory-key.json`).
- [x] 1.2 `inventory.sh <corpus> <label> [set]`: validate the set before anything else (ids unique and non-empty,
  every key file present, every key's pins identical; else exit 2), then the existing corpus and stack refusals
  against those pins, then run each question's steps with `CORPUS` and `GOPLS` exported.
- [x] 1.3 Grading per question with the unchanged `inventory-grade.jq`; a question with a failed step is
  `unscorable` and ungraded. The result: `headline` first (per way: `found`, `of`, `wrong_assertions` as a count),
  `status`, `questions[]` (id, status, failures, ways, steps), `total`. Any unscorable question makes the total and
  the run unscorable, exit 3. The stdout summary prints the headline lines first.
- [x] 1.4 Move per-question assembly and the total into `inventory-lib.sh` so `test-matcher.sh` can call them.

## 2. Tests and docs

- [x] 2.1 `test-matcher.sh` section 14: malformed set (duplicate id, missing key, mismatched pins) exits 2 before
  touching the network; a key whose pins are not the corpus heads exits 2; a question with a failed step is
  unscorable and so is the total; the committed beta.17 outputs regraded through the set give grep-gopls 11/11, 0
  wrong assertions and semsource 2/11, 2; the set's commands and calls rendered (`$GOPLS` as `gopls`, `$CORPUS` as
  `<corpus>`) equal the committed beta.17 commands.
- [x] 2.2 README: the set file, the result shape, and the summary template (found and wrong assertions first).
- [x] 2.3 `scripts/scorecard/test-matcher.sh`, `task lint` and `task ui:image:release:test` pass.

## R1. Review round 1 (REQUEST CHANGES at f989869)

- [x] R1.1 A way with nothing to measure refuses: each question needs at least one `grep_gopls` step with a non-blank
  `cmd` and integer exit statuses, and at least one `semsource` call with a plain tool name; tested for exit 2 before
  the status request.
- [x] R1.2 Malformed pins refuse: each key is one JSON document whose `pins` is a non-empty object of plain repository
  directory names to full commits; empty file, two documents, array, scalar, empty or missing pins, blank or escaping
  names and short or numeric commits are tested, and `inventory.sh` refuses array pins (exit 2) before the stack.
- [x] R1.3 Section 14's end-to-end probes run a private copy of the runner in a temp directory; a sentinel result at
  the output path survives a refused run unchanged, and no refused run writes a result. Nothing in the real results
  directory is touched.

## 3. Close

- [x] 3.1 Archive this change after the approving review record.
