Every new or modified test carries a `// spec:` citation of the requirement it proves and asserts literal expected
values (a status code, a header string, a path), never a value computed by the code under test.

## 0. Approval

- [ ] 0.1 Owner approves `proposal.md` and `design.md`. Hold: OPEN-Q proposal awaits owner approval

## 1. The guard (D1)

- [ ] 1.1 Test first: a table test of the guard with the token `probe-token`. Premise: no guard exists; the response shape to match is `processor/mcp-gateway/component.go:171-181`. Check: `go test -run TestAPITokenGuard ./cmd/semsource/` — no header, `Bearer wrong` and `Basic probe-token` on `/code-context/search`, `/source-manifest/sources`, `/graph-gateway/graphql` and an unregistered `/not-a-route` each give `401` with `WWW-Authenticate: Bearer` and the inner handler not called; `Bearer probe-token` reaches it; `/health`, `/healthz`, `/readyz` reach it with no header; `/healthz/x` and `/source-manifest/health` give `401`; with the token empty every case reaches it.
- [ ] 1.2 Implement the guard in `cmd/semsource` and install it in `createServiceManager` before it returns, when the token is non-empty. Premise: `cmd/semsource/run.go:415-452`, seam `service/service_manager_http.go:44-56`. Check: 1.1 passes; `go build ./...`.
- [ ] 1.3 Black-box test: the e2e harness boots the binary with `SEMSOURCE_API_TOKEN=probe-token`. Premise: `test/e2e/e2e_test.go` boots the binary. Check: `go test -tags=e2e -run TestE2E_APITokenGuardsEveryRoute ./test/e2e/` — `GET /source-manifest/sources` and `GET /source-manifest/status` give `401` without the header and `200` with it; `GET /healthz` gives `200` without it.

## 2. WebSocket (D2)

- [ ] 2.1 Test first: the composed component set with and without the token. Premise: `cmd/semsource/run.go:590-594`. Check: a test over the components map finds no `websocket-output` key with the token set and finds it with the token empty.
- [ ] 2.2 Implement: skip `websocket-output` and log the reason at Warn at startup when the token is set. Check: 2.1 passes, and the test's captured log holds one Warn record naming the token.
- [ ] 2.3 File the SemEngine issue that tracks authenticated WebSocket support (rule 2: mechanism, `output/websocket/doc.go:13-15` and `websocket.go:118-119`, reproduction, this workaround) and put a `// shortcut:` naming it on the skip.

## 3. Compose (D4)

- [ ] 3.1 Pass `SEMSOURCE_API_TOKEN` into the semsource container and send it from the healthcheck. Premise: `docker-compose.yml:54-56`, `:68-80`. Check: `docker compose config` shows the variable in the semsource environment and the healthcheck still targets `/source-manifest/status`; with the token set, the stack's semsource container reaches `healthy` and `curl -s -o /dev/null -w '%{http_code}' localhost:8080/source-manifest/sources` prints `401`.

## 4. Docs (D1–D3)

- [ ] 4.1 `docs/integration/mcp-quickstart.md` §3 lists what the token covers and what stays open (the three probe paths, metrics, pprof when set), says `/ws` is off and the UI profile unsupported with the token. The beta.12 adoption note and ROADMAP name the breaking change. Check: `grep -n 'healthz\|readyz\|/ws' docs/integration/mcp-quickstart.md`.

## 5. Verify and land

- [ ] 5.1 `task lint`, `go test ./...`, `go test -tags=integration ./...`, `task spec:check`, `ateam test-spec`.
- [ ] 5.2 Archive the change after the approving review record.
