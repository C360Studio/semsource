# code_impact notes follow #852 and #853 — tasks

## 1. Repro

- [x] 1.1 Literal tests for the two texts; a Svelte two-file fixture through the parser into impact (fails on main:
  the note says no use is linked while `App` is listed).

## 2. Implementation

- [x] 2.1 `svelteComponentNote` and `scriptHierarchyNote` in `processor/code-context/dependents.go` from the spec
  text; `openspec validate --all --strict`, `task verify`, `scripts/ateam test-spec --base origin/main`.

## 3. Review round 1 (REQUEST CHANGES at 98f0fdd4)

- [x] 3.1 The component text says the specifier itself must end in .svelte, relative or through $lib or
  tsconfig/jsconfig paths; the reviewer's jsconfig wildcard and `@button` alias examples run through impact.

## 4. Archive

- [x] 4.1 Archive the change after the approving review record.
