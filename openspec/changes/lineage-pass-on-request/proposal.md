# The version-lineage pass is documented as running only on request

Approved-by:
Judged-by: codex (gpt-6.3-astra, medium) sha256:e2763d5757e9

Track: quick (modifies three Requirements of one capability, `versioned-source-supersession`; no new Requirement,
exported surface, boot path, durability behavior or gate file; no behavior change).

## Why

#467. The spec, README, ROADMAP and the `add_source` help text say that registering one project at two versions
writes supersedes edges and ranks the current version first. Nothing runs the pass that writes them: at cb27f3d
the default setup with two versions had no such edge 90 seconds after ready. Only a request on
`graph.supersession.run` starts it, and the `interval` setting that a comment in `cmd/semsource/run.go` offers
operators cannot be set from `semsource.json`.

Running it by default is not safe yet. It orders submodule pins by the text of their SHA, never removes a wrong
link (#497), and does not reliably put the current version first. The owner decided on 2026-12-15: "#467: stop
promising it, and put the follow-up issue and #497 in Backlog." The follow-up is #756, in `Backlog`.

## What Changes

- **Spec:** *Supersession edges*, *Historical version demotion* and *Version is declarable on every registration
  surface* say the pass runs only on request and state its limits, naming #756 and #497. They promise no ranking
  order: being superseded is a negative signal and nothing more. The Purpose says the same. One scenario that still
  names the index timestamp as an ordering input is corrected to what the code does.
- **README, ROADMAP, ADR-0008 status note:** two registered versions give `code_changes`; the edges come only from
  a requested pass, and no version is guaranteed to be listed first. README and ROADMAP's known limits name #756, and
  #761: `code_changes` can miss a changed or removed method when two types in one file share its name.
- **`add_source` help text:** `version` enables `code_changes`; it no longer promises lineage.
- **Comments:** two in `cmd/semsource/run.go` stop offering the `interval` setting; those in
  `source/ast/vocabulary.go` and `source/ast/salience_test.go` stop saying the current version comes out on top.
- **Test:** the default composition sets no interval for the pass, so the documents and the default cannot part
  unnoticed.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **The pass stays available on request (recommended).** Someone who sends `graph.supersession.run` gets the same
  edges as today, with the limits now written down. Alternative: delete the pass, which removes unused code but
  also the base #756 builds on.
- **Users are told the current version may not be listed first (recommended).** A user with two versions sees no
  change in answers; the README tells them the exact version is the entity's `code.artifact.version`, the handle being
  only a hint. Alternative: say nothing in the README, which leaves them to find out.
- **Agents read a shorter `version` description in `add_source`.** The argument itself behaves as before.

## Non-goals

- Triggering the pass, changing how it orders, links or ranks, or fixing #497 or #761.
- Editing `processor/supersession/lifecycle.go` (PR #749), or historical notes such as
  `docs/integration/semstreams-ui-asks.md`.

## Consumers

Agents and people registering versioned sources through `semsource.json`, the CLI or MCP. Whether another sem*
product requests the pass or reads its edges was not checked; either keeps working.
