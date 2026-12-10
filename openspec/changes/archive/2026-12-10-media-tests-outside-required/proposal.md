# Real-media tests run outside the required check

Approved-by: Coby (2026-12-10) sha256:254d66fcb08e

Track: quick (modifies one `advertised-surface-coverage` Requirement; no new Requirement, exported surface, boot
path or gate file).

## Why

#665. `main` went red when `test-integration` could not install ffmpeg: one `apt-get update` indexed only the
Microsoft repository, and the install ended `Unable to locate package ffmpeg`. Installing ffmpeg has now broken a
required job four times (#530, #556, #559, #665). The tests that need it cover `video` and `audio` sources, which
are alpha and not part of v1 (owner, 2026-12-10). Review round 1 on PR #677 added the second half: removing the
install is not enough, because a runner image that ships ffmpeg would put those tests back into the required jobs.

## What Changes

- `test` and `test-integration` no longer install ffmpeg, and set `SEMSOURCE_MEDIA_TESTS=off`: a test that drives
  real `ffmpeg` or `ffprobe` skips there whether or not the runner has the tools.
- A new job, `test-media`, installs ffmpeg and sets `SEMSOURCE_MEDIA_TESTS=required`: it runs every package whose
  tests name the tools, plus the integration-tagged media tests by name, and a missing tool fails instead of
  skipping. It is not in `Required`'s needs and is `continue-on-error`.
- With the variable unset, a local run uses the tools when the machine has them, as before.
- `internal/testutil` holds the one decision; the seven test entry points that reach the real tools use it.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Media test failures stop blocking merges (recommended).** A failed `test-media` shows as a failed check and a
  warning on the run; `Required`, the red-main issue and the queue ignore it. A media regression can therefore
  merge, and is found only when someone reads that check. Alternative: keep the tests in the required jobs and
  repair the install, which keeps the gate and keeps this failure class.
- **The required jobs skip those tests even when the tools are present (recommended).** What `Required` covers no
  longer depends on what the runner image ships. Alternative: skip only when the tools are missing, which is
  simpler and lets an image update change the gate.
- **The media job fails when a tool is missing (recommended).** It cannot go green without running the tests.

## Non-goals

- Removing or changing any media source, handler or test assertion.
- The cause of the skipped apt sources: the install retries once and prints the sources, marked `# shortcut:`.
- The MinIO `No such image` failure seen once in an early `test-media` run.

## Consumers

None at runtime. Contributors and agents, through what the `Required` check covers.
