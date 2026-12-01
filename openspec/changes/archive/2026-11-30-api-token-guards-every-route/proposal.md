# The API token guards every route, not only MCP and source mutation

Approved-by:
Judged-by: codex (gpt-6.2-astra, high) sha256:c4707c954b16
Track: design (adds spec Requirements; touches the boot path in `cmd/semsource/run.go` and the compose deployment).

## Why

With `SEMSOURCE_API_TOKEN` set, only the MCP endpoint and the per-source routes check it
(`processor/mcp-gateway/component.go:165`, `processor/source-manifest/http_sources.go:128-143`). Every other route on
the shared HTTP server answers without a header: `/code-context/*` and `/doc-context/*`, which return the source
bodies the MCP tools gate; `GET /source-manifest/sources`, which lists every configured path, URL and bucket; status,
summary, `versionDiff`, and GraphQL. The `ENTITY_STATES` WebSocket on `0.0.0.0:7890` has no authentication at all
(SemEngine `output/websocket/doc.go:13`). The quickstart tells an operator the token makes every request need the
header (`docs/integration/mcp-quickstart.md:54-56`), and its compose example never reaches the container:
`docker-compose.yml:54-56` passes no `SEMSOURCE_API_TOKEN`, so under compose not even MCP is guarded today.

## What Changes

- **BREAKING (token set only): one guard in front of the shared HTTP server.** SemSource installs it through
  SemEngine's single middleware seam, so it runs before routing: every request needs the bearer token except the
  three probe paths `/health`, `/healthz` and `/readyz`, matched exactly. A route added later is covered without
  anyone registering it. Clients that read status, sources, code context or GraphQL must send the header;
  readiness pollers send it and keep waiting for `phase: "ready"`, and a `401` means a credential problem.
- **BREAKING (token set only): the WebSocket export does not start while the token is set,** because SemEngine's
  output has no way to check one, including one kept in retained configuration from an earlier boot; unsetting the
  token brings it back. Boot logs why. Live-state consumers lose push updates in this mode; authenticated
  reads give current state but no change frames. An upstream issue asks SemEngine for an auth seam.
- **Compose passes the token into the container,** and its existing status healthcheck sends the header, so a
  guarded container still reports healthy.
- **Docs say exactly what the token covers** and what stays open: the three probe paths, the metrics port, and the
  pprof port when one is set. The UI profile does not work with the token set (the browser sends none).
- With no token set, nothing changes.

## Capabilities

`runtime-configuration`: two ADDED (the token guards the shared HTTP server; the WebSocket export does not run
unguarded). `compose-deployment`: one ADDED (the token reaches the container and the healthcheck).

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- When the token is set, every web request to SemSource needs it except the three health probes; anything that
  reads status, the source list, code context or GraphQL without it gets refused, and a route added later is
  refused the same way without anyone remembering to guard it.
- When the token is set, the live entity stream is switched off rather than left open; anything watching it stops
  receiving updates until SemEngine offers a way to guard it.
- When the token is set, the bundled web workbench stops working, because the browser cannot send the token; it
  stays an option for setups without a token until per-user sign-in (#200) arrives.
- When you run the bundled compose stack with the token in your environment, the token now actually reaches
  SemSource; until now it did not, and the stack was open even where you believed it closed.

## Non-goals

Per-identity authentication and roles (#200); TLS; guarding the metrics or pprof listeners; a WebSocket auth option
inside SemEngine (asked upstream, not built here); removing the two existing per-component token checks.
