# Trial a type-checked Go uses index built at ingest — tasks

## 0. Approval


## 1. Repro (each fails on main unless marked a guard)

- [x] 1.1 Fixture module under `source/ast/golang/testdata`: a constant used in a body, a function used as a value,
  a type built and returned in a body, and an implementer whose methods take `context.Context` and return a
  channel (premises `golang/parser.go:566-578`, `golang/implements.go:382-403`); expected edges are hand-listed
  literals.
- [x] 1.2 A hand `calls` edge the checker resolves elsewhere is dropped in a checked package (D3).
- [x] 1.3 Guard: a package with a type error publishes exactly its hand edges with provider `hand` while its sibling
  packages are checked; with `GOPROXY=off` and an empty `GOMODCACHE`, a module requiring an uncached external module
  falls back, logs once and the pass succeeds, while a self-contained module still checks (D5).
- [x] 1.4 Guard: no checked edge targets a local, parameter, field, builtin or unindexed module; entity IDs equal the
  hand pass's.
- [x] 1.5 Watch (D6, ast-source test): the two-file `type Client = A` to `type Client = B` retarget republishes the
  untouched `use` with `calls` to `B.Run` and asserts the `A.Run` edge is gone; a re-check that fails republishes
  both files with hand edges and provider `hand`, asserting no checked edge remains.
- [x] 1.6 The code lens walks `uses` for impact with role `used_by`; a constant seed lists its user and stays
  `complete: false` (`processor/code-context`).
- [x] 1.7 Notes (D4), literal expected strings: a `checked` and a `hand` Go function seed and a `checked` constant
  seed each carry `complete: false`, their provider sentence, the either-provider and stale-importer sentences and
  their kind's scoped sentences; no note says the index links only calls; a seed with no provider reads as hand.

## 2. Implementation

- [x] 2.1 `golang.org/x/tools/go/packages` dependency; a checker in `source/ast/golang` mapping uses to the hand
  pass's declarations by file, start line and name (D2), never rebuilding IDs.
- [x] 2.2 Fold checked edges into the pass's `ParseResult`s before publish in `processor/ast-source/component.go`
  (`walkPass` `:1126`, `handleWatchEvent` `:751`), with the load deadline and once-per-pass failure log (D1, D5).
- [x] 2.3 `code.relationship.uses` and the provider predicate in `source/ast/predicates.go`; lens edge in
  `source/fusion/lens/code/code.go`.
- [x] 2.5 Package-wide watch reconcile and failed-check restore through the existing publisher (D6).
- [x] 2.6 Provider-qualified notes in `processor/code-context/dependents.go`: seeds hydrated in the existing batch,
  hand sentences scoped, constant and variable rows, no row gaining completeness (D4).
- [x] 2.4 `Dockerfile` runtime stage on the builder's Go image with `GOTOOLCHAIN=local`; compose and deployment
  docs name the Go variables and the optional module-cache volume. No gate file is touched.

## 3. Verification

- [x] 3.1 `task lint`, `go test ./...`, `go test -race -tags=integration ./processor/ast-source/...
  ./processor/code-context/...`, `task spec:check`, `scripts/ateam test-spec --base origin/main`. At 6b35154 the
  integration tests ran in CI's `test-integration` (without `-race`); race ran on the unit tests locally and in CI.
  The integration tests were not run under `-race` locally, since they start NATS containers.
- [x] 3.2 Overlay mutants (`scripts/ateam mutate`) of the mapping and disagreement branches are each caught.
- [x] 3.3 Without a stack: run the checker over the `corpus-rel.sh` tree and report each of the 13 entries (I01 K1
  K2 K3 K5, I02 H1-H7, I04 E8 E11) found or why not, every emitted edge gopls v0.20.0 does not report, and the hand
  baseline beside the checked result with each correct hand edge the checker dropped (D3).
- [x] 3.4 On the owner's message (stack slot): seed time on the relationship corpus and image size, `main` against
  this build; offline boot; the set-2002 inventory regraded. Built images removed afterwards.
- [x] 3.5 The trial report in the PR says pass or fail, and what follows for #671, #702 and #703.
- [x] 3.6 Archive this change.
