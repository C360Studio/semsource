## ADDED Requirements

### Requirement: A seed sweep is not lost to the boot

After it starts, the staleness service SHALL accept lifecycle requests but SHALL NOT run a pass until the graph has answered a listing, and SHALL report itself degraded when none is answered within a minute. A watching config, image, video or audio source whose seed sweep request is refused SHALL send it again every 30 seconds until it is accepted or the source stops.

#### Scenario: A small source settles before the graph answers

- **GIVEN** a manifest and an image were ingested by watched sources and deleted while semsource was down
- **WHEN** semsource starts and both sweeps are accepted before the graph answers listings
- **THEN** both passes run once the graph answers, and the entities of both files carry `entity.lifecycle.stale`

#### Scenario: A file recreated while semsource was down

- **GIVEN** the entities of a deleted manifest and a deleted image carry `entity.lifecycle.stale`
- **WHEN** both files are recreated while semsource is down and semsource starts
- **THEN** none of them carries the marker once the passes complete

#### Scenario: A refused seed sweep is sent again

- **WHEN** the staleness service refuses a root's seed sweep
- **THEN** the source sends it again within 30 seconds, and sends no more for that seed once one is accepted

#### Scenario: The graph never answers

- **WHEN** the graph has answered no listing a minute after the staleness service started
- **THEN** the service logs one WARN and reports itself degraded until a pass succeeds
- **AND** stopping the service returns within its stop context
