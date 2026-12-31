# Tasks: Gradle scripts under any file name

## 0. Approval

- [ ] 0.1 Proposal approved. Hold: OPEN-Q proposal awaits owner approval

## 1. Tests first (`handler/cfgfile/gradle_script_test.go`); each fails on `main`

- [x] 1.1 `TestIngestEntityStates_AppliedGradleScripts`: osh-core's root files cut to their declaring lines, expected values
  hand-written; one manifest per script declaring exactly its dependencies, and only `build.gradle`'s project.
- [x] 1.2 `TestIngest_GradleScriptsInventNoProject`: the untyped path, with `a/common.gradle` and `b/common.gradle`
  declaring one coordinate.
- [x] 1.3 `TestIngestEntityStates_UnfinishedGradleReadPublishesNothing`: a line over the reader's limit.
- [ ] 1.4 Integration: a watched `common.gradle` edit yields the seed's IDs (beside `handler_integration_test.go:163`).

## 2. Implementation (`handler/cfgfile`)

- [ ] 2.1 One file-name predicate at both walks and the watcher (`handler.go:119`, `:181`, `:283`) and both dispatch switches
  (`handler.go:336`, `entities.go:707`). It needs a name before `.gradle`, so the `.gradle` cache folder does not match.
- [ ] 2.2 A script yields dependencies only: typed (`entities.go:819`) and untyped with path-bearing instances
  (`handler.go:565`). `build.gradle` output is unchanged; the existing pinned ID tests pass unedited.
- [ ] 2.3 `ParseGradle` returns the line reader's error; the warning names the file, not "build.gradle".
- [ ] 2.4 Comments and the schema description that list the files read (`processor/cfgfile-source/config.go:2`, `:19`,
  `source/vocabulary/config.go`).

## 3. Verification (no gate file is touched)

- [ ] 3.1 osh-core at `235c0eab` through a throwaway test, no stack: the six declarations appear and every entity of the 17
  `build.gradle` files is unchanged.
- [ ] 3.2 `go test` and `-tags=integration` on `./handler/cfgfile/...`, `task lint` by exit code, `scripts/ateam state
  spec-check`. Full suites run in CI.
- [ ] 3.3 File the version-catalog issue, unplaced, and link it in the PR body.

## 4. Archive

- [ ] 4.1 Archive the change after the approving review record.
