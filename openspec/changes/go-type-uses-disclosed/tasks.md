# Go type dependents disclose that functions using the type are not indexed — tasks

## 0. Approval

- [ ] 0.1 Owner (or judge) approves `proposal.md`, `design.md` and the spec delta.
  Hold: OPEN-Q proposal awaits owner approval

## 1. Repro (each fails on main unless marked a guard)

- [ ] 1.1 A healthy read of a Go struct seed with no dependent (the #637 shape) returns `complete` true and the
  type note; the same for a named type, and a failed read of a struct keeps the note with `complete` false.
  Premise: `seedNote` returns `""` for type `struct` and `type`.
- [ ] 1.2 A Go interface seed's note ends with "references in function signatures and bodies."
- [ ] 1.3 Guard: a Go constant, a TypeScript class or interface and a Python class seed carry no note (kills a
  mutant matching the type only, and one matching the language only); the function and method note is unchanged.
- [ ] 1.4 Guard: the note survives the MCP projection for a Go struct seed.

## 2. Implementation

- [ ] 2.1 `goTypeUseNote` constant and the `seedNote` case for `struct` and `type` (design D1, D2, D4).
- [ ] 2.2 The `goInterfaceNote` clause (design D3); exact-JSON oracles on interface seeds follow.

## 3. Verification

- [ ] 3.1 `task lint`, `go test ./...`, `go test -race -tags=integration ./processor/code-context/...
  ./processor/mcp-gateway/...`, `task spec:check`, `scripts/ateam test-spec --base origin/main`.
- [ ] 3.2 Overlay mutants (`scripts/ateam mutate`) of the new type case are each caught.

## 4. Archive

- [ ] 4.1 After the approving review record, move the change to `openspec/changes/archive/` in a document-only
  commit.
