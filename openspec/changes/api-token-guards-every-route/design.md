Drafted-by: claude (opus; reasoning effort was not reported to this run). Lines opened at `main` `3b128a0` and the
SemEngine pin `b4def72` (`go list -m github.com/c360studio/semengine`).

## Context

- **Where the token is read.** Three places, all from the environment: the MCP gateway
  (`processor/mcp-gateway/component.go:64`, checked by `authMiddleware` `:171-181` around the one route `:165`), the
  ingest handler config (`cmd/semsource/run.go:1134`, checked by `authorizedIngest`
  `processor/source-manifest/http_sources.go:128-143` on POST, GET-by-id, DELETE and lifecycle only). The two
  `authorized` helpers are identical copies (`processor/mcp-gateway/component.go:204-214`,
  `processor/source-manifest/http_sources.go:148-158`).
- **Unguarded routes on the shared mux.** `/code-context/{verb}` and `/doc-context/{verb}`
  (`processor/code-context/component.go:457-470`); `GET /source-manifest/sources` (`component.go:770`, handler
  `:813-826`, serves the full manifest) and status, health, capabilities, predicates, summary (`:778-794`);
  `POST /supersession/versionDiff` (`processor/supersession/versiondiff_serve.go:246-251`); SemEngine's own
  `/graph-gateway/graphql`, `/components/*`, `/services`, `/health`, `/healthz`, `/readyz`
  (`service/service_manager_http.go:395-399`, `:242`, `:281-284`).
- **The seam.** `service.Manager.UseHTTPMiddleware` wraps every route the main listener serves, startup routes
  included, before routing, and must be called before `StartAll` (`service/service_manager_http.go:44-56`, `:89-90`).
  It is the framework's only HTTP middleware seam; the dedicated health listener takes none (`:39`). SemSource builds
  the manager in `createServiceManager` (`cmd/semsource/run.go:415-452`) and starts it in `serveUntilSignal` (`:218`).
- **WebSocket.** SemSource adds the `websocket-output` component unconditionally (`cmd/semsource/run.go:590-594`,
  config `:1038-1085`, default bind `0.0.0.0:7890`). SemEngine's output accepts every origin and has no
  authentication (`output/websocket/doc.go:13-15`, `websocket.go:118-119`); it runs its own listener, which the
  middleware seam does not reach.
- **Other listeners.** Metrics on `:9091` (`cmd/semsource/run.go:1094-1104`) and pprof only with `--pprof-port`
  (`:82-83`, `:116`). Neither is on the shared mux.
- **Compose.** The semsource service's `environment` (`docker-compose.yml:54-56`) does not pass
  `SEMSOURCE_API_TOKEN`; the quickstart's `SEMSOURCE_API_TOKEN=… docker compose up`
  (`docs/integration/mcp-quickstart.md:58-61`) therefore never reaches the process. The healthcheck probes
  `/source-manifest/status` with no header (`docker-compose.yml:68-80`). Caddy proxies the UI's calls, GraphQL and
  `/ws` without adding a header (`Caddyfile`), and the UI's API client sends none (`ui/src/lib/api/workbench.ts`).

## Goals / Non-Goals

Goals: with the token set, no route on the shared HTTP server and no stream answers without it except the named
probes; a route registered later is covered without a code change; the docs list exactly what is open; the compose
stack enforces what the quickstart says. Non-goals: as `proposal.md`.

## Decisions

**D1 — One guard at the middleware seam, exempting three probe paths by exact match (recommended; decided,
status guarded).** A function in `cmd/semsource` returns `service.HTTPMiddleware`; `createServiceManager` installs it when the token is non-empty. It
answers `401` with `WWW-Authenticate: Bearer` (the MCP gateway's response) unless the path is exactly `/health`,
`/healthz` or `/readyz` or the header matches by constant-time compare. It runs before the mux, so an unregistered
path is refused too; that is what makes a future route covered by construction.
- *D1-B: wrap each component's routes.* Five call sites today; the next route added without a wrapper is open again.
  Rejected: it is the failure this issue reports.
- *D1-C: also exempt `/source-manifest/status`.* Keeps unauthenticated readiness polling working, but status reveals
  source names and counts. Rejected (Open Question 1, decided).
- Adopter seam: a client that reads any SemSource HTTP route with the token set must send
  `Authorization: Bearer <token>`; a readiness poller keeps waiting for `phase: "ready"` and treats `401` as a
  credential problem. Doing nothing: it gets `401` after the upgrade. Without the token, no change.
- The two per-component checks stay; they become redundant, and removing them is a separate cleanup.

**D2 — The WebSocket export does not start while the token is set (recommended; decided).** `createServiceManager`
leaves out `websocket-output` and logs at Warn at startup that the stream is off because it cannot check the token; an issue on
`C360Studio/semengine` asks for an auth seam on `output/websocket`, with the file:line evidence above.
- *D2-B: leave it on and document it as open (rejected, Open Question 2).* Satisfies the issue's documentation path, but the token's purpose on a
  LAN is defeated by the one surface that streams every entity.
- *D2-C: refuse to boot unless `websocket_bind` is loopback.* Fails closed too, but the compose and Caddy layouts need
  a non-loopback bind, so it turns into a second knob to explain.
- Adopter seam: a `/ws` consumer on a token-protected instance stops receiving frames. Doing nothing: the consumer
  sees connection refused and must query instead (graph query, MCP, GraphQL with the header), which gives current
  state but no change frames.

**D3 — The UI profile is documented as unsupported with the token (recommended).** The browser sends no header,
so every API call through Caddy is refused.
- *D3-B: Caddy adds the header upstream.* The workbench keeps working, but `:3000` becomes an unguarded door to
  everything the token protects. Rejected for this change; #200 is the place for browser sign-in.

**D4 — Compose passes the token, and the healthcheck sends it.** Add `SEMSOURCE_API_TOKEN=${SEMSOURCE_API_TOKEN:-}`
to the semsource `environment`, and make the healthcheck a shell command sending
`Authorization: Bearer $SEMSOURCE_API_TOKEN` to `/source-manifest/status`. With the token unset the header carries
nothing and the route is open, so the probe works both ways and still exercises a SemSource route.

## Risks / Trade-offs

- A deployment that set the token and reads status or GraphQL without it breaks on upgrade; that is the intent, and
  the beta.12 notes name it.
- `/health` (SemEngine's system health) stays open; it reports component names and states, not source content.
- Turning off `/ws` hides live updates for token users until SemEngine ships a seam.

## Migration Plan

No data migration and no entity ID change. Operators with the token set add the header to their clients; compose
users get enforcement they were told they had. Rollback is the previous image.

## Open Questions

None open. Both were ruled on PR #511 by the judge (codex gpt-6.2-astra, high) at `ad622e8`, relayed by the
coordinator; the owner's approval of this document is still pending (tasks 0.1).

1. **Decided: `/source-manifest/status` is guarded (D1; D1-C rejected).** Its response carries per-source progress
   and errors. Readiness consumers send `Authorization: Bearer <token>` and keep waiting for `phase: "ready"`; a `401`
   means a credential problem, not "not ready". The open probes cannot establish source readiness, and direct
   graph-query consumers still read readiness in the reply (ADR-109). Compose passes the token into the container and
   sends it from the existing status healthcheck (D4).
2. **Decided: the `/ws` export is off while the token is set (D2; D2-B rejected),** with the reason logged at startup.
   Its separate listener cannot authenticate subscribers through the shared guard, and leaving it on would expose the
   state the operator chose to protect. Live-state consumers lose push updates in this mode: authenticated HTTP or
   MCP reads give current state but not the stream's change frames. Task 2.3 tracks authenticated WebSocket support
   through a SemEngine issue. With the token unset, the export starts as configured.
