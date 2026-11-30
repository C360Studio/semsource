## 0. Approval

- [x] 0.1 Owner approved 2026-11-30 in the Enjoy conversation; the Approved-by line was entered at their instruction (#329 precedent).

## 1. entitypub

- [ ] 1.1 Test first: publishers stopped in sequence under one cutoff all return by it (D1); a publisher with an earlier loss stops cleanly (D4); a blocked `Send` returns on cancel and counts no drop (D2).
- [ ] 1.2 `WithFlushCutoff`, the cutoff bound in `Stop`, removal of the half rule (D1); `Send(ctx, …)` (D2); the Stop loss baseline (D4).
- [ ] 1.3 `run.go` marks the stop context with the shared cutoff (D1).

## 2. Sources and supersession

- [ ] 2.1 All `Send` callers pass their context; ast, doc and cfgfile publish loops check `ctx.Err()` per entity (D2).
- [ ] 2.2 Test first: an ast source cancelled mid-seed against a refusing transport stops its publisher before the cutoff and reports undelivered entities (D3).
- [ ] 2.3 Nine sources and supersession: no early return before `publisher.Stop` (D3).

## 3. Verify

- [ ] 3.1 `task verify`; `go test -race -count=1 -tags=integration ./processor/... ./internal/...`; `go test -tags=e2e ./test/e2e/`.
- [ ] 3.2 Post the image for the mini re-measure on #481 (stop mid-reseed: exit within the 30 s budget, later components stop cleanly).
