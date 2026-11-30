# source-lifecycle Specification

## Purpose
Source registration is a verifiable contract: add returns real handles with a
machine-checkable readiness condition, removal actually deregisters (manifest,
status aggregation, component teardown via the framework KV watch) and is
observable within one aggregation pass, unknown handles fail with NOT_FOUND,
and the manifest always mirrors the running component set (audit 2026-07-19).
## Requirements
### Requirement: Removal is real and observable

Source removal SHALL persist the complete component envelope with `Enabled:false` and the corresponding
next-boot manifest/count change through ConfigManager. It SHALL leave the running composition unchanged
until controlled restart, preserve graph history, and report desired persistence separately from runtime
activation. Source desired changes SHALL NOT depend on graph readiness or private recovery state.
Automatic `source_removed` projection and positive reactivation SHALL be explicitly unavailable.

#### Scenario: Removed source leaves the next boot

- **WHEN** an enabled source is removed and desired writes succeed
- **THEN** the reply has `removed:true`, `desired_changed:true`, `restart_required:true`, `runtime_changed:false`
- **AND** `projection_status` is `unavailable`, with no `generation` or `projection_phase`
- **AND** the current producer remains admitted until restart, after which it is absent

#### Scenario: Degraded graph does not prevent desired disable

- **GIVEN** configuration storage is healthy and graph indexing/query is degraded
- **WHEN** a source removal is requested
- **THEN** the desired disable and manifest write can succeed without graph-tail or graph-readiness calls
- **AND** the receipt makes no graph projection completion claim

#### Scenario: Unknown or successfully removed handle fails loudly

- **WHEN** removal names an unknown or already-disabled handle with no owed manifest repair
- **THEN** the reply is `NOT_FOUND`, not `removed:true`

#### Scenario: Expanded-repo removal is instance-scoped

- **WHEN** one repo child is disabled
- **THEN** its siblings remain enabled and the next-boot manifest/count describes the remaining children

#### Scenario: Partial persistence remains truthful

- **GIVEN** a config write commits before a memory error or a subsequent manifest write fails
- **WHEN** the request returns
- **THEN** authoritative retained config determines committed desired flags and the error is retained
- **AND** request retry repairs the incomplete manifest without claiming live activation

#### Scenario: Re-add is desired-only

- **WHEN** a disabled source is re-added successfully
- **THEN** its desired envelope is enabled and restart is required
- **AND** `projection_status:unavailable` does not promise to clear retained source-removal markers

### Requirement: The manifest mirrors the running set

Runtime manifest/status SHALL describe the admitted running source set. Desired configuration changes
SHALL update the next-boot manifest without claiming that additions/removals already changed runtime.

#### Scenario: Add/remove sequence activates on restart

- **WHEN** desired source changes complete while the application is running
- **THEN** runtime source membership stays unchanged until controlled restart
- **AND** after restart the admitted set matches retained enabled configuration, including file-defined tombstones

### Requirement: Retired projection surfaces are explicitly unavailable

The lifecycle status route SHALL remain authenticated and return HTTP 410 with error code
`SOURCE_LIFECYCLE_UNAVAILABLE`, without reading or exposing private lifecycle state.
`graph.lifecycle.source` and legacy lifecycle requests with reason `source_removed` SHALL refuse effects.

#### Scenario: Client requests retired lifecycle status

- **WHEN** an authorized client requests `/sources/{id}/lifecycle`
- **THEN** it receives HTTP 410 and the unavailable error, not a pending phase or a missing-intent lookup

#### Scenario: Client invokes source-removal projection

- **WHEN** either retired source-projection RPC path is invoked
- **THEN** the operation explicitly refuses and performs no graph mutation

### Requirement: A path-based registration is confined to the resolved source roots

The HTTP and MCP registration boundaries SHALL resolve symbolic links in the requested path and in each `source_roots` entry before the containment check, and MUST refuse a path whose resolved location is outside every resolved root or that cannot be resolved.

#### Scenario: A path inside a root is accepted

- **GIVEN** `source_roots` lists a directory and the requested path is a real directory beneath it
- **WHEN** a path-based source is added over HTTP or MCP
- **THEN** the allowlist check passes

#### Scenario: A path that resolves outside every root is refused

- **GIVEN** the requested path lies textually beneath a listed root but is, or passes through, a symbolic link whose target is outside every root
- **WHEN** a path-based source is added over HTTP or MCP
- **THEN** the request is refused with an error that names `source_roots`
- **AND** no component configuration is written

#### Scenario: A path with a parent segment is refused

- **GIVEN** the requested path contains a `..` element, for example a symbolic link followed by a parent segment
- **WHEN** a path-based source is added over HTTP or MCP
- **THEN** the request is refused with an error that names the `..` segment and `source_roots`
- **AND** every admitted path names the same directory, by file identity, in admission, in the spawned component configuration read lexically or physically, and after the source's own startup resolution

#### Scenario: A path holding a glob character is refused

- **GIVEN** the requested path contains `*`, `?`, `[` or `\`, for example a directory literally named `service[v1]` beside a directory named `service1`
- **WHEN** a path-based source of any kind is added over HTTP or MCP, including an `ast` source or a `repo` source that expands into one
- **THEN** the request is refused with an error that names the glob characters and `source_roots`
- **AND** the AST source never expands the registered path as a pattern, so it cannot index `service1` in place of `service[v1]`

#### Scenario: A root that is itself a link still admits its contents

- **GIVEN** a `source_roots` entry that is a symbolic link to a directory
- **WHEN** a source is added with a path inside the linked directory, by either name
- **THEN** the allowlist check passes

#### Scenario: A path that does not exist is refused

- **WHEN** a path-based source is added over HTTP or MCP for a path that does not exist
- **THEN** the request is refused

### Requirement: HTTP source registration requires a JSON content type

`POST /source-manifest/sources` SHALL be refused with status 415, before the body is decoded, unless the request's `Content-Type` media type is `application/json`; media-type parameters SHALL be ignored.

#### Scenario: A request without a JSON content type

- **WHEN** an authorized client posts a valid source body with no `Content-Type`, or with `text/plain`
- **THEN** the response status is 415
- **AND** no source is added

#### Scenario: A JSON content type with a parameter

- **WHEN** an authorized client posts a valid source body with `Content-Type: application/json; charset=utf-8`
- **THEN** the request is processed as an add request

