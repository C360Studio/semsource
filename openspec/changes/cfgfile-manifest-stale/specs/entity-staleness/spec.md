## MODIFIED Requirements

### Requirement: Config-file entities go stale with their manifest
The config-file source SHALL give every entity it publishes a lifecycle owner fact and its manifest's file path, and SHALL trigger the staleness pass for its root after the initial seed when watching, on a watch delete, and after a watch create or modify once that event's publishes and reconciles have settled. When a manifest is deleted, every entity it declared SHALL carry `entity.lifecycle.stale` once the pass completes, and re-creating the manifest SHALL clear the marker.

#### Scenario: A deleted manifest's entities are marked stale
- **GIVEN** a watched config source has ingested `svc/go.mod` with one dependency
- **WHEN** `svc/go.mod` is deleted and the staleness pass completes
- **THEN** the module entity and the dependency entity both carry `entity.lifecycle.stale`

#### Scenario: Re-creating the manifest clears the marker
- **GIVEN** the entities of a deleted `svc/go.mod` carry `entity.lifecycle.stale`
- **WHEN** `svc/go.mod` is re-created and the staleness pass completes
- **THEN** none of them carries `entity.lifecycle.stale`

#### Scenario: A dependency removed from a live manifest is retained
- **GIVEN** a watched `svc/go.mod` requires `github.com/a/b` and `github.com/c/d`
- **WHEN** the `github.com/a/b` requirement is removed and the file saved
- **THEN** with no other pass requested, the `github.com/a/b` dependency entity remains in the graph carrying `entity.lifecycle.stale` with reason `declaration_removed`, the module no longer has a `requires` edge to it, and `github.com/c/d` carries no marker

## ADDED Requirements

### Requirement: A declared entity a live manifest stops listing goes stale
Every entity a manifest declares SHALL carry a `source.config.declared-by` reference to its manifest's entity, and a Dockerfile SHALL be one `config.dockerfile` entity listing its base images. For a present manifest, the pass SHALL mark `declaration_removed` on a declared entity its judged manifest entity does not list, and clear a marker other than `source_removed` from one it lists; without it, nothing changes. A manifest entity's first publish after a start SHALL be reconciled.

#### Scenario: A dependency added back is cleared
- **GIVEN** a dependency entity marked `declaration_removed`
- **WHEN** the requirement is restored to its still-existing manifest and the file saved
- **THEN** the entity carries no marker once the triggered pass completes

#### Scenario: A manifest the pass does not see changes nothing
- **GIVEN** a marked and an unmarked dependency whose manifest entity the pass's listing left out
- **WHEN** the pass completes with the manifest file present
- **THEN** neither dependency's marker changes

#### Scenario: The reason follows the manifest through delete and recreate
- **GIVEN** a watched `package.json` depending on `left-pad` and `chalk`
- **WHEN** it is deleted, then re-created depending only on `chalk`
- **THEN** `left-pad` carries a filesystem reason after the delete and `declaration_removed` after the re-create

#### Scenario: A base image dropped from a Dockerfile is marked
- **GIVEN** a watched `Dockerfile` with `FROM node:20 AS build` and `FROM nginx:1.27`
- **WHEN** the first stage is changed to `FROM golang:1.23 AS build`
- **THEN** the `node` image entity carries `declaration_removed`, and the `golang` and `nginx` image entities carry no marker

#### Scenario: A dependency removed while the source was down is marked at start
- **GIVEN** a watched `svc/go.mod` requiring `github.com/a/b` was ingested and the source stopped
- **WHEN** that requirement is removed and the source starts
- **THEN** after the settled seed sweep the `github.com/a/b` dependency entity carries `declaration_removed`

#### Scenario: A manifest that fails to parse is no evidence
- **GIVEN** a watched `svc/go.mod` with a live dependency
- **WHEN** it is saved with a syntax error
- **THEN** the dependency's marker does not change
