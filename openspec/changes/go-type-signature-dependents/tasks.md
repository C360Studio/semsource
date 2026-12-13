# A type's dependents include functions that take, return or receive it — tasks

## 0. Approval

- [ ] 0.1 Owner (or judge) approves `proposal.md`, `design.md` and the spec delta, rebased on #670 and #711.
  Hold: OPEN-Q proposal awaits owner approval

## 1. Repro (each fails on main unless marked a guard)

- [x] 1.1 Engine-level (`source/fusion/lens/code/code_test.go`, pattern of `:135`): a Go struct with a parameter
  user (two parameters of the type), a returning function and a method; its closure counts 3 and relations list
  `parameter_of` once, `returned_by` and `receiver_of`. A Python class with a method and a returning function
  gives `receiver_of` and `returned_by`.
- [x] 1.2 Guard: a function whose only parameter targets `builtin:int` adds no dependent and no dangling node;
  containment stays out of impact (`TestCodeLens_ImpactExcludesContainment` unchanged).
- [x] 1.3 Parser-to-dependents (`processor/code-context/dependents_test.go`): Go source with `func F() T`,
  `func G(a, b T)` and `func (t *T) M()` parsed by the Go parser yields edges whose targets equal `T`'s entity ID,
  and `listDependents` lists F, G (once) and M with the new roles; a pre-existing `referenced_by` entry is
  unchanged.
- [x] 1.4 The type note test (`dependents_test.go:744`) asserts the new sentence; the interface note test keeps the
  current sentence; #670's `complete: false` assertions keep passing.
- [x] 1.5 Guard: `func F(xs ...I)` and `func G(m map[string]I)` give `I` no `parameter_of` dependent (the
  interface note's signature clause stays true).

## 2. Implementation

- [x] 2.1 Three edge specs in `source/fusion/lens/code/code.go:99-117` and the `Edges` doc comment.
- [x] 2.2 `goTypeUseNote` in `processor/code-context/dependents.go:187-189` (D4); `goInterfaceNote` unchanged.
- [x] 2.3 Rebase the requirement text on #670 if it has merged first; otherwise merge `main` once it does. (Merged
  `main` at `8cf9331`, which carries #670 and #711.)

## 3. Verification

- [x] 3.1 `task lint` (exit code checked), `go test ./...`, `go test -race -tags=integration
  ./processor/code-context/... ./processor/mcp-gateway/... ./source/fusion/... ./internal/governance/...`,
  `task spec:check`, `scripts/ateam test-spec --base origin/main`.
- [x] 3.2 Overlay mutants (`scripts/ateam mutate`) dropping each new edge spec are each caught.
- [x] 3.3 Count check, no stack: parse semsource (Go, TS), one Java and one Python corpus from the scorecard
  corpora with the repository's parsers, and record per language the number of new resolved dependent edges by
  role and the largest per-seed increase in direct dependents; the command and table go in the PR.
- [ ] 3.4 Run the existing ManifestPayload inventory (`scripts/scorecard/inventory.sh`) at the inventory pin
  against a build containing #655, once this machine's stack slot is free; record the build, command and the
  unchanged grader result (`scripts/scorecard/inventory-grade.jq`) showing K1 found by SemSource in the PR. #674
  stays the full release regrade.
- [x] 3.5 `ROADMAP.md:407`'s description of the type note is updated if it quotes the old sentence. (It sits in the
  dated beta.16 release entry, so it stays as written; Known Limits does not quote it.)

## 4. Archive

- [ ] 4.1 After the approving review record, move the change to `openspec/changes/archive/` in a document-only
  commit.
