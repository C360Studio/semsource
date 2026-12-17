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

The HTTP and MCP registration boundaries SHALL resolve symbolic links in the requested path and in each `source_roots` entry before the containment check, and MUST refuse a path whose resolved location is outside every resolved root, that cannot be resolved, or that is not absolute. Both boundaries SHALL enforce the `source_roots` that `semsource.json` held when the process started, whatever the retained configuration holds and whether or not `config_revision` changed.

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

#### Scenario: A git source at a subdirectory of a repository is refused

- **GIVEN** `source_roots` lists a directory holding a git repository, and the requested path is a plain directory beneath the repository's top level
- **WHEN** a `git` or `repo` source is added over HTTP or MCP with that path
- **THEN** the request is refused with an error that names the repository's top level
- **AND** no component configuration is written

#### Scenario: A git source whose git data resolves outside every root is refused

- **GIVEN** the requested path lies beneath a listed root and is a repository's top level, but its git directory or its common directory, each resolved with links followed, lies outside every root: through a `.git` file, through a `.git` directory that is a symbolic link, or through a git directory inside a root whose common directory is outside
- **WHEN** a `git` or `repo` source is added over HTTP or MCP with that path
- **THEN** the request is refused with an error that names `source_roots`
- **AND** a `.git` file whose git directory cannot be resolved is refused the same way, before any configuration is written
- **AND** a linked worktree whose git directory and common directory, each resolved with links followed, lie inside a root is accepted

#### Scenario: An edited list applies to both routes at the next restart

- **GIVEN** a deployment that booted once, and whose `source_roots` the operator then narrowed or widened without changing `config_revision`
- **WHEN** it restarts on the same retained store and a path-based source is added over HTTP and over MCP
- **THEN** both routes admit or refuse a path by the edited list
- **AND** the boot does not report the `source_roots` edit as not applied

#### Scenario: A relative path is refused

- **GIVEN** a relative path that, resolved against the server's working directory, lies beneath a listed root
- **WHEN** a path-based source is added over HTTP or MCP
- **THEN** the request is refused with an error that asks for an absolute path and names `source_roots`
- **AND** no component configuration is written

### Requirement: HTTP source registration requires a JSON content type

`POST /source-manifest/sources` SHALL be refused with status 415, before the body is decoded, unless the request's `Content-Type` media type is `application/json`; media-type parameters SHALL be ignored.

#### Scenario: A request without a JSON content type

- **WHEN** an authorized client posts a valid source body with no `Content-Type`, or with `text/plain`
- **THEN** the response status is 415
- **AND** no source is added

#### Scenario: A JSON content type with a parameter

- **WHEN** an authorized client posts a valid source body with `Content-Type: application/json; charset=utf-8`
- **THEN** the request is processed as an add request

### Requirement: A git path source reads only the repository rooted at its registered directory

A git source registered by path SHALL ingest history only when its registered directory, symbolic links resolved, is the top level of the repository git finds there, and MUST refuse, before every ingest and before every poll reads HEAD, a directory that is not such a top level, on every registration route.

#### Scenario: A plain subdirectory of a repository is refused, not ingested

- **GIVEN** a git repository with one commit and a plain subdirectory of it holding no `.git`
- **WHEN** a git source registered at the subdirectory ingests
- **THEN** the ingest fails with an error that names the subdirectory and the repository's top level
- **AND** no commit, author or branch entity is produced

#### Scenario: A file-configured subdirectory source keeps retrying and stays unready

- **GIVEN** a git source in the configuration file whose path is a plain subdirectory of a repository
- **WHEN** the source starts and attempts its seed
- **THEN** the start succeeds, the seed attempt fails before any history is read or published, and `last_error` names both the subdirectory and the enclosing top level
- **AND** the source does not report itself as ready, and a later attempt ingests once the directory has become a repository's top level

#### Scenario: The poll applies the same check before it reads HEAD

- **GIVEN** a running git source whose registered directory stops being a repository's top level, so git would read an enclosing repository whose HEAD equals the SHA the poll last observed
- **WHEN** the next poll tick runs
- **THEN** the check fails before HEAD is read, no change event is published, the watch error count rises, and the logged error names both paths

#### Scenario: A repository top level ingests

- **GIVEN** a git source registered at a repository's top level, by its own path or through a symbolic link to it
- **WHEN** the source ingests
- **THEN** its commits are produced

#### Scenario: Branch and submodule discovery refuse a subdirectory

- **GIVEN** a multi-branch `repo` source whose path is a plain subdirectory of a repository with a matching branch
- **WHEN** boot expansion or a later rescan discovers branches
- **THEN** discovery reports `refused` with an error naming the repository's top level
- **AND** no branch worktree and no branch child source is created, and submodule discovery at such a path holding a `.gitmodules` is refused the same way

#### Scenario: A top level named relatively or with unusual bytes ingests

- **GIVEN** a repository top level registered as a relative path such as `.`, or whose name ends in a space or holds a newline
- **WHEN** the source is checked
- **THEN** it is accepted, and the git directory and common directory are read byte for byte as git prints them

#### Scenario: A linked worktree ingests

- **GIVEN** a git source registered at a linked worktree, whose `.git` file names a git directory in its main checkout
- **WHEN** the source ingests
- **THEN** its commits are produced

### Requirement: A registration reply names a status subject that answers

The `status_subject` in a source-add reply and in a source handle SHALL be a NATS subject that answers a request with
SemSource's current ingestion status.

#### Scenario: A caller polls the subject it was given

- **GIVEN** a caller added a source and received `status_subject`
- **WHEN** it sends a NATS request to that subject
- **THEN** it receives the current status, including `phase` and the per-source entries

### Requirement: A source admitted over HTTP or MCP is checked again at every boot

SemSource SHALL record the route, HTTP or MCP, on the retained entry of a source admitted over it. At every boot, before components start, it SHALL apply the registration check to each such entry with the file's `source_roots`. An entry that fails SHALL be left out of that boot and of its served manifest and expected count, with a warning naming instances, route and reason. The retained configuration SHALL keep the entry. Sources from the file or the in-mesh NATS subject SHALL NOT be checked.

#### Scenario: A narrowed list stops a source already admitted

- **GIVEN** a source admitted over HTTP or MCP, and a `source_roots` the operator then narrowed to exclude its path
- **WHEN** SemSource restarts on the same retained store
- **THEN** the source's components do not start and a warning names them and `source_roots`
- **AND** the boot reaches ready without waiting for them

#### Scenario: A directory replaced by a link out of the roots is not read

- **GIVEN** an admitted directory that was replaced by a symbolic link to a directory outside every root
- **WHEN** SemSource restarts
- **THEN** the source is left out and nothing under the link's target is ingested
- **AND** facts ingested before the restart stay in the graph

#### Scenario: A request body cannot choose the recorded route

- **WHEN** an HTTP add request carries a route of its own, or an empty one
- **THEN** the retained entry records HTTP

#### Scenario: A refused source returns once it passes

- **GIVEN** a source left out of one boot because its path was outside the list or did not exist
- **WHEN** the list or the directory is restored and SemSource restarts
- **THEN** the source runs again without being added again

#### Scenario: A refused source can be removed

- **GIVEN** a source left out of the running boot
- **WHEN** its removal is requested by instance name
- **THEN** the removal succeeds and the next boot no longer checks it

#### Scenario: Operator-trusted sources are not checked

- **GIVEN** a source in the configuration file, also when the same path was added again over HTTP or MCP, and a source added over the in-mesh NATS subject, both outside `source_roots`
- **WHEN** SemSource restarts
- **THEN** both run

