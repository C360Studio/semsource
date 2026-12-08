# Scorecard: a multi-repository relationship band

Approved-by:
Track: quick (instrument-only, `skip_specs: true`: adds no Requirement, touches no capability, exported surface,
boot or durability path, or gate file).

## Why

#610. Every scorecard question runs on one repository, so none can cross a repository boundary, and the dogfood trial
measured SemSource mostly where `gopls` is exact. Owner ruling 2026-12-08: measure it on relationship questions.

## What Changes

- `scripts/scorecard/corpus-rel.sh <dir>`: semsource, semengine and semteams cloned at pinned SHAs, history kept,
  `scripts/scorecard/` removed, plus the stack config that ingests them.
- `questions-rel.json` v1, band `relationship`: each answer needs two repositories, or two kinds of thing (code,
  docs, config, commits). It includes the trial's inventory question, graded by the existing `run.sh`/`grade.sh`.
- `inventory.sh`: the inventory question answered both ways, by a fixed `grep` + `gopls` procedure and by a fixed
  list of SemSource MCP calls. Every output is kept; it records correctness against a hand-written answer key and
  bytes per way (tokens = bytes/4, the harness's existing estimate).
- The first result, a new series: `results/rel-v1-*.json` and `results/SUMMARY-rel-v1.md`, run on the mini as an
  isolated compose project beside the live dogfood stack. Each red question cites an issue, filed if none exists.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **The corpus is full clones with history, ingested as `repo` sources (`url` plus local `path`, watch off).**
  Recommended: commits are one of the kinds the band asks about, and the `url` gives the same repository slugs as
  the live dogfood instance. The alternative, `git archive` trees (the OSH shape), drops every commit question.
- **The band gets its own question file and comparability domain.** Recommended: the dogfood set, v7, and its
  history stay untouched, as #610 requires. The alternative, adding the band to `questions.json`, bumps it to v8.
- **The inventory question targets semsource's manifest payload (`processor/source-manifest/payloads.go`).**
  semteams `main` imports semstreams, not semengine, so no semengine package has a dependent in both repositories.
  The manifest payload is the one found with both: semsource packages import it, and semteams mirrors it in
  `cmd/semteams/semsource/payload_manifest.go`. The mirror is a copy of the contract, not an import, so `gopls`
  cannot find it. Recommended. The alternative, a semengine package, makes semteams' correct half "nothing".
- **"Both ways" is a scripted procedure, not two live agent sessions.** Recommended: it can be rerun and graded the
  same way twice, as every other arm can. The alternative records an agent's real token counts, but they change
  from run to run. `gopls` is pinned in the script (the mini has none installed) and runs over a `go.work`.
- **The first result measures the newest released image when it runs (beta.15 today).** Recommended: it gives the
  "before" for milestone K's linking work (#587, #621, #622, #609), and a red question covered by one of those
  cites it instead of a new issue. The alternative waits for a release carrying them and loses the "before".

## Non-goals

No change to `questions.json`, `questions-osh.json`, their bands, results or graders' verdicts on them. No product
code. No laptop leg. No new rot checker: the corpus is pinned (see `tasks.md` 2.3).

## Consumers

The owner and coordinator, choosing what milestone K builds next; the README's "what SemSource is for" claim.
