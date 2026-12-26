## MODIFIED Requirements

### Requirement: Config-file entities go stale with their manifest
The config-file source SHALL give every entity it publishes a lifecycle owner fact and its manifest's file path, and SHALL trigger the staleness pass for its root after the initial seed when watching, on a watch delete, and after a watch create or modify once that event's publishes and reconciles have settled. When a manifest is deleted, every entity it declared SHALL carry `entity.lifecycle.stale` once the pass completes; re-creating it SHALL clear the marker of each entity it declares again.

#### Scenario: A deleted manifest's entities are marked stale
- **GIVEN** a watched config source has ingested `svc/go.mod` with one dependency
- **WHEN** `svc/go.mod` is deleted and the staleness pass completes
- **THEN** the module entity and the dependency entity both carry `entity.lifecycle.stale`

#### Scenario: Re-creating the manifest clears the marker
- **GIVEN** the entities of a deleted `svc/go.mod` carry `entity.lifecycle.stale`
- **WHEN** `svc/go.mod` is re-created declaring the same module and dependency, and the staleness pass completes
- **THEN** none of the entities it declares carries `entity.lifecycle.stale`

#### Scenario: A dependency removed from a live manifest is retained
- **GIVEN** a watched `svc/go.mod` requires `github.com/a/b` and `github.com/c/d`
- **WHEN** the `github.com/a/b` requirement is removed and the file saved
- **THEN** with no other pass requested, the `github.com/a/b` dependency entity remains in the graph carrying `entity.lifecycle.stale` with reason `declaration_removed`, the module no longer has a `requires` edge to it, and `github.com/c/d` carries no marker

## ADDED Requirements

### Requirement: An entity a live manifest stops declaring goes stale
Each successful parse of a manifest SHALL publish one `config.manifest` entity, its ID derived only from the source and the manifest's relative path, listing with `source.config.declares` every other entity that parse produced, even none. For a present manifest the pass SHALL judge each config entity of that owner and path against that listing: unlisted → `declaration_removed`; listed → a marker other than `source_removed` clears; no manifest entity in the pass → no change.

#### Scenario: A dependency added back is cleared
- **GIVEN** a dependency entity marked `declaration_removed`
- **WHEN** the requirement is restored to its still-existing manifest and the file saved
- **THEN** the entity carries no marker once the triggered pass completes

#### Scenario: The last dependency removed is marked
- **GIVEN** a watched `svc/go.mod` whose only requirement is `github.com/a/b`
- **WHEN** that requirement is removed and the file saved
- **THEN** the manifest entity lists only the module, and `github.com/a/b` carries `declaration_removed`

#### Scenario: A package rename and a dependency removal in one save
- **GIVEN** a watched `web/package.json` named `old-app` depending on `left-pad` and `chalk`
- **WHEN** one save renames it `new-app` and drops `left-pad`
- **THEN** the `old-app` package entity and `left-pad` carry `declaration_removed`, and `new-app` and `chalk` carry no marker

#### Scenario: A manifest the pass does not see changes nothing
- **GIVEN** a marked and an unmarked dependency whose manifest entity the pass's listing left out
- **WHEN** the pass completes with the manifest file present
- **THEN** neither dependency's marker changes

#### Scenario: The reason follows the manifest through delete and recreate
- **GIVEN** a watched `package.json` depending on `left-pad` and `chalk`
- **WHEN** it is deleted, then re-created depending only on `chalk`
- **THEN** `left-pad` carries a filesystem reason after the delete and `declaration_removed` after the re-create, and `chalk` carries no marker after the re-create

#### Scenario: A base image dropped from a Dockerfile is marked
- **GIVEN** a watched `Dockerfile` with `FROM node:20 AS build` and `FROM nginx:1.27`
- **WHEN** the first stage is changed to `FROM golang:1.23 AS build`
- **THEN** the `node` image entity carries `declaration_removed`, and the `golang` and `nginx` image entities carry no marker

#### Scenario: The last dependency removed while the source was down is marked at start
- **GIVEN** a watched `svc/go.mod` whose only requirement `github.com/a/b` was ingested, and the source stopped
- **WHEN** that requirement is removed and the source starts
- **THEN** after the settled seed sweep `github.com/a/b` carries `declaration_removed`

#### Scenario: A manifest that fails to parse is no evidence
- **GIVEN** a watched `svc/go.mod` with a live dependency
- **WHEN** it is saved with a syntax error
- **THEN** the dependency's marker does not change
