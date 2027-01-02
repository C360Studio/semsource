# An interrupted push of a newer file is retried at the next boot

Approved-by:
Judged-by: codex (gpt-6.3-astra, medium) sha256:475a95d6d93c

Track: quick (corrects one existing Requirement in one capability to match SemEngine; no boot code, exported surface or gate file changes).

## Why

`runtime-configuration` says a boot can push a newer file, stop before deleting a component the file dropped, and leave
that component running on the next boot. That was true while SemSource's own clean-up did the deletion after the push.

From SemEngine `v0.1.0-beta.4` (semengine#646, #1245) the push deletes the omitted entries itself, and writes the version
last. Cut short before that, the stored version stays old, so the same file is still newer and the next boot pushes again.
After the version is written, the entry is already gone. Judge ruling B on #976 asks for this correction in #977, which
pins the candidate (<https://github.com/C360Studio/semsource/issues/976#issuecomment-8313638061>).

## What Changes

- The Requirement "A newer file replaces the retained components" says that an interrupted push is retried, and that only
  a failure of SemSource's later clean-up is logged without failing the boot. An engine deletion error fails the start.
- Its scenario "The deletion is interrupted" keeps its name and gets the new outcome. No scenario is dropped.
- The README's "Changing configuration on an existing deployment" gets the same correction. Its next bullet, that a model
  registry or service the file dropped comes back from the bucket, is no longer true either, and is corrected with it.

## Non-goals

- `cmd/semsource/config_drift.go` does not change. Retiring the clean-up, which now finds nothing to delete, is a
  follow-up, #978, in `Backlog`.
- The neighbouring Requirement stays: the drift warning must not say that a newer file removes a model registry or
  service. That now holds back true advice but states nothing false; #978 names it.
- No rollback of a partly applied push, and no new recovery mechanism.
- A component that beta.3 already left behind at an equal version still runs and is reported after the upgrade. The
  scenario "A component that exists only in the retained configuration is named separately" covers it and is unchanged.

Consumers: operators of SemSource; no sem* product contract changes.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **The spec describes the retry, not the leftover.** An operator whose boot is cut short during a configuration change
  starts again with the same file; raising `config_revision` once more is not needed.
- **A failed engine deletion stops the boot.** The requirement no longer promises that every deletion failure is only
  logged. The remedy is the same: start again with the same file.
- **The evidence for the retry is SemEngine's.** Its `TestFailedRemovalStopsStart` at the pinned commit refuses a
  deletion, sees the start fail, and completes the push on the next start. SemSource's trial did not interrupt a push, and no SemSource test is added for it.
