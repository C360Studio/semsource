# A dependency a manifest stops declaring goes stale — tasks

## 0. Approval

- [ ] 0.1 Owner (or judge, within the #393 ruling) approves `proposal.md` and `design.md` (Q1, Q2).
  Hold: OPEN-Q proposal awaits owner approval

## 1. Repro and guards (each fails on main unless marked a guard)

- [ ] 1.1 Pass, pure core (D1, D2): in a present-path group, an entity the `config.manifest` entity does not
  list is marked `declaration_removed`; a listed one is untouched, or cleared when marked; with no manifest
  entity in the judged set, a marked and an unmarked entity keep their state; an empty listing marks every other
  entity of the path; `source_removed` is kept; a missing manifest path replaces `declaration_removed` with the
  filesystem reason; the manifest entity keeps the path rule. Literal IDs and reasons.
  Premise: `lifecycle.go:798` clears and never marks a present-path cfgfile entity.
- [ ] 1.2 Pass: rename plus removal in one save: the judged set holds the old package entity (still listing
  `left-pad`), the new package, `left-pad` and `chalk`, and a manifest entity listing only the new package and
  `chalk`: the old package and `left-pad` are marked, the others are not.
- [ ] 1.3 Handler (D1, D4): for go.mod, package.json, pom.xml (dependency and module), build.gradle and a
  Dockerfile, the manifest entity's ID is unchanged by a rename of the module/package/project, and it lists
  exactly the other states of that parse; a go.mod with no requirements lists only the module; a failed parse
  emits nothing; the manifest entity and root carry the D5 flag on every successful parse, the empty one
  included, and no other state does.
- [ ] 1.4 Source (D3): a modify and a create each trigger one pass for the root only after the publisher
  settled (fake publisher gated on a channel, no sleeps); a delete still triggers at once.
- [ ] 1.5 Source (D5, `entity-publish-integrity` delta): on a watching source the first publish after start of a
  flagged state is reconciled, including a go.mod emptied of its last requirement; a child's is not; with
  `watch: false` none is.
- [ ] 1.6 Integration (testcontainers): the retained, last-removal, rename-plus-removal, Dockerfile `FROM` and
  removed-while-down scenarios against a real graph.

## 2. Implementation

- [ ] 2.1 `graph.LifecycleReasonDeclarationRemoved`, vocabulary description, request-reason refusal (D2).
- [ ] 2.2 `source.config.declares` predicate; `config.manifest` entity on every successful parse; D5 flag on
  `handler.EntityState` or the cfgfile event (D1, D4, D5).
- [ ] 2.3 Declaration verdict in `decideLifecycleActionsNamed` and `markMissing` (D1, D2).
- [ ] 2.4 After-settle trigger for create and modify in cfgfile-source (D3).
- [ ] 2.5 First-publish reconcile of flagged states on a watching source (D5).
- [ ] 2.6 Docs: cfgfile entity list and staleness notes where config entities are described.

## 3. Verify and land

- [ ] 3.1 `task verify`, `task lint` (exit code), unit tests of touched packages, `-race` on cfgfile-source and
  supersession, integration test 1.6; `ateam mutate` on the verdict and trigger code.
- [ ] 3.2 Archive the change after the approving review record (MODIFIED blocks keep every scenario title).
