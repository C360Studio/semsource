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
- **What actually starts.** The component manager builds every component in one snapshot of the configuration
  manager's effective config (SemEngine `service/component_manager.go:193-203`), and on an equal or older file version
  the retained bucket wins arbitration (`cmd/semsource/config_drift.go:22-55`, `cmd/semsource/run.go:163-196`). A
  retained `websocket-output`, or any component naming the `websocket` factory, is therefore built even when this
  boot's generated map (`run.go:590-594`) leaves it out. Every such build goes through the one factory registered at
  `run.go:339`; the registry is sealed after boot, so nothing is created at runtime (`component/registry.go:169-175`).
  An unknown factory refuses the boot (`component/registry.go:227`, `:295`). The output also streams a core NATS
  subject when configured (`output/websocket/websocket.go:196`), unauthenticated the same way.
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

**D2 — The WebSocket export does not start while the token is set, enforced at the factory (recommended; decision
ruled, enforcement revised on the approval judge's restart finding).** With the token set, `registerComponentFactories`
registers the `websocket` factory under SemEngine's own registration (name, schema, declared ports unchanged) with a
factory that builds the real component and wraps it: `Start` binds no listener, opens no subscription, and logs at
Warn once per instance that the export is off because it cannot check the token. Unset, the real factory is
registered. The generated map and the config bucket are untouched in both modes. Every WebSocket output the process
can run, from the file, retained configuration, or naming a subject, is built by that one factory, so the policy
holds wherever the composition came from. An issue on `C360Studio/semengine` asks for an auth seam (task 2.3).
- *D2-B: leave it on, documented open* — rejected (Open Question 2). *D2-C: refuse to boot unless the bind is
  loopback* — the compose and Caddy layouts need a non-loopback bind.
- *D2-D: leave `websocket-output` out of the generated map (previous draft)* — rejected: a retained configuration that
  wins an equal-version boot still carries it, and an unauthenticated listener starts.
- *D2-E: delete or disable it in the config bucket* — rejected: the write persists, so the export stays off after the
  token is unset. *D2-F: do not register the factory* — rejected: a retained component naming it refuses the boot.
- Premise to confirm before 2.2: the wrapper's health is not failed, so the component manager's health check
  (`service/component_manager.go:437`) stays green.
- Adopter seam: a `/ws` consumer on a token-protected instance gets connection refused and must query instead (graph
  query, MCP, GraphQL with the header): current state, no change frames. Unsetting the token restores the export on
  the next boot, retained state included.

**D3 — The UI profile is documented as unsupported with the token (recommended).** The browser sends no header,
so every API call through Caddy is refused.
- *D3-B: Caddy adds the header upstream.* The workbench keeps working, but `:3000` becomes an unguarded door to
  everything the token protects. Rejected for this change; #200 is the place for browser sign-in.

**D4 — Compose passes the token, and the healthcheck sends it.** Add `SEMSOURCE_API_TOKEN=${SEMSOURCE_API_TOKEN:-}`
to the semsource `environment`, and make the existing healthcheck a `CMD-SHELL` sending
`"Authorization: Bearer $$SEMSOURCE_API_TOKEN"` to `/source-manifest/status`: the doubled `$` stops compose
interpolating, so the container's shell expands the token, quoted, at probe time. Unset, the route is open and the
probe still passes.

## Risks / Trade-offs

- A deployment that set the token and reads status or GraphQL without it breaks on upgrade, by intent; the beta.12
  notes name it. `/health` stays open; it reports component names and states, not source content.
- Turning off `/ws` hides live updates for token users until SemEngine ships a seam.

## Migration Plan

No data migration and no entity ID change. Operators with the token set add the header to their clients; compose
users get enforcement they were told they had. Rollback is the previous image.

## Open Questions

None open; ruled on PR #511 by the judge (codex gpt-6.2-astra, high), relayed by the coordinator. Owner approval of
this document is pending (tasks 0.1).

1. **Decided at `ad622e8`: `/source-manifest/status` is guarded (D1; D1-C rejected).** It carries per-source progress
   and errors. Readiness consumers send the bearer header and keep waiting for `phase: "ready"`; `401` means a
   credential problem. Open probes cannot establish source readiness; graph-query consumers read readiness in the reply
   (ADR-109). Compose passes the token and sends it from the existing status healthcheck (D4).
2. **Decided at `ad622e8`: `/ws` is off while the token is set (D2; D2-B rejected),** reason logged at startup. Its
   listener cannot authenticate subscribers, and leaving it on exposes the state the operator chose to protect.
   Live-state consumers lose push updates; authenticated reads give current state, not change frames. Task 2.3 tracks
   authenticated WebSocket support upstream. Unset, the export starts as configured. The approval judge at `f529e89`
   kept this decision and required enforcement where outputs actually start, retained configuration included (D2).
