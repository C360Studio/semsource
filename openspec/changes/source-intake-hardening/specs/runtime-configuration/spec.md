## MODIFIED Requirements

### Requirement: The git token is resolved from the environment, never persisted into configuration

SemSource SHALL read the git access token only from the `SEMSOURCE_GIT_TOKEN` environment variable, at the point of use, and MUST NOT accept it in `semsource.json` or write it to any component configuration or the configuration KV bucket. It MUST send the token only over https, and only to a host named in the comma-separated `SEMSOURCE_GIT_TOKEN_HOSTS` environment variable, which SHALL mean `github.com` when it is unset or empty. A value that is set replaces that default.

#### Scenario: Token supplied by environment

- **GIVEN** `SEMSOURCE_GIT_TOKEN` is set, `SEMSOURCE_GIT_TOKEN_HOSTS` is unset, and a remote repository source at `https://github.com/acme/private.git` is configured
- **WHEN** SemSource boots
- **THEN** the git source authenticates its clone with the token
- **AND** no generated component configuration contains the token value

#### Scenario: A host that is not listed receives no token

- **GIVEN** `SEMSOURCE_GIT_TOKEN` is set and `SEMSOURCE_GIT_TOKEN_HOSTS` is unset
- **WHEN** SemSource clones, pulls, or resolves the default branch of an https repository on a host other than `github.com`
- **THEN** no request to that host carries the token

#### Scenario: A listed host receives the token and replaces the default

- **GIVEN** `SEMSOURCE_GIT_TOKEN` is set and `SEMSOURCE_GIT_TOKEN_HOSTS` is `git.example.com`
- **WHEN** SemSource clones an https repository on `git.example.com` and another on `github.com`
- **THEN** the requests to `git.example.com` carry the token
- **AND** the requests to `github.com` do not

#### Scenario: A repository reached over ssh carries no token

- **GIVEN** `SEMSOURCE_GIT_TOKEN` is set
- **WHEN** SemSource clones a repository whose URL is an ssh URL
- **THEN** no token header is configured for any host that is not listed

#### Scenario: A token placed in the configuration file

- **WHEN** `semsource.json` carries a `git_token` field
- **THEN** loading fails with an error that names `SEMSOURCE_GIT_TOKEN`

#### Scenario: A retained component configuration loses the token

- **GIVEN** a retained configuration bucket whose git-source components carry a `git_token` value
- **WHEN** SemSource boots a build at the next composition generation
- **THEN** the latest revision of every git-source component key the file defines contains no token
- **AND** every retained git-source component key the file does not define is deleted

#### Scenario: Rotating the token takes effect on restart

- **GIVEN** a deployment that has booted with one token
- **WHEN** the operator sets a different `SEMSOURCE_GIT_TOKEN` and restarts without changing `config_revision`
- **THEN** the git sources use the new token

## ADDED Requirements

### Requirement: A git source URL is validated before it reaches git

SemSource SHALL accept a `git` or `repo` source URL only in the forms `https://host/path`, `ssh://host/path` (with an optional user), and `git@host:path`, and MUST refuse every other value wherever a source is admitted: configuration load, `semsource validate`, `semsource add`, and the NATS, HTTP and MCP add routes. A refused URL MUST NOT be passed to a git process. A repository on the local filesystem SHALL be expressed with `path`.

#### Scenario: The accepted forms load

- **WHEN** `semsource.json` declares git sources with the URLs `https://github.com/acme/widgets.git`, `ssh://git@github.com/acme/widgets.git` and `git@github.com:acme/widgets.git`
- **THEN** validation succeeds for all three

#### Scenario: A URL git would read as an option is refused

- **WHEN** a source is admitted whose URL begins with a hyphen
- **THEN** it is refused with a validation error
- **AND** no git process is started for it

#### Scenario: Other schemes, local paths and schemeless values are refused at load

- **WHEN** `semsource.json` declares a git source whose URL uses `http`, `git` or `file`, is a filesystem path, or has no scheme
- **THEN** loading fails with an error that names the accepted forms

#### Scenario: A URL holding whitespace or an invisible character is refused

- **WHEN** a source is admitted whose URL holds a control character, whitespace such as a space or a no-break space, or an invisible formatting character such as a zero-width space or a bidirectional override
- **THEN** it is refused with a validation error that names the accepted forms and does not echo the URL

#### Scenario: A refused URL on an add route changes nothing

- **WHEN** an add request arrives over NATS, HTTP or MCP with a git URL in a refused form
- **THEN** the reply carries `VALIDATION_FAILED`, with HTTP status 400 on the HTTP route
- **AND** no component configuration is written and no git process is started

#### Scenario: Init writes no configuration that names a refused URL

- **WHEN** `semsource init` or `semsource init --quick` would write a git or repo source whose URL is in a refused form, whether detected from the repository's origin remote or typed into a wizard
- **THEN** it fails with an error that names the accepted forms
- **AND** no configuration file is written, and one already in place is left unchanged

#### Scenario: A reused checkout fetches from the configured URL

- **GIVEN** a workspace checkout cloned from `http://git.example.com/acme/widgets`
- **WHEN** the source's URL is changed to `https://git.example.com/acme/widgets`, identical after the scheme, and the source fetches again
- **THEN** the checkout's origin is set to the configured URL before anything is fetched, and the fetch uses it

#### Scenario: A reused checkout cloned from a different repository is refused

- **GIVEN** a workspace checkout cloned from `https://git.example.com/acme/widgets_core`, or from `https://git.example.com/acme/widgets.git`
- **WHEN** a source whose URL is `https://git.example.com/acme/widgets-core`, or `https://git.example.com/acme/widgets`, a different repository that maps to the same checkout directory, fetches
- **THEN** it fails with an error that names the checkout directory and says to remove or move it or to correct the configured URL, and that does not contain the saved origin
- **AND** the checkout's origin and working tree are unchanged, and nothing is fetched from either repository
- **AND** a saved origin that differs from the configured URL in any other way than `http://` for `https://` is refused the same way, including another transport (`ssh://`, `git@host:path`), a `.git` suffix, a trailing slash, the host's letter case, a written-out port, a user part, a percent escape or whitespace such as a trailing no-break space; the saved origin is compared byte for byte as git stores it

#### Scenario: A local repository is registered by path

- **GIVEN** `source_roots` lists a directory that contains a git repository
- **WHEN** a git source is added with `path` set to that repository and no URL
- **THEN** the source is accepted and read in place
