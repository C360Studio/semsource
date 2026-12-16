# Tasks: watch what is seeded

## 0. Approval

- [ ] 0.1 Hold: OPEN-Q proposal awaits owner approval

## 1. The watcher (D1 to D3)

- [x] 1.1 A test that shows the differences: `handler/internal/fswatcher/seed_rule_test.go`. Check: all nine cases fail at
  `cb27f3d`.
- [ ] 1.2 The watcher prunes with `handler.IsDefaultExcludedDir` and filters events by whole path segments; `ExcludeDirs` goes.
  Premise: `fswatcher.go:287`, `handler/image/watcher.go:38`. Check: `TestWatch_FollowsTheDirectoriesSeedingReads`, and
  `TestNewDirectory_ReportsTheFilesAlreadyThere` with its `vendor` and hidden files now reported.
- [ ] 1.3 `Start` warns when a root has no watch. Check: `TestStart_ReportsARootWithNoWatch`.

No gate file is changed by these tasks.

## 2. Close

- [ ] 2.1 `task verify`, the integration tests and `-race` of the handlers using the watcher, on macOS and Linux; targeted mutants.
- [ ] 2.2 Archive this change after the approving review record.
