## MODIFIED Requirements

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

- **WHEN** `semsource init --quick` detects an origin remote in a refused form, or input ends before a wizard has been given a repository it accepts
- **THEN** init fails with an error that names the accepted forms
- **AND** no configuration file is written, and one already in place is left unchanged

#### Scenario: A wizard asks again for a repository it cannot use

- **WHEN** the git or repo wizard, in `semsource init` or `semsource add`, is answered with neither an accepted URL nor an existing directory, such as `github.com/acme/widgets`
- **THEN** it names the accepted forms and asks again
- **AND** nothing is written for the refused answer

#### Scenario: A wizard records an existing directory by path

- **WHEN** the git or repo wizard is answered with an existing directory, including one whose path holds `@`
- **THEN** the source is written with that directory's absolute path and no URL

#### Scenario: A reused checkout fetches from the configured URL

- **GIVEN** a workspace checkout cloned from `http://git.example.com/acme/widgets`
- **WHEN** the source's URL is changed to `https://git.example.com/acme/widgets`, identical after the scheme, and the source fetches again
- **THEN** the checkout's origin is set to the configured URL before anything is fetched, and the fetch uses it

#### Scenario: A reused checkout cloned from a different repository is refused

- **GIVEN** a workspace checkout cloned from `https://git.example.com/acme/widgets_core`, or from `https://git.example.com/acme/widgets.git`
- **WHEN** a source whose URL is `https://git.example.com/acme/widgets-core`, or `https://git.example.com/acme/widgets`, a different repository that maps to the same checkout directory, fetches
- **THEN** it fails with an error that names the checkout directory and says to remove or move it or to correct the configured URL, and that does not contain the saved origin
- **AND** the checkout's origin and working tree are unchanged, and nothing is fetched from either repository
- **AND** any other difference from the configured URL than `http://` for `https://` is refused the same way, because the saved origin is compared byte for byte as git stores it: another transport, a `.git` suffix, a trailing slash, host letter case, a written-out port, a user part, a percent escape or whitespace

#### Scenario: A local repository is registered by path

- **GIVEN** `source_roots` lists a directory that contains a git repository
- **WHEN** a git source is added with `path` set to that repository and no URL
- **THEN** the source is accepted and read in place
