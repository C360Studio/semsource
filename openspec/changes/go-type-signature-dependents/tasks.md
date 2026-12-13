# A type's dependents include its methods — tasks

## 0. Approval

- [ ] 0.1 Owner (or judge) approves `proposal.md`, `design.md` and the spec delta, narrowed to the receiver walk
  on the owner's ruling "#655: option C".
  Hold: OPEN-Q proposal awaits owner approval

## 1. Repro (each fails on main unless marked a guard)

- [ ] 1.1 Engine-level (`source/fusion/lens/code/code_test.go`, pattern of `:135`): a Go struct and a Python class,
  each with a method (`receiver_of`), a parameter user and a returning function; the closure counts only the
  method and relations list only `receiver_of`.
- [ ] 1.2 Guard: containment stays out of impact (`TestCodeLens_ImpactExcludesContainment` unchanged).
- [ ] 1.3 Parser-to-dependents (`processor/code-context/signature_dependents_test.go`): Go source with a struct
  `T`, `func F() *T`, `func G(a, b T)`, `func (t *T) M()`, `func Identity[T any](v T) T` and
  `func (b Box[T]) Echo(v T) T`, parsed by the Go parser: `listDependents` on `T` lists `receiver_of:M` beside the
  existing `referenced_by` entry and no `parameter_of` or `returned_by` entry; the interface `I` gets none from
  `P(i I)`.
- [ ] 1.4 The type note test (`dependents_test.go:744`) asserts the new sentence; the interface note test keeps the
  current sentence; #670's `complete: false` assertions keep passing.

## 2. Implementation

- [ ] 2.1 Remove the `parameter` and `returns` specs from `source/fusion/lens/code/code.go`, keep `receiver`, and
  update the `Edges` doc comment.
- [ ] 2.2 `goTypeUseNote` in `processor/code-context/dependents.go` (D4); `goInterfaceNote` unchanged.
- [ ] 2.3 Remove `scripts/scorecard/results/rel-655-inventory.json` and `rel-655-compose.yml`: they record a build
  that walked `returns`, which this change no longer does.

## 3. Verification

- [ ] 3.1 `task lint` (exit code checked), `go test ./...`, `go test -race -tags=integration
  ./processor/code-context/... ./processor/mcp-gateway/... ./source/fusion/... ./internal/governance/...`,
  `task spec:check`, `scripts/ateam test-spec --base origin/main`.
- [ ] 3.2 Overlay mutants (`scripts/ateam mutate`): dropping the receiver spec, and adding back a `parameter` or a
  `returns` spec, are each caught.
- [x] 3.3 Count check, no stack: the receiver column of the per-language table on PR #691 (comment 7671449094).
- [x] 3.4 `ROADMAP.md:407` stays as written (dated beta.16 release entry; Known Limits does not quote the note).

## 4. Archive

- [ ] 4.1 After the approving review record, move the change to `openspec/changes/archive/` in a document-only
  commit.
