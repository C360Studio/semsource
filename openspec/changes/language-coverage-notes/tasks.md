# code_impact says what each language's index never links — tasks

## 0. Approval

- [ ] 0.1 Hold: OPEN-Q proposal awaits owner approval

## 1. Repro (each fails on main)

- [ ] 1.1 `processor/code-context` test per family (TS/JS/Svelte, Java, Python): every kind on a healthy and a failed
  read carries `complete: false` and its text; expected texts hand-written from the spec delta.

## 2. Implementation

- [ ] 2.1 Note constants and rows in `processor/code-context/dependents.go`; the table comment updated.
- [ ] 2.2 `openspec validate --all --strict`, `task verify`, `scripts/ateam test-spec --base origin/main`.

## 3. Archive

- [ ] 3.1 Archive the change after the approving review record.
