# Go calls into another indexed repository link to that repository's symbol

Approved-by:
Judged-by: codex (gpt-6.2-astra, high) sha256:64aeabb4be30

Track: design (adds and modifies `code-call-graph` and `fusion-gateway` Requirements; AST parse path and lifecycle).
Owner ruling 2026-12-06: link these callers (PR #587). Revised to design.md's round-limit read after review round 3.

## Why

#576 (beta.13 dogfood, 2026-12-05): `code_impact` on semengine's `(*natsclient.Client).SubscribeForRequests` lists
nine semengine callers with `complete: true`, but not semsource's call at `processor/code-context/component.go:283`,
indexed on the same instance. The Go resolver follows imports only inside the caller's own module: a call into
another module stays `external:`, and a method on another module's type gets no edge.

## What Changes

- Each Go path publishes, after each successful full index, a read-only snapshot of the declarations it admitted:
  its module path, package names, unique functions, fields and methods, with the IDs it already published.
- When a caller's import path is served by exactly one other Go path of the same deployment, function and method
  calls the resolver confirms emit the caller's own `calls` edge to the ID in that snapshot. This includes field
  chains and #577's typed locals.
- In `code_impact`, a caller from another repository carries `"linked_by": "import_path_and_symbol"`.
- A call to a symbol the snapshot does not hold (absent, unpublished, folded, competing or non-unique, or in an
  unserved module) gets no edge, exactly as an unresolved in-repo call does.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **The caller emits its edge to the ID the other repository already published.** There is no second ID
  builder, no alias and no new writer. A package function links only when it is declared exactly once.
- **Repositories share snapshots of what they indexed, not their checkouts.** A repository added while running
  is linked once it has indexed. A frozen repository whose checkout later changes stays linked to what it indexed.
- **Go calls only.** Type references, implements and embeds across repositories, and other languages, stay
  unlinked in this change. A follow-up issue tracks them.
- **Version mismatch is accepted and labelled, not checked.** A caller pinned to an older semengine links to
  today's indexed symbol of the same name, and `linked_by` says so. A caller reconciles on its first full pass
  after the other repository's index changes. A one-shot caller keeps its seed result.
- **A snapshot is built only from its own pass's results (R1-A).** A watch event never changes or blocks it, and
  nothing is kept per file once the pass ends.
- **The module a repository serves is read from its root `go.mod` once per pass (R2-A).** No cache decides it. A
  root with a module but no linkable code still counts as an owner, so two checkouts of one module link neither.
- **A generated file published as a file only supplies nothing (R3-A); its package's other files still link.**
- **A call goes to another checkout only when the caller's own module has no package there.** Before attributing a
  call to another checkout, establish that the calling file's own module has no package at that import. Use the root
  module claim already read for this pass when the file belongs to the root module. A stale local-cache miss alone
  cannot authorize a peer edge, including on a watch parse. Keep the existing cache for local resolution and track
  its residual staleness in its own issue.

## Non-goals

- Type references, implements, embeds and extends edges across repositories; TypeScript, Python, Java, C/C++.
- Honouring `go.mod` `require`/`replace` versions, or indexing a second version of a module.
- Nested modules inside the other repository (only its root module is served); call-site lines on `code_impact`.

## Consumers

SemTeams and SemDragon agents use this through `code_impact`. #544 DoD 3 re-checks on the mini that semsource's
`(*Component).subscribeVerb` (`processor/code-context/component.go:281`, call at 283) is listed.
