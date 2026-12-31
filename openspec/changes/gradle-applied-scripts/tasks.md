# Tasks: Gradle scripts under any file name

## 0. Approval

- [ ] 0.1 Proposal approved. Hold: OPEN-Q proposal awaits owner approval

## 1. Tests first (`handler/cfgfile/gradle_script_test.go`)

- [x] 1.1 `TestIngestEntityStates_AppliedGradleScripts`: osh-core's three root files cut to their declaring lines, expected
  values hand-written. Fails on `main` (`handler.go:26` admits only `build.gradle`).
- [x] 1.2 `TestIngestEntityStates_UnbalancedGradlePublishesNothing`: open block, open comment, extra brace. Fails on
  `main` (`ParseGradle` never returns an error).
- [ ] 1.3 A module file named after its module, and the untyped `Ingest` path giving three files in one folder three
  instances (`handler.go:565`).
- [ ] 1.4 Integration: a watched `common.gradle` edit yields the seed's IDs (`handler_integration_test.go:163`), and a
  broken save after a good one publishes no states.
- [ ] 1.5 `build.gradle` IDs, titles and facts are unchanged: the existing pinned tests pass unedited.

## 2. Implementation (`handler/cfgfile`)

- [ ] 2.1 One file-name predicate at the three admission sites and both dispatch switches (D1); a deleted
  `.gradle` cache folder does not match.
- [ ] 2.2 Script naming, and no artifact fact, in the typed and untyped builders (D2).
- [ ] 2.3 `ParseGradle` returns an error when the scanner loses its place or the line reader fails (D3).
- [ ] 2.4 The two "parse build.gradle failed" log lines (`entities.go:822`, `handler.go:568`), comments and the schema description that list the files read (`processor/cfgfile-source/config.go:2`, `:19`,
  `source/vocabulary/config.go`), and the capability's Purpose line.

## 3. Verification (no gate file is touched)

- [ ] 3.1 osh-core at `235c0eab` ingested by a throwaway test, no stack: the six declarations above appear and every
  entity of the 17 `build.gradle` files is unchanged.
- [ ] 3.2 `go test` and `-tags=integration` on `./handler/cfgfile/...`, `task lint` by exit code, `scripts/ateam test-spec
  --base origin/main`, `scripts/ateam state spec-check`. Full suites run in CI.
- [ ] 3.3 File the version-catalog issue, unplaced, and link it in the PR body.

## 4. Archive

- [ ] 4.1 Archive the change after the approving review record.
