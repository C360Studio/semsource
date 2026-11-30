Every new or modified test carries a `// spec:` citation of the requirement it proves and asserts literal expected
values (a status code, a header string, a path), never a value computed by the code under test.

## 0. Approval

- [x] 0.1 Judge approved `proposal.md` and `design.md` at `sha256:c4707c954b16`.

## 1. The guard (D1)

- [x] 1.1 Test first: a table test of the guard with the token `probe-token`. Premise: no guard exists; the response shape to match is `processor/mcp-gateway/component.go:171-181`. Check: `go test -run TestAPITokenGuard ./cmd/semsource/` — no header, `Bearer wrong` and `Basic probe-token` on `/code-context/search`, `/source-manifest/sources`, `/graph-gateway/graphql` and an unregistered `/not-a-route` each give `401` with `WWW-Authenticate: Bearer` and the inner handler not called; `Bearer probe-token` reaches it; `/health`, `/healthz`, `/readyz` reach it with no header; `/healthz/x` and `/source-manifest/health` give `401`; with the token empty every case reaches it.
- [x] 1.2 Implement the guard in `cmd/semsource` and install it in `createServiceManager` before it returns, when the token is non-empty. Premise: `cmd/semsource/run.go:415-452`, seam `service/service_manager_http.go:44-56`. Check: 1.1 passes; `go build ./...`. Done: installed unconditionally; with the token empty the guard returns the handler unchanged.
- [x] 1.3 Black-box test: the e2e harness boots the binary with `SEMSOURCE_API_TOKEN=probe-token`. Premise: `test/e2e/e2e_test.go` boots the binary. Check: `go test -tags=e2e -run TestE2E_APITokenGuardsEveryRoute ./test/e2e/` — `GET /source-manifest/sources` and `GET /source-manifest/status` give `401` without the header and `200` with it; `GET /healthz` gives `200` without it.

## 2. WebSocket (D2)

- [x] 2.1 Test first: the registered `websocket` factory with and without the token. Premise: the factory is registered at `cmd/semsource/run.go:339`; every WebSocket output, from the file or retained configuration, is built through it (design Context, "What actually starts"). Check: a test registers the factories with the token `probe-token`, creates a component from that factory with a config binding `127.0.0.1:<free port>` and an applied-state input, calls `Initialize` and `Start`, and finds the port free (a `net.Listen` on it succeeds), one Warn record whose message names `SEMSOURCE_API_TOKEN`, and a health that is not failed; with the token empty, `Start` binds the port (the same `net.Listen` fails). A second case configures a core NATS subject and finds no subscription opened.
- [x] 2.2 Implement: with the token set, register the `websocket` factory under SemEngine's registration with a factory that wraps the built component so `Start` binds nothing, opens nothing and logs the reason; with the token unset, register the real one. Leave the generated map (`run.go:590-594`) unchanged. Confirm the design's health premise first. Check: 2.1 passes; `go build ./...`. Done: the real factory is reached through a private registry (`ListFactories` hides it), whose admission repeats the port parity check; health premise confirmed: the component manager flags only `StateFailed` records.
- [x] 2.3 File the SemEngine issue that tracks authenticated WebSocket support (rule 2: mechanism, `output/websocket/doc.go:13-15` and `websocket.go:118-119`, reproduction, this workaround) and put a `// shortcut:` naming it on the wrapper. Filed C360Studio/semengine#822.
- [x] 2.4 Acceptance, black-box: the e2e harness boots the binary with the export enabled and no token, stops it, and restarts it against the same NATS storage and the same configuration version with `SEMSOURCE_API_TOKEN=probe-token`; then restarts once more with the token unset. Premise: `test/e2e/discovery_restart_test.go:135` restarts the binary over one store. Check: `go test -tags=e2e -run TestE2E_APITokenTurnsOffTheRetainedWebSocketExport ./test/e2e/` — after the first boot a dial of the WebSocket port connects; after the token restart (same configuration file, so its version is unchanged and the retained configuration still carries `websocket-output`) `GET /source-manifest/status` gives `401` without the header and `200` with it, and a dial of the WebSocket port is refused; after the unset restart the dial connects again.

## 3. Compose (D4)

- [x] 3.1 Pass `SEMSOURCE_API_TOKEN` into the semsource container and send it from the healthcheck. Premise: `docker-compose.yml:54-56`, `:68-80`. Check: `docker compose config` shows the variable in the semsource environment and a healthcheck that still targets `/source-manifest/status` with the literal `$SEMSOURCE_API_TOKEN` (expanded in the container, not by compose); with the token set, the stack's semsource container reaches `healthy` and `curl -s -o /dev/null -w '%{http_code}' localhost:8080/source-manifest/sources` prints `401`. Done on an isolated project (ports 28080/24222/28222): `healthy` with the token, `401` without the header and `200` with it, the old headerless probe answered `401`; recreated without the token, `healthy` and `200`.

## 4. Docs (D1–D3)

- [x] 4.1 `docs/integration/mcp-quickstart.md` §3 lists what the token covers and what stays open (the three probe paths, metrics, pprof when set), says `/ws` is off and the UI profile unsupported with the token. The beta.12 adoption note and ROADMAP name the breaking change. Check: `grep -n 'healthz\|readyz\|/ws' docs/integration/mcp-quickstart.md`.

## 5. Verify and land

- [x] 5.1 `task lint`, `go test ./...`, `go test -tags=integration ./...`, `task spec:check`, `ateam test-spec`. Done at `0429ed9`: all pass, plus `task verify`, `task ui:image:release:test` and the CI e2e-local set with the two new tests.
## 6. Review round 1 (REQUEST CHANGES at `f33e335`)

- [x] 6.1 The compose smokes get an explicit credential policy. Premise: Compose now forwards `SEMSOURCE_API_TOKEN` from the shell or `.env` (`docker-compose.yml:60`) and `scripts/core-profile-smoke.sh:170` and every later request send no header. Done: `scripts/core-profile-smoke.sh` and `scripts/ui-profile-smoke.sh` export an empty token, which outranks the shell and `.env` (`docker compose config` renders `""` with `SEMSOURCE_API_TOKEN=from-dotenv` in `.env`). Check: `./scripts/core-profile-smoke.sh` with a disposable `SEMSOURCE_API_TOKEN` in the parent environment, and without one; `task ui:image:release:test`.
- [x] 6.2 The token e2e tests register the child's idempotent stop as cleanup at launch, before any readiness wait, and NATS teardown as cleanup first, so it runs last. Check: an overlay forcing `t.Fatal` in place of the first readiness wait leaves no `semsource run` process and no e2e NATS container; the unmodified tests pass.

## 7. Review round 2 (REQUEST CHANGES at `1b85d94`)

- [x] 7.1 The smokes clear the token only for their generated fixture. Premise: `scripts/core-profile-smoke.sh:104` and `scripts/ui-profile-smoke.sh:89` cleared it for a caller's `SEMSOURCE_SMOKE_WORKSPACE` too, whose tree the published ports then served unauthenticated. Done: with a caller's workspace and a token Compose would use (shell or `.env`, read from `docker compose config --format json`), both refuse before startup. Check: core and ui smokes with a disposable shell token and with a `.env` token, each with a temporary custom workspace, exit 1 with the refusal and leave no container; renders show `""` for the fixture path over a `.env` and shell token, and no refusal for a custom workspace without a token; `task ui:image:release:test`.

- [x] 5.2 Archive the change after the approving review record (APPROVE at `6dd4b55`).
