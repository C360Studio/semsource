## ADDED Requirements

### Requirement: Dockerfile base images are read from each FROM instruction's image reference

The config-file source SHALL read a Dockerfile's base images from its `FROM` instructions after joining continued
lines, taking the image reference after any leading `--flag=value` tokens and before an optional `AS <name>`. A `FROM`
naming an earlier stage's alias, or a reference whose image name holds an unexpanded variable, MUST NOT yield an
image. A `FROM` of any other shape, or a line the reader cannot read whole, SHALL fail the file's parse rather than
yield a shorter list.

#### Scenario: A platform flag is not part of the image

- **GIVEN** a Dockerfile with `FROM --platform=$BUILDPLATFORM golang:1.23 AS build` and `FROM gcr.io/distroless/static`
- **WHEN** it is ingested
- **THEN** `config.image` entities exist for `golang` and `gcr.io/distroless/static`, and none whose name starts with `--`

#### Scenario: An earlier stage is not an image

- **GIVEN** a Dockerfile with `FROM golang:1.23 AS build`, `FROM build AS test` and `FROM alpine:3.20`
- **WHEN** it is ingested
- **THEN** `config.image` entities exist for `golang` and `alpine` only

#### Scenario: A continued FROM line is joined

- **GIVEN** a Dockerfile whose `FROM \` line is followed by `  golang:1.23`
- **WHEN** it is ingested
- **THEN** a `config.image` entity exists for `golang` and none is named `\`

#### Scenario: Build arguments in the image name yield nothing, in the tag keep the image

- **GIVEN** a Dockerfile with `ARG GO_VERSION=1.23`, `ARG BASE=alpine:3.20`, `FROM golang:${GO_VERSION} AS build` and `FROM ${BASE}`
- **WHEN** it is ingested
- **THEN** a `config.image` entity exists for `golang` carrying reference `golang:${GO_VERSION}`, and none is named after `${BASE}`

#### Scenario: A tag variable with a fallback keeps the image

- **GIVEN** a Dockerfile already ingested with `FROM golang:1.23`
- **WHEN** it is changed to `FROM golang:${GO_VERSION:-1.23}` and re-ingested
- **THEN** the `golang` image entity keeps its ID, carries reference `golang:${GO_VERSION:-1.23}`, and is not marked `declaration_removed`

#### Scenario: A flag without a value is malformed

- **WHEN** a Dockerfile holds `FROM --platform alpine`
- **THEN** the parse fails

#### Scenario: A malformed FROM fails the parse

- **GIVEN** a Dockerfile already ingested with `FROM golang:1.23`, then edited to also hold `FROM alpine 3.20`
- **WHEN** it is re-ingested
- **THEN** the parse fails and the `golang` image is not marked `declaration_removed`
