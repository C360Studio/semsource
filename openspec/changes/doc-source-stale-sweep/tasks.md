# Tasks: doc-source stale sweep

## 0. Approval

- [ ] 0.1 Hold: OPEN-Q proposal awaits owner approval

## 1. Request scope (D4, #457)

- [ ] 1.1 One request builder from the configured root; `rootsForPath` returns configured roots and accepts relative
  event paths. Premise: `processor/doc-source/component.go:618-652`. Check: table test with literal systems and
  absolute `RootPath` for `docs`, `docs/guides`, `../shared/docs`, an absolute root and a set `project`; a delete
  event `docs/a.md` under root `docs` sends one request.

## 2. Path listing (D1, D3)

- [ ] 2.1 A handler method lists a root's document paths with the ingest walk's exclusions, sharing the walk filter.
  Premise: `handler/doc/entities.go:311-330`. Check: on one fixture tree the listed paths equal a literal list that
  leaves out the excluded directories, a nested repository and an escaping link; a missing directory is an error; a
  deleted single-file root with a present parent lists empty.

## 3. Sweep loop (D1, D2, D3)

- [ ] 3.1 After the seed settles, a watching source takes the baseline, sends one request per root, then looks every
  minute until Stop, whether or not the watcher started. Premise: `component.go:319-323`, `:736-742`. Check, with
  injected clock, ticks and sender: seed sweep sent; idle looks send nothing; a removed and a re-added path each send
  one; a refusal is re-sent at the next look; an accepted request gets exactly one follow-up at 30 minutes; a failed
  walk sends nothing; `watch: false` sends nothing; a single-file root beside `docs` still sweeps.
- [ ] 3.2 Stop joins the loop within its context. Check: `-race` test stopping during a held request.

## 4. End to end

- [ ] 4.1 Black-box test in `test/e2e/`: ingest a document, stop, delete it, start, and its entity carries
  `entity.lifecycle.stale`; recreate it, and the marker is gone.

## 5. Finish

- [ ] 5.1 Correct the comment claiming a discarded request is re-sent if it is still inexact for any source
  (`processor/supersession/lifecycle_queue.go:119-120`); `task verify` green.
- [ ] 5.2 Archive the change after the approving review record.

Gate files: none will be touched (`Taskfile.yml`, `.agents/review-policy.json`, `.agents/hosts/`,
`.github/workflows/merge-check.yml`).
