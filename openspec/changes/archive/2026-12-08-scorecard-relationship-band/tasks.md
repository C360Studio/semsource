# Scorecard: a multi-repository relationship band — tasks

## 0. Approval

- [x] 0.1 Owner (or judge) approves `proposal.md` at the digest `ateam state spec-queue` prints.

## 1. Corpus

- [x] 1.1 `scripts/scorecard/corpus-rel.sh <dir>`: clone semsource, semengine and semteams, check each out detached
  at a pinned SHA recorded in the script, remove `scripts/scorecard/` from each working tree, refuse a non-empty
  target (the `corpus-osh.sh` rules). Print each pin and the tree sizes.
- [x] 1.2 `results/rel-v1/rel.json` (stack config: one `repo` source per clone, `url` plus `path`, watch off, Tier 0
  as `beta15-tier0/tier0.json`) and `results/rel-v1/compose.rel.yml` (the released image by digest, loopback ports,
  isolated project, read-only mounts), modelled on `beta15-tier0/compose.semb15.yml`.
- [x] 1.3 Smoke on the mini: boot the side stack (`docker compose -p semrel ...`; every lifecycle command names that
  project) beside the live dogfood stack, which it never touches, wait for `phase: ready` and `index.ready`, and check
  that each repository answers one `code_context` query and one commit query under its dogfood slug
  (`github-com-c360studio-<repo>`). If a read-only `repo` mount or the detached HEAD fails, stop and post the failure
  and the options on the PR before changing the corpus shape.

## 2. Question set

- [x] 2.1 `questions-rel.json` (label `rel-v1`, `"version": 2001`), band `relationship`, 6 to 10 questions. Each `why`
  names the two repositories or two kinds its answer needs, and where each fact lives at the pins (file and line, or
  commit SHA). Shapes: a call from semsource into semengine; semteams' mirror of a semsource payload; an ADR or spec
  governing a symbol; one dependency's version in two repositories; the commit that introduced a symbol; and the
  inventory question ("what in semsource and semteams depends on semsource's manifest payload, and which ADRs and
  specs govern it").
- [x] 2.2 Expected literals come from reading the pinned trees by hand, never from a SemSource answer. Run
  `test-matcher.sh` (unchanged) and grade each question once by hand against its key before the scored run.
- [x] 2.3 No new checker: the corpus is pinned, so facts cannot drift. Record that limit in the README section (a
  pin bump re-verifies the set and bumps its version, as for OSH).
- [x] 2.4 `compare.sh` (unchanged) refuses a relationship result paired with a dogfood v8 result and with retained
  `results/osh-v1-B.json`; record both refusals (command and message) in the summary.

## 3. The inventory question both ways

- [x] 3.1 `results/rel-v1/inventory-key.md`: the answer key, written from the pinned trees (each dependent with file,
  each governing ADR or spec), with how each entry was found.
- [x] 3.2 `inventory.sh <corpus-dir> <label>`: way 1 runs a fixed list of `grep` and `gopls` commands (gopls
  version pinned via `go run golang.org/x/tools/gopls@<version>`, over a `go.work` naming the three modules); way 2
  runs a fixed list of SemSource MCP calls. It keeps every output, counts bytes per way (tokens = bytes/4, labelled
  as an estimate), and writes `results/<label>.json`. Correctness is graded against the key by literal match.

## 4. First result

- [x] 4.1 Run the relationship band with the existing MCP harness and run the inventory both ways on the same pins:
  `run.sh rel-v1-B` with `SCORECARD_QUESTIONS=questions-rel.json` against project `semrel`, and `inventory.sh`.
- [x] 4.2 `results/SUMMARY-rel-v1.md`: image digest, pins, entity count, per-question verdicts, the inventory table
  (correct entries, misses, wrong entries, bytes, estimated tokens per way), and what was not covered.
- [x] 4.3 Each question that does not grade `correct` cites an issue: an open milestone K issue that covers it,
  else a new issue filed with the call, the answer and the expected entries.
- [x] 4.4 README: a "relationship corpus" section (recipe, own comparability domain, the numeric version ranges:
  dogfood single digits, OSH 1000s, relationship 2000s, how to run both scripts with every compose command scoped
  to the isolated project).

## 6. Review round 1 (REQUEST CHANGES at f4d02ca, PR #634 comment 7534721593)

- [x] 6.1 Key: add D5 (`advertised-surface-coverage` Requirement, spec.md:287-296) and D6 (ADR-0003 amendment,
  :240-247) to both copies; give every entry its repository, file and span or section; regrade the retained evidence;
  report wrong assertions and files outside the key per way.
- [x] 6.2 `inventory-grade.jq`: credit an entry only from evidence in its own repository and file. Tests in
  `test-matcher.sh` section 12, including the Markdown-only K3 line, another repository's AGENTS.md, another file's line
  inside a span, and a wrong section of the right ADR; copy-based mutants of the repository, path and line checks are
  each caught.
- [x] 6.3 `inventory.sh`: refuse (exit 2) a corpus or stack not at the key's pins or not ready; record the measured
  local and served heads; a failed gopls/grep step, refused call, transport failure or empty frame makes the result
  `unscorable` (exit 3) while a genuine empty answer scores. Checked: MCP timeout, failing gopls, empty repositories,
  no stack.
- [x] 6.4 R03 asks the whole inventory question (`code_context`; one dependent per repository and one governing doc);
  `test-matcher.sh` section 11 shows dropping either half misses. R01 asks for a full page (`limit: 100`).
- [x] 6.5 `run.sh` skips the doc-band statistic when the set has no doc band; the README recipe runs to exit 0 under
  `bash -e`; dogfood output unchanged.

## 7. Review round 2 (REQUEST CHANGES at f3159e7, PR #634 comment 7535200018)

- [x] 7.1 A wrong assertion is counted only from a dependents list returned whole (`complete: true` and as many
  entries as its total); fixtures for a page with a successor, a page past offset 0 and a short page.
- [x] 7.2 SemSource code evidence is credited only by the named symbol (nodes, relations, dependents); grep/gopls keep
  location matching; fixture for the bodyless containing-file node.
- [x] 7.3 `inventory-lib.sh`: `run.sh`'s readiness gate (semantic index caught up or disabled) and a reply classifier
  that fails a transport error, anything but one parseable data frame, a refusal, and a `deferred: true` reply, and
  passes a genuine empty answer; `test-matcher.sh` section 13, and an end-to-end run against a fake server.
- [x] 7.4 R03 requires both dependents, the governing ADR (D6) and the governing capability spec (D5); AGENTS.md stays
  inventory evidence only; omission of each kind tested.

## 5. Verify

- [x] 5.1 `task spec:check`; `task ui:image:release:test` (scripts touched); `shellcheck` on the new scripts.
- [x] 5.2 Archive this change after the approving review record.
