# Tasks: watch burst loss

## 0. Approval

- [ ] 0.1 Hold: OPEN-Q proposal awaits owner approval

## 1. The watcher (D1 to D4)

- [x] 1.1 Tests that show the loss: `handler/internal/fswatcher/burst_test.go`. Check: all three fail at `dc1d707`.
- [ ] 1.2 `flushPending` takes only what the channel has room for; `sendEvent` and `DroppedEvents` go. Premise:
  `fswatcher.go:348`, `:426`, `:445`. Check: `TestBurst_LargerThanTheChannelLosesNoChange`.
- [ ] 1.3 A new directory is watched and listed, with every directory below it. Premise: `fswatcher.go:330`. Check:
  `TestNewDirectory_ReportsTheFilesAlreadyThere`, also under a linked root and for a moved directory.
- [ ] 1.4 An overflow re-reads the root. Premise: `fswatcher.go:283`. Check: `TestOverflow_ReadsTheRootAgain`.

## 2. Close

- [ ] 2.1 A real `git checkout` of 2,000 edits, deletes and new documents loses none, on Linux and macOS.
- [ ] 2.2 `task verify`, the integration tests and `-race` of the handlers using the watcher, targeted mutants.
- [ ] 2.3 Archive this change after the approving review record.
