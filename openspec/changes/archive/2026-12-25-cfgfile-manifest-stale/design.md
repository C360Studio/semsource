# Design

## Binding scope

The owner's #393 ruling (2026-11-26) filed option B as #421: mark `entity.lifecycle.stale` on what a manifest
that still exists stops declaring. Versions and tags are facts since then, so only removal is in play.
Revision 2 follows the judge's ruling on PR #886 (comment 8082079639): Q1(a) and Q2(a) kept; first-publish
reconcile on every successful parse, an empty set included; an `entity-publish-integrity` delta; judge against
the current declaration set for the owner and manifest path, never a historical parent listing.

## Context

All lines at `05160bc`.

- Every cfgfile entity carries its manifest's `config.file_path` and the root's owner fact; IDs are scoped by
  the manifest's relative path (`handler/cfgfile/entities.go`, `declared` `:823`).
- Roots list children by `config.requires`, `config.depends` and `config.contains`. A root's ID depends on a
  name in the file: module path, npm `name` (`:170-176`), Maven group:artifact. A rename mints a new root while
  the old one keeps its last listing; nothing timestamp-free says which root of a path is current. A Dockerfile
  has no root: `dockerEntityStates` (`:730`) emits only images. A POM module uses ID type `gomod` (`:508`).
- The pass groups in-scope entities by path (`processor/supersession/lifecycle.go:741-748`); scope already keeps
  only the request's owner. For a present path it judges symbols by containment (`:767`), keyframes by their
  video, passages by count, and clears any other marked entity (`:798`). A present-path cfgfile entity is never
  marked. `markMissing` (`:698-714`) replaces `symbol_removed` with the filesystem reason.
- cfgfile-source triggers the pass on watch delete (`processor/cfgfile-source/component.go:380`), on create
  right after queueing (`:387`), and once per root after the settled seed (`:494-511`); a modify triggers none.
- `publishEntity` (`:416-424`) reconciles only an ID this process already sent with other content (#336 D4), as
  `entity-publish-integrity` "A republish leaves exactly the statements the source last emitted" requires.
- `Publisher.WaitSettled` counts queued reconciles as in flight (`internal/entitypub/publisher.go:411-414`), and
  a reconcile waits for its stream write to apply, so a pass started after settle reads reconciled state.

## Goals / Non-Goals

Goals: an entity a present manifest stops declaring is marked `declaration_removed`; declared again, it is
cleared; incomplete evidence changes nothing. Non-goals: a recovery timer, identity changes to existing
entities, edge retraction, `watch: false` sources.

## Decisions

- **D1 Path-keyed current evidence.** Each successful parse also emits one `config.manifest` entity, ID
  `authority.Build(system, "config", "manifest", declared(slug(base name), rel))`, so it depends only on the
  source and the relative path. It carries `dc.title` (the relative path), `config.file_path`, the owner fact,
  and one `source.config.declares` entity reference (registered in `source/vocabulary/config.go`) per other
  entity of that parse, root included; an empty declaration set emits none. In the present-path loop, a group
  holding an entity of type `manifest` judges every other entity in the group by it: listed → clear a marker
  other than `source_removed`; not listed → mark `declaration_removed` unless it already carries it. A group
  with no manifest entity in the pass changes nothing (the generic clear no longer applies to cfgfile entities).
  The manifest entity itself keeps the path rule. Rejected: a child→parent link (a renamed root still lists the
  child it dropped); picking the root by ID type or by having list edges (POM modules share `gomod`; an emptied
  root has no edges); a stored previous set (new state, lost on restart).
- **D2 Reason transitions.** `markMissing` treats `declaration_removed` as `symbol_removed`: a missing manifest
  gives its entities the filesystem reason; recreated, each entity it declares clears and each it does not gets
  `declaration_removed`. `validateLifecycleRequest` refuses `declaration_removed` as a request reason
  (`lifecycle.go:102`).
- **D3 Trigger after settle.** A watched create or modify that published states marks its root dirty; one
  waiter per root runs `WaitSettled`, sends the pass, and loops while dirty (the AST source's
  `triggerLifecycleAfterSettle`, `processor/ast-source/component.go:1065`). Create moves to this path, since a
  save-by-rename arrives as a create. Delete stays immediate.
- **D4 Dockerfiles (Q1a).** Covered by D1: the manifest entity lists the folded images. No Dockerfile-specific
  type and no existing ID changes.
- **D5 First-publish reconcile of roots (Q2a).** The handler flags, on every successful parse including an
  empty declaration set, the manifest entity and the module/package/project root (its first state, as emitted
  today). On a watching source, `publishEntity` reconciles a flagged state's first publish after start even
  when this process has not sent it; other states keep #336 D4. The settled seed sweep then judges against the
  reconciled listing, so the last requirement removed while down is marked. `entity-publish-integrity` gains
  this exception (delta).

## Risks / Trade-offs

- A failed or dropped reconcile leaves the old listing, so the entity stays live until the next edit or start.
- One more entity per manifest in results; about two reconciles per manifest per start.
- A cfgfile entity without an owner fact (before #393) is never judged by an oracle sweep (existing rule).

## Open Questions

- **Q1 Dockerfile base images.** (a, recommended; judge kept) the manifest entity lists them (D4); (b) leave
  images unjudged as a known limit with an open issue.
- **Q2 Dependency removed while down.** (a, recommended; judge kept) reconcile roots at first publish (D5);
  (b) keep the no-reconcile start, so it stays live until the manifest's next edit, as a known limit with an
  open issue.

## Migration

No reseed. Manifest entities appear on the first parse after upgrade. Deltas: `entity-staleness` (one modified,
one added Requirement); `entity-publish-integrity` "A republish leaves exactly the statements the source last
emitted" modified.
