# Record that an entity failed for good after admission is resent only on a change or a restart

Approved-by:

Track: quick (adds one scenario to an existing `entity-publish-integrity` Requirement plus one docs line; no new
Requirement, no code, one capability).

## Why

#746: an entity the publisher admitted whose publish then fails for good is counted (`entities_failed_total`, the
source's `error_count`) but never sent again. The AST sweep skips a file or container whose admitted fingerprint is
unchanged (`processor/ast-source/resolution.go:124`, `fileset.go:276`); doc and media sources have no periodic
reindex. The case needs NATS unreachable past the 90 s delivery budget while publishing and loses about one entity
per 90 s of outage. The owner chose to accept and record the limit (PR #893, option A) rather than build a resend.

## What Changes

- *Source status reflects delivery truth* gains a scenario: such an entity is counted, is not guaranteed to be
  resent by a later reindex, and is resent when its input changes or the source restarts; restarting is the remedy.
- The Requirement's body is tightened under OpenSpec's 500-character limit (spec-check refuses the modified
  880-character body); its meaning is unchanged, and the scenarios already carry the detail it drops.
- `docs/QUICKSTART.md`'s troubleshooting row for `error_count` names the restart for transport-side publish errors.
- Follow-up #894 tracks an automatic resend.

## Non-goals

Any code or test change; the resend itself (#894).

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Record the limit, do not fix it now.** After a NATS outage past the delivery budget, an operator restarts
  semsource to resend entities counted as failed; nothing changes for a running deployment.
