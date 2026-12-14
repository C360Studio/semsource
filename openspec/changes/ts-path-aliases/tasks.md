# TypeScript imports through `$lib` and tsconfig `paths` resolve to the module file — tasks

## 0. Approval


## 1. Repro (each fails on main unless marked a guard)

- [x] 1.1 A `.ts` file calling a function imported from `$lib/…` under a `svelte.config.js` project gets the call edge
  to the function built against `src/lib/…`; a `.svelte` script block does the same.
- [x] 1.2 A `tsconfig.json` (with comments and a trailing comma) mapping `@app/*` to `src/app/*` under `baseUrl`
  resolves an `extends` target and a call; an exact pattern resolves; the longest matching prefix wins; a later
  target is tried when the first is missing.
- [x] 1.3 Guard: a `paths` target or a `$lib` root outside the source root, a missing target, a bare package and an
  unmatched alias stay unresolved (today's `external:` marker); no `svelte.config.*` means `$lib` stays unresolved.

## 2. Implementation

- [x] 2.1 Alias resolution in `source/ast/ts/imports.go` (`resolveTSModulePath`), with the config lookup memoized per
  parsed file.

## 3. Verification

- [x] 3.1 `task lint`, `go test ./...`, `task spec:check`, `scripts/ateam test-spec --base origin/main`.
- [x] 3.2 Overlay mutants (`scripts/ateam mutate`) of the new branches are each caught.
- [x] 3.3 A mini run of inventory set 2005 on a build of this change: I06 U1 found, wrong assertions unchanged;
  the PR records the build, command and result; the stack is torn down after.

## 4. Review round 1 (REQUEST CHANGES at efccde7)

- [x] 4.1 An absolute `baseUrl` or `paths` target is dropped, never rebased into the root.
- [x] 4.2 `paths` decode in declaration order; the first equally long wildcard prefix wins.
- [x] 4.3 `*` is substituted before the target is normalized; the probed path builds the ID.
- [x] 4.4 A target naming a source file is that file or nothing (no extension probing).

## 5. Review round 2 (REQUEST CHANGES at 1449fee)

- [x] 5.1 A `paths` target that is absolute after `*` substitution is skipped.
- [x] 5.2 `$lib` targets go through the same explicit-file check as `paths` targets.

## 6. Archive

- [ ] 6.1 Archive this change after the approving review record.
