# TypeScript imports through `$lib` and tsconfig `paths` resolve to the module file — tasks

## 0. Approval

- [ ] 0.1 Hold: OPEN-Q proposal awaits owner approval

## 1. Repro (each fails on main unless marked a guard)

- [ ] 1.1 A `.ts` file calling a function imported from `$lib/…` under a `svelte.config.js` project gets the call edge
  to the function built against `src/lib/…`; a `.svelte` script block does the same.
- [ ] 1.2 A `tsconfig.json` (with comments and a trailing comma) mapping `@app/*` to `src/app/*` under `baseUrl`
  resolves an `extends` target and a call; an exact pattern resolves; the longest matching prefix wins; a later
  target is tried when the first is missing.
- [ ] 1.3 Guard: a `paths` target or a `$lib` root outside the source root, a missing target, a bare package and an
  unmatched alias stay unresolved (today's `external:` marker); no `svelte.config.*` means `$lib` stays unresolved.

## 2. Implementation

- [ ] 2.1 Alias resolution in `source/ast/ts/imports.go` (`resolveTSModulePath`), with the config lookup memoized per
  parsed file.

## 3. Verification

- [ ] 3.1 `task lint`, `go test ./...`, `task spec:check`, `scripts/ateam test-spec --base origin/main`.
- [ ] 3.2 Overlay mutants (`scripts/ateam mutate`) of the new branches are each caught.
- [ ] 3.3 A mini run of inventory set 2005 on a build of this change: I06 U1 found, wrong assertions unchanged;
  the PR records the build, command and result; the stack is torn down after.

## 4. Archive

- [ ] 4.1 Archive this change after the approving review record.
