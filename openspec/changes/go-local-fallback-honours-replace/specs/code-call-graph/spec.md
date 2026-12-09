## MODIFIED Requirements

### Requirement: Go in-repo cross-package calls resolve to the defining entity

For Go sources, package-qualified calls SHALL resolve to the defining entity's ID whenever the
import path maps to a module indexed from the same source root; only genuinely external imports SHALL
remain `external:` markers, and no call SHALL ever resolve to a guessed or wrong entity. An import the caller's
`go.mod` replaces, or any import under a `go.work`, SHALL resolve locally only to a package directly in the
caller's own module, whether or not another repository is registered.

#### Scenario: In-repo qualified call

- **WHEN** `handler/git/entities.go` calls `entityid.SanitizeInstance` and both packages are
  indexed from the same source root
- **THEN** the call edge resolves to the `SanitizeInstance` entity ID

#### Scenario: External stays external

- **WHEN** a Go file calls `strings.Contains`
- **THEN** the callee remains an `external:` marker (no fabricated in-graph edge)

#### Scenario: A replaced import gets no ID its path alone suggests, with no other repository registered

- **GIVEN** the caller module `example.org/one` imports `example.org/one/api`, `api/go.mod` declares another module
  and `api/decoy.go` declares `Run` and `New`, and the caller's `go.mod` replaces `example.org/one/api` with
  `../peer` or with an in-repository `./fork`
- **WHEN** the caller calls `api.Run()` and `api.New()` with no other Go path registered, before one indexes, while
  it is registered and after it stops, on a full pass and a watch parse
- **THEN** neither call targets an `api/decoy.go` ID
- **AND** a call into a package directly in `example.org/one` still resolves to its own ID
