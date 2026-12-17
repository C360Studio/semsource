# Tasks: one source_roots list

## 0. Approval

- [ ] 0.1 Hold: OPEN-Q proposal awaits owner approval

## 1. One list (D1, D2)

- [ ] 1.1 `mcpgateway.Register` takes the allowlist; the composition root passes the value source-manifest gets.
  `allowed_roots` leaves the gateway's config and `mcpGatewayComponentConfig`. Premise: `cmd/semsource/run.go:411`, `:742`,
  `:1126`, `processor/mcp-gateway/config.go:30`, `tools.go:84`. Check: `TestIntegrationAddRoutesShareTheFilesSourceRoots`,
  committed failing, passes; a mutant that hands the gateway no list fails it.
- [ ] 1.2 Composition generation 10, with both fingerprints recorded. Check: `TestCompositionFingerprintMatchesGeneration`,
  `TestBuildSemstreamsConfigVersion`.
- [ ] 1.3 README: a `source_roots` edit takes effect at restart, without a `config_revision` change.

## 2. Close

- [ ] 2.1 `task verify`, integration tests with `-race` on `cmd/semsource` and `processor/mcp-gateway`.
- [ ] 2.2 Archive this change after the approving review record.

This change touches no gate file.
