# Trial a type-checked Go uses index built at ingest — tasks

## 0. Approval

- [ ] 0.1 Hold: OPEN-Q proposal awaits owner approval

## 1. Repro (each fails on main unless marked a guard)

- [ ] 1.1 Fixture module under `source/ast/golang/testdata`: a constant used in a body, a function used as a value,
  a type built and returned in a body, and an implementer whose methods take `context.Context` and return a
  channel (premises `golang/parser.go:566-578`, `golang/implements.go:382-403`); expected edges are hand-listed
  literals.
- [ ] 1.2 A hand `calls` edge the checker resolves elsewhere is dropped in a checked package (D3).
- [ ] 1.3 Guard: a package with a type error, and a module that cannot load (`GOFLAGS=-mod=mod`, `GOPROXY=off`, empty
  `GOMODCACHE`), publish exactly today's edges and the pass succeeds.
- [ ] 1.4 Guard: no checked edge targets a local, parameter, field, builtin or unindexed module; entity IDs equal the
  hand pass's.
- [ ] 1.5 A watch edit adding a use republishes the file with the new `uses` edge (ast-source test).
- [ ] 1.6 The code lens walks `uses` for impact with role `used_by`; a constant seed lists its user and stays
  `complete: false` (`processor/code-context`).

## 2. Implementation

- [ ] 2.1 `golang.org/x/tools/go/packages` dependency; a checker in `source/ast/golang` mapping uses to the hand
  pass's declarations by file, start line and name (D2), never rebuilding IDs.
- [ ] 2.2 Fold checked edges into the pass's `ParseResult`s before publish in `processor/ast-source/component.go`
  (`walkPass` `:1126`, `handleWatchEvent` `:751`), with the load deadline and once-per-pass failure log (D1, D5).
- [ ] 2.3 `code.relationship.uses` in `source/ast/predicates.go`; lens edge in `source/fusion/lens/code/code.go`.
- [ ] 2.4 `Dockerfile` runtime stage on the builder's Go image with `GOTOOLCHAIN=local`; compose and deployment
  docs name the Go variables and the optional module-cache volume. No gate file is touched.

## 3. Verification

- [ ] 3.1 `task lint`, `go test ./...`, `go test -race -tags=integration ./processor/ast-source/...
  ./processor/code-context/...`, `task spec:check`, `scripts/ateam test-spec --base origin/main`.
- [ ] 3.2 Overlay mutants (`scripts/ateam mutate`) of the mapping and disagreement branches are each caught.
- [ ] 3.3 Without a stack: run the checker over the `corpus-rel.sh` tree and report each of the 13 entries (I01 K1
  K2 K3 K5, I02 H1-H7, I04 E8 E11) found or why not, and every emitted edge gopls v0.20.0 does not report.
- [ ] 3.4 On the owner's message (stack slot): seed time on the relationship corpus and image size, `main` against
  this build; offline boot; the set-2002 inventory regraded. Built images removed afterwards.
- [ ] 3.5 The trial report in the PR says pass or fail, and what follows for #671, #702 and #703.
- [ ] 3.6 Archive this change.
