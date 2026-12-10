# Real-media tests run outside the required check — tasks

## 0. Approval

- [x] 0.1 Proposal approved by the owner (2026-12-10) at sha256:254d66fcb08e.

## 1. The switch

- [x] 1.1 `internal/testutil.MediaTools` and `RequireMediaTools` decide from `SEMSOURCE_MEDIA_TESTS` (`off`,
  `required`, unset) and from whether the named tools are in `PATH`; an unknown value fails. Tests:
  `TestMediaDecision`, `TestMediaToolsOffIgnoresAToolInPath`.
- [x] 1.2 The seven real-tool entry points use it: the video and audio handler tests, video-source's keyframe
  helper and reconcile fixture, supersession's keyframe test, and the governance keyframe lifecycle test.

## 2. CI

- [x] 2.1 `test` and `test-integration` drop the ffmpeg install and set the switch to `off`.
- [x] 2.2 `test-media` installs ffmpeg, sets the switch to `required`, derives its package list and its
  integration test names, and is outside `Required` with `continue-on-error`.
- [x] 2.3 Review round 1 (PR #677): with `ffmpeg` and `ffprobe` in `PATH` as links to `/usr/bin/false` and the
  switch `off`, `go test -race ./...` and the governance integration package pass with the media tests skipped.
- [x] 2.4 Review round 2: the two new tests cite the modified Requirement.

## 3. Archive

- [x] 3.1 After the approving review record, move the change to `openspec/changes/archive/` in a document-only
  commit.
