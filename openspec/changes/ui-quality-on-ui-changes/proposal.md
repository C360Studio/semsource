# Run the UI checks on a pull request only when the UI changes

Approved-by:
Judged-by: codex (gpt-6.3-astra, medium) sha256:5c4976f60a70

Track: quick (modifies one `ui-profile` Requirement; no new Requirement, one capability, no gate file).

## Why

`ui-quality` is part of the Required check and ran on every pull request, while `ui/src` had not changed since
2026-11-16 (#924). The current Requirement says every pull request runs the UI gates, so the spec has to change too.

## Already decided by the owner

Recorded in #924: "On a pull request, `ui-quality` runs its steps only when the diff touches `ui/`, `test/ui/`, the UI
Dockerfile or the workflow itself (owner, 2026-12-29). On pushes to `main` and on tags it always runs." #924 also asks
that `Required` still pass when the checks were not needed and still fail when they ran and failed.

## What Changes

- `ui-quality` compares the pull request with its base using `git diff` and skips its other steps when none of those
  paths changed. The job always starts, so `Required` is unchanged and reads success or failure, never skipped.
- An error while deciding runs the checks.
- `task ui:image:release:test` moves from `ui-quality` to `lint` and runs on every pull request.
- The `ui-profile` Requirement and its pull request scenario say this, and a new scenario covers the skip.
- That Requirement is also restructured without a change of meaning: its body goes under the 500 characters
  `ateam state spec-check` allows, and its detail moves into its scenarios. All scenarios stay. The table in PR #944
  maps every old clause to its new place; the pull request scope above is the only change of meaning.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another. The developer made the first
two choices, and a judge ruled the third on PR #944; the owner has not ruled on them.

- **The contract suites move to `lint` (recommended).** They test `Taskfile.yml`, `scripts/` and all the workflows, and
  ran only inside `ui-quality`. In `lint` they still run on every pull request, for about 2 seconds. Alternative: leave
  them in `ui-quality`, and a pull request changing only those files loses its only CI check of them.
- **The owner's path list is not extended (recommended).** The job also uses `scripts/ui-image-verify.sh`, the
  `ui:image:verify` target in `Taskfile.yml`, and the `apt-install` and `setup-task` actions. A bad change there can
  break the check but not the UI, and shows on `main` before anything is published. Alternative: add those paths, and
  the UI checks also run on pull requests that change them.
- **The Requirement is shortened here (recommended).** Its release rules move into scenarios. Alternative: wait for
  `ateam` to accept long requirements, which needs a new pin in `Taskfile.yml`, a gate file.

## Non-goals

Any change to `ui-smoke-dev.yml`, which has its own path filter, or to what the UI checks test.
