# TypeScript, JavaScript and Svelte string literals are findable by exact match — tasks

## 0. Approval

- [ ] 0.1 Hold: OPEN-Q proposal awaits owner approval

## 1. Repro (each fails on main unless marked a guard)

- [ ] 1.1 `source/ast/ts` test: function, arrow const, method vs class (field initializer on the class, method body
  on the method), interface/type literal types and quoted keys, enum, destructuring (`let { endpoint = "/runs", title = "Runs" } =
  props()`: `endpoint` holds `/runs` and not `Runs`, `title` holds `Runs` and not `/runs`), template with and without
  `${}`, escapes (`\n`, `\'`, `\u{1F600}`, `\x41`), dedupe and the 64/200 bounds, top-level call on the file entity,
  import specifier absent; expected values hand-written.
- [ ] 1.2 `source/ast/svelte` test: a script function, a const, and a top-level `onMount(() => fetch("/x"))` on the
  component; `let { endpoint = "/runs", title = "Runs" } = $props()` with `endpoint` holding `/runs` and not `Runs`,
  `title` holding `Runs` and not `/runs`; `lang="ts"` and plain script.
- [ ] 1.3 `processor/code-context` guard: a TypeScript holder is seeded like a Go holder (existing decorator, new
  fixture language).

## 2. Implementation

- [ ] 2.1 `source/ast/ts/literals.go` (D1, D2); `SetLiterals` calls in the TS extractors and `ParseFile` (D3).
- [ ] 2.2 The same calls in the Svelte extractors and `populateEntities`.
- [ ] 2.3 `code_search` tool text (D4); spec deltas; `openspec validate --all --strict`, `task lint` (exit code),
  `go test ./...`, `go test -tags=integration` for the touched packages.

## 3. Measurement (mini; only after the owner allows a full stack)

- [ ] 3.1 On the rel corpus with this branch: busiest partition's holders and lookup time for `/graph/triples`,
  `agent.run.approval-pending`, `/flowbuilder/flows` and a common value, five runs each; stop and report if the
  slowest is not well inside 5 s.
- [ ] 3.2 Inventory I07/I08 regraded: the UI entries found, 0 wrong, no entry lost; result on the PR.

## 4. Archive

- [ ] 4.1 Archive the change after the approving review record.
