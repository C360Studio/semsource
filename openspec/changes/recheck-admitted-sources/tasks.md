# Tasks: recheck admitted sources

## 0. Approval

- [ ] 0.1 Hold: OPEN-Q proposal awaits owner approval

## 1. Admission (D1, D3)

- [ ] 1.1 `Enforce` refuses a non-absolute path. Premise: `internal/sourceallow/sourceallow.go:57`,
  `internal/inroot/inroot.go:22`. Check: a relative path that resolves under a root is refused, over HTTP and MCP.
- [ ] 1.2 The admitting route is recorded on the retained manifest entry. Premise: `processor/source-manifest/ingest.go:433`,
  `http_sources.go:73`, `processor/mcp-gateway/tools.go:89`. Check: an HTTP body cannot choose the value; an in-mesh add
  leaves it empty.

## 2. Boot (D2, D4)

- [ ] 2.1 Recheck marked entries after `admitDiscovered`. Premise: `cmd/semsource/run.go:161`. Check, as an integration test
  over two or three boots on one store: list narrowed; directory swapped for a link; directory missing, then back; list
  widened again; an in-mesh add and a path the file lists are kept; the expected count excludes a refused source; a
  refused source can be removed.
- [ ] 2.2 Composition generation 11. Check: `TestCompositionFingerprintMatchesGeneration`.
- [ ] 2.3 README `source_roots` row and the sentence saying an added source stays; the `add_source` path description.

## 3. Close

- [x] 3.1 `TestIntegrationAddRoutesShareTheFilesSourceRoots` clears the API token (note in PR #783's review). Check: passes
  with `SEMSOURCE_API_TOKEN` set and unset.
- [ ] 3.2 `task verify`, integration tests with `-race` on the touched packages, and the reproduction repeated with the
  built binary.
- [ ] 3.3 Archive this change after the approving review record.

This change touches no gate file.
