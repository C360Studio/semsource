# Go calls into another indexed repository link to that repository's symbol

Approved-by:

Track: design (adds Requirements to `code-call-graph` and `fusion-gateway`, modifies one; touches the AST
source's parse path). Replaces the note-only `code-impact-cross-repository-disclosed` draft: the owner ruled on
2026-12-06 to link these callers, not only disclose them (PR #587), pulling #581 into milestone J.

## Why

#576, found in the beta.13 dogfood trial on the mini (2026-12-05): `code_impact` on semengine's
`(*natsclient.Client).SubscribeForRequests` lists nine callers, all in semengine, with `complete: true`. semsource
is indexed on the same instance and calls it (`processor/code-context/component.go:283`,
`c.client.SubscribeForRequests(…)`); none is listed. The Go resolver only follows imports inside the caller's own
module: a call into another module stays an `external:` marker, and a method on another module's type gets no
edge at all, even when that module is indexed on the same instance.

## What Changes

- When a Go import path falls inside the root module of another repository indexed on the same instance, the
  resolver reads that repository's checkout as it reads an in-repo package. A function call or a method call the
  resolver already confirms (typed receivers, parameters and field chains) then gets a `calls` edge to the entity
  ID that repository mints for the symbol, under that repository's own walk and publish rules.
- The link is by import path and symbol name against the indexed checkout, not the version the caller pins. Each
  such dependent in `code_impact` carries `"linked_by": "import_path_and_symbol"`.
- A call to a symbol the indexed checkout does not declare (or declares only where that repository publishes
  nothing) gets no edge, exactly as an unresolved in-repo call; it is not listed anywhere.
- A repository added or changed while running is picked up at the caller's next full reindex (default 60 s).

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Links resolve at parse time against the other checkout on disk.** No new component and no second writer:
  the caller's own source publishes the edge, so it is retracted and refreshed with the caller's file.
- **Repositories find each other through the running AST sources, not a boot list.** A repository added from
  the workbench is linked within one reindex interval, without a restart.
- **Go calls only.** Type references, implements and embeds across repositories, and other languages, stay
  unlinked in this change; a follow-up issue tracks them.
- **Version mismatch is accepted and labelled, not checked.** A caller pinned to an older semengine links to
  today's indexed symbol of the same name; `linked_by` says so, and a symbol since removed simply has no edge.

## Non-goals

- Type references, implements, embeds and extends edges across repositories; TypeScript, Python, Java, C/C++.
- Honouring `go.mod` `require`/`replace` versions, or indexing a second version of a module.
- Nested modules inside the other repository (only its root `go.mod` module path is served).
- Recovering local-variable receivers: that is #577 (PR #586); it composes with this change.

## Consumers

SemTeams and SemDragon agents through `code_impact`; #544 DoD 3 re-checks the `SubscribeForRequests` call on
the mini, which must list `processor/code-context/component.go:283` from semsource.
