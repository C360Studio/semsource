# Design

## Binding scope

The owner's #393 ruling (2026-11-26) filed option B as #421: mark `entity.lifecycle.stale` on what a manifest
that still exists stops declaring. The same ruling made versions and tags facts, so only removal is in play.

## Context

All lines at `05160bc`.

- Every cfgfile entity carries its manifest's `config.file_path` and the root's owner fact, and child IDs are
  scoped by the manifest's relative path (`handler/cfgfile/entities.go`, `declared` `:823`), so each child has
  exactly one declaring manifest.
- Manifest entities list children by `config.requires` (go.mod, pom.xml, build.gradle), `config.depends`
  (package.json) and `config.contains` (POM modules). Children carry no link back. A POM module uses ID type
  `gomod` (`:508`), so the ID type cannot tell a manifest from a child. A Dockerfile has no manifest entity:
  `dockerEntityStates` (`:730`) emits only images.
- The pass groups in-scope entities by path (`processor/supersession/lifecycle.go:742-749`). For a present path
  it judges symbols by containment (`:767`, `containment.go`), keyframes by their video (`:772-781`), passages by
  count, and clears any other marked entity (`:798`). A present-path cfgfile child is never marked.
- `markMissing` (`:698-714`) replaces `symbol_removed` with the filesystem reason when the file goes missing.
- cfgfile-source triggers the pass on watch delete (`processor/cfgfile-source/component.go:380`), on create
  right after queueing (`:387`), and once per root after the settled seed (`:494-511`); a modify triggers none.
- `publishEntity` (`:416-424`) reconciles only an ID this process already sent with other content (#336 D4), so
  the first publish after a start adds statements and removes none: a `config.requires` edge to a dependency
  dropped while down survives the boot.
- `Publisher.WaitSettled` counts queued reconciles as in flight (`internal/entitypub/publisher.go:411-414`) and a
  reconcile waits for its stream write to apply (`reconcile.go` `reconcileBudget`), so a pass started after
  settle reads the reconciled manifest.

## Goals / Non-Goals

Goals: a child a present manifest stops listing is marked `declaration_removed`; listed again, it is cleared;
incomplete evidence changes nothing. Non-goals: a periodic recovery pass, identity changes, edge retraction,
`watch: false` sources.

## Decisions

- **D1 Back-link, judged like keyframes.** Each child emits `source.config.declared-by` (entity-reference
  datatype, registered in `source/vocabulary/config.go`) naming its manifest entity. In the present-path loop,
  an entity with `declared-by` is judged before the generic clear: manifest entity in the pass and listing the
  child (any of requires/depends/contains) → clear a marker other than `source_removed`; in the pass and not
  listing it → mark `declaration_removed` unless it already carries it; not in the pass → no action. Written
  only when it differs. Rejected: finding the parent by ID type (POM module shares `gomod`) or by "has list
  edges" (a manifest with its last dependency removed has none); a stored previous-set (lost on restart, new
  state).
- **D2 Reason transitions.** `markMissing` treats `declaration_removed` as it treats `symbol_removed`: a
  manifest that goes missing gives its children the filesystem reason; recreated without the child, it gets
  `declaration_removed` again. `validateLifecycleRequest` refuses `declaration_removed` as a request reason,
  as it does `symbol_removed` (`lifecycle.go:102`).
- **D3 Trigger after settle.** A watched create or modify that published states marks its root dirty; one
  waiter per root runs `WaitSettled`, then sends the pass, and loops while dirty (the AST source's
  `triggerLifecycleAfterSettle`, `processor/ast-source/component.go:1065`). Create moves to this path too, since
  an editor's save-by-rename arrives as a create whose reconcile must apply first. Delete stays immediate.
- **D4 Dockerfile entity (Q1, recommended).** `dockerEntityStates` emits one `config.dockerfile` entity per
  file (title = relative path, `config.file_path`, `config.requires` to each folded image) first, and images
  link back to it. New entities only; no existing ID changes.
- **D5 Reconcile manifest entities at the first publish (Q2, recommended).** `publishEntity` reconciles a
  manifest entity (one carrying list edges or the Dockerfile type, decided by the handler, not by sniffing)
  even when this process has not sent it, so its edges match the file; children keep #336 D4. The settled
  seed sweep then marks children dropped while down.

## Risks / Trade-offs

- A reconcile that fails or is dropped leaves the stale edge, so the child stays live until the next edit or
  start. Counted in existing reconcile metrics; no recovery timer.
- Orphans from before this ships carry no `declared-by` and stay live; a reseed clears them.
- D5 adds one reconcile per manifest per start; manifests number dozens per repository.

## Open Questions

- **Q1 Dockerfile base images.** (a, recommended) add the `config.dockerfile` entity (D4), so a dropped image is
  marked; (b) leave images unjudged and record it as a known limit with an open issue. A changed `FROM` image
  is an ordinary edit; (a) costs about 40 lines plus tests and one new entity type in results.
- **Q2 Dependency removed while down.** (a, recommended) reconcile manifest entities at the first publish (D5);
  (b) keep the no-reconcile start, so it stays live until the manifest's next edit, recorded as a known limit
  with an open issue. A `git pull` or edit while SemSource is stopped is an ordinary sequence.

## Migration

No reseed. Children gain `declared-by` on the next publish (the seed adds it). Spec delta: `entity-staleness`,
"Config-file entities go stale with their manifest" modified, "A declared entity a live manifest stops listing goes stale" added.
