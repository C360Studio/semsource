# Tasks: recheck admitted sources

## 0. Approval

## 1. Admission (D1, D3)

- [x] 1.1 `Enforce` refuses a non-absolute path. Premise: `internal/sourceallow/sourceallow.go:57`,
  `internal/inroot/inroot.go:22`. Check: a relative path that resolves under a root is refused, over HTTP and MCP.
- [x] 1.2 The admitting route is recorded on the retained manifest entry. Premise: `processor/source-manifest/ingest.go:433`,
  `http_sources.go:73`, `processor/mcp-gateway/tools.go:89`. Check: an HTTP body cannot choose the value; an in-mesh add
  leaves it empty.

## 2. Boot (D2, D4)

- [x] 2.1 Recheck marked entries after `admitDiscovered`. Premise: `cmd/semsource/run.go:161`. Check, as an integration test
  over two or three boots on one store: list narrowed; directory swapped for a link; directory missing, then back; list
  widened again; an in-mesh add and a path the file lists are kept; the expected count excludes a refused source; a
  refused source can be removed.
- [x] 2.2 Composition generation 11. Check: `TestCompositionFingerprintMatchesGeneration`.
- [x] 2.3 README `source_roots` row and the sentence saying an added source stays; the `add_source` path description.

## 4. Review round 1 (PR #784, record 7814142744)

- [x] 4.1 A left-out source never starts a definition from the file. The file fallback is gone: a retained entry records the
  operator's paths an external add took over, and a refused one keeps running over those alone. Check:
  `TestIntegrationWhatALeftOutSourceLeavesRunning` (unrelated same-name edit, edit to a widened source),
  `TestWideningRecordsTheOperatorsPaths`.
- [x] 4.2 A component belongs to a refused source by the directories it reads, not by its name. Check: the same
  integration test (replaced repo child over HTTP); `TestRecheckAdmitted` (over MCP, in-mesh, and the reverse).
- [x] 4.3 A boot known to run no source is ready. Check: the same integration test, with the list cleared.
- [x] 4.4 The warning names the paths, also when the list is empty. Check: as 4.3.

## 5. Review round 2 (PR #784, record 7814689830)

- [x] 5.1 One function names the local paths each source type's builder reads; trust, the fallback and the kept entry use it, so
  a path field a type ignores neither grants trust nor keeps a refused source. Check: `TestReadPathsIsWhatEachBuilderReads`
  (every accepted type), `TestReadPathsOfAMultiBranchSource`.
- [x] 5.2 The fallback covers only what the operator registered under the same source, recorded at the add, an in-mesh
  repo's child included. Check: `TestWideningRecordsTheOperatorsPaths`, `TestRecheckAdmitted`.
- [x] 5.3 A refused ast, git or repo source with an allowed directory in the field it ignores does not run after a restart.
  Check: `TestIntegrationWhatALeftOutSourceLeavesRunning`.

## 3. Close

- [x] 3.1 `TestIntegrationAddRoutesShareTheFilesSourceRoots` clears the API token (note in PR #783's review). Check: passes
  with `SEMSOURCE_API_TOKEN` set and unset.
- [x] 3.2 `task verify`, integration tests with `-race` on the touched packages, and the reproduction repeated with the
  built binary.
- [ ] 3.3 Archive this change after the approving review record.

This change touches no gate file.
