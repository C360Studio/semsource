# A code miss does not suggest a name that only removed code carries — tasks

## 0. Approval

- [x] 0.1 Proposal approved by judge.

## 1. Repro (each fails on main unless marked a guard)

- [x] 1.1 Served through the code component (`code_context`, `code_callers`, `code_callees`, `code_impact`), a
  miss on a name whose only exact match is marked `symbol_removed` suggests the live case variant and not the
  removed name (the #606 shape): `did_you_mean` is exactly `["InvalidQueryRequest"]`.
- [x] 1.2 A name whose matches are one removed and one live entity stays suggested; a name carried only by a
  `path_missing` (deleted file) entity stays suggested (guard).
- [x] 1.3 Under a request repository, a name live only in another repository is dropped; without a repository it
  stays (guard).
- [x] 1.4 A failed hydration while checking suggestions leaves `did_you_mean` empty and the reply still a miss.
- [x] 1.5 Served through the code component, with a live module entity titled `github.com/c360studio/semsource`
  and no file at that path, `code_context {"query": "github.com/c360studio/SemSource"}` is a miss whose
  `did_you_mean` omits the module title (a path-routed candidate). A handle candidate and a whitespace (nl)
  candidate are omitted too, and the missed spelling itself is never re-suggested.
- [x] 1.6 Guard: `search` on the code lens keeps the removed name in its suggestions.

## 2. Implementation

- [x] 2.1 `exactSeedClient.Names`: ask the wrapped client; skip the trimmed query's own spelling; omit a candidate
  the code lens routes as a path, handle or natural-language query (`code.New().ResolveMode`, `code.IsHandle`);
  keep each remaining candidate an exact symbol `Resolve` (limit 1, the request's repository from the context)
  finds a seed for; return any read error.

## 3. Verification

- [x] 3.1 `task lint`, `go test ./...`, `go test -race -tags=integration ./processor/code-context/...`,
  `task spec:check`, `scripts/ateam test-spec --base origin/main`.
- [x] 3.2 Overlay mutants (`scripts/ateam mutate`) of `exactSeedClient.Names` are each caught, except `Limit: 1`
  to `0`, a survivor that changes only how many entities a check reads, not the reply.

## 4. Archive

- [ ] 4.1 After the approving review record, move the change to `openspec/changes/archive/` in a document-only
  commit.
