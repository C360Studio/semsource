# Go calls into another indexed repository link to that repository's symbol

Approved-by:
Judged-by: codex (gpt-6.2-astra, high) sha256:b0a3376d5461

Track: design. It adds Requirements to `code-call-graph` and `fusion-gateway` and modifies two, and it touches
the AST source's parse path and lifecycle. It replaces the note-only `code-impact-cross-repository-disclosed`
draft: the owner ruled on 2026-12-06 to link these callers, not only disclose them (PR #587), which pulled #581
into milestone J. This revision answers the judge's No at `sha256:86fc4f03c651` (PR #587, comment 7461335822).

## Why

#576 was found in the beta.13 dogfood trial on the mini (2026-12-05). `code_impact` on semengine's
`(*natsclient.Client).SubscribeForRequests` lists nine callers, all in semengine, with `complete: true`. semsource
is indexed on the same instance and calls it (`c.client.SubscribeForRequests(…)` at
`processor/code-context/component.go:283`), but that caller is not listed. The Go resolver only follows imports
inside the caller's own module. A call into another module stays an `external:` marker, and a method on another
module's type gets no edge at all, even when that module is indexed on the same instance.

## What Changes

- Each Go path publishes, after each successful full index, a read-only snapshot of the declarations it admitted:
  its module path, package names, unique functions, fields and methods, with the IDs it already published.
- When a caller's import path is served by exactly one other Go path of the same deployment, function and method
  calls the resolver confirms emit the caller's own `calls` edge to the ID in that snapshot. This includes field
  chains and #577's typed locals.
- In `code_impact`, a caller from another repository carries `"linked_by": "import_path_and_symbol"`: it was linked
  by import path and symbol name, not by the version the caller pins.
- A call to a symbol the snapshot does not hold gets no edge, exactly as an unresolved in-repo call does. This
  covers an absent symbol, an unpublished, folded, competing or non-unique declaration, and an unserved module.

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

## Non-goals

- Type references, implements, embeds and extends edges across repositories; TypeScript, Python, Java, C/C++.
- Honouring `go.mod` `require`/`replace` versions, or indexing a second version of a module.
- Nested modules inside the other repository: only its root `go.mod` module path is served.
- Call-site line numbers on `code_impact` entries. A dependent's `line` stays its declaration start.

## Consumers

SemTeams and SemDragon agents use this through `code_impact`. #544 DoD 3 re-checks the `SubscribeForRequests` call
on the mini: semsource's `(*Component).subscribeVerb`, declared at `processor/code-context/component.go:281`,
which contains the call at line 283.
