## MODIFIED Requirements

### Requirement: A republish leaves exactly the statements the source last emitted
When a reconcile-enabled publisher republishes an entity ID whose producer knows the source content changed, its `semsource` statements in contract group `source` SHALL converge to exactly what that publish carried. Each successful stream publish not marked `SkipReconcile` MUST be followed by one reconcile of group `source`, touching no other group or source. Producers SHALL mark `SkipReconcile` when change is unknown, even on the first pass after a start, except a watched cfgfile manifest root.

#### Scenario: A dropped call and doc comment are removed
- **GIVEN** ast-source has published function `Run` with `code.relationship.calls` and `code.doc.comment`
- **WHEN** the file is edited to drop both and `Run` is republished
- **THEN** the stored entity in `ENTITY_STATES` carries neither predicate
- **AND** it carries the republished `code.metric.start-line`

#### Scenario: A restart over an unchanged corpus makes no reconcile calls
- **GIVEN** ast-source starts over a retained store and an unchanged corpus
- **WHEN** its first pass and any unchanged reindex republish every entity
- **THEN** the publisher sends no reconcile request

#### Scenario: An edit made while semsource was down is the known gap
- **GIVEN** a file edited to drop a predicate while semsource was not running, on an entity other than a watched cfgfile manifest root
- **WHEN** semsource starts and its first pass republishes the file
- **THEN** the dropped predicate stays until the file's next edit, which reconciles it

#### Scenario: Other sources and non-group predicates survive
- **GIVEN** an entity carrying a `supersession` lineage edge, a `lifecycle` stale marker and `entity.ontology.class`
- **WHEN** it is republished with fewer `code.*` predicates
- **THEN** the lineage edge, the stale marker and `entity.ontology.class` are unchanged

#### Scenario: A birth is reconciled once its write applies
- **GIVEN** an entity ID that is absent from `ENTITY_STATES` when its reconcile first reads it
- **WHEN** the read reports `entity_not_found`
- **THEN** the publisher counts no error and reads again until the stream write applies, within the reconcile budget
- **AND** the reconcile then commits without removing any statement the publish carried

#### Scenario: A reconcile failure is visible but does not fail delivery
- **GIVEN** a stream publish that succeeded
- **WHEN** its reconcile fails, or its stream write is not applied within the reconcile budget
- **THEN** a reconcile-failure counter moves and the entity still counts as published
- **AND** every re-read is bounded by that budget, and no replace is sent over state the reconcile has not read

#### Scenario: An older queued write cannot restore a dropped predicate
- **GIVEN** two publishes of one entity acknowledged but not yet applied, the newer dropping predicate P
- **WHEN** both apply and the newer publish's reconcile runs
- **THEN** the reconcile waits until the stored state shows the newer write before replacing the group
- **AND** the stored entity does not carry P

#### Scenario: A later publish's statements are never removed by an older reconcile
- **GIVEN** a publish whose reconcile has not committed
- **WHEN** a later publish of the entity is sent, whether or not it reconciles itself
- **THEN** the older reconcile commits only if the later publish carries the same group statements
- **AND** no statement the later publish carried is removed by it

## ADDED Requirements

### Requirement: A watched cfgfile manifest root reconciles its first publish after a start
On a watching config-file source, the first publish after a start of each manifest root (the `config.manifest` entity and the module, package or project entity) SHALL be reconciled on every successful parse, even with no declarations. Other cfgfile entities, other sources and `watch: false` sources SHALL keep the first-pass skip.

#### Scenario: A requirement removed while down loses its edge at start
- **GIVEN** a watched `svc/go.mod` whose only requirement `github.com/a/b` was ingested, and the source stopped
- **WHEN** that requirement is removed and the source starts
- **THEN** the stored module and manifest entities carry no edge to `github.com/a/b` once the publisher settles

#### Scenario: A child's first publish after a start is not reconciled
- **GIVEN** a watched config source restarting over an unchanged `svc/go.mod`
- **WHEN** its first pass republishes the dependency entities
- **THEN** the publisher sends no reconcile request for them

#### Scenario: A frozen config source keeps the skip
- **GIVEN** a config source with `watch: false` over a retained store
- **WHEN** it starts and publishes its manifests
- **THEN** the publisher sends no reconcile request
