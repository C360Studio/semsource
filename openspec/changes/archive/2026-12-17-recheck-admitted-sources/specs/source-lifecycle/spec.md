# source-lifecycle Delta

## MODIFIED Requirements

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


## ADDED Requirements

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
