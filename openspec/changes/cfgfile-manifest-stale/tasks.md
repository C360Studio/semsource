# A dependency a manifest stops declaring goes stale — tasks

## 0. Approval

- [ ] 0.1 Owner approves `proposal.md` and `design.md` (Q1, Q2).
  Hold: OPEN-Q proposal awaits owner approval

## 1. Repro and guards (each fails on main unless marked a guard)

- [ ] 1.1 Pass, pure core: a child whose present manifest entity does not list it is marked
  `declaration_removed`; a listed sibling is untouched; a marked listed child clears; a child whose manifest
  entity is absent from the judged set keeps its marker either way; `source_removed` is kept; a missing manifest
  path replaces `declaration_removed` with the filesystem reason. Literal IDs and reasons.
  Premise: `lifecycle.go:798` clears and never marks a present-path cfgfile entity.
- [ ] 1.2 Handler: every child of go.mod, package.json, pom.xml (dependency and module), build.gradle and a
  Dockerfile names its manifest entity in `declared-by`, and that entity lists it (guard on the D1 seam).
- [ ] 1.3 Source: a modify and a create each trigger one pass for the root only after the publisher settled
  (fake publisher gated on a channel, no sleeps); a delete still triggers at once; a failed parse triggers no
  judged change.
- [ ] 1.4 Source: the first publish of a manifest entity after start is reconciled; a child's first publish is
  not (#336 D4 kept).
- [ ] 1.5 Integration (testcontainers): the "retained" scenario, add-back, Dockerfile `FROM` change, and the
  removed-while-down start, against a real graph.

## 2. Implementation

- [ ] 2.1 `graph.LifecycleReasonDeclarationRemoved`, vocabulary description, request-reason refusal (D2).
- [ ] 2.2 `source.config.declared-by` predicate and emission on every child; `config.dockerfile` entity (D1, D4).
- [ ] 2.3 Declaration verdict in `decideLifecycleActionsNamed` and `markMissing` (D1, D2).
- [ ] 2.4 After-settle trigger for create and modify in cfgfile-source (D3).
- [ ] 2.5 Manifest-entity reconcile on first publish (D5).
- [ ] 2.6 Docs: cfgfile entity list and staleness notes (README / docs where config entities are described).

## 3. Verify and land

- [ ] 3.1 `task verify`, `task lint` (exit code), unit tests of touched packages, `-race` on cfgfile-source and
  supersession, integration test 1.5; `ateam mutate` on the verdict and trigger code.
- [ ] 3.2 Archive the change after the approving review record.
