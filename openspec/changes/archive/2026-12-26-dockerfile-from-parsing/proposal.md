# Dockerfile base images are read from each FROM instruction's image reference

Approved-by:
Judged-by: codex (gpt-6.3-astra, medium) sha256:34ceaa2a158c

Track: design (adds a Requirement to `config-dependency-extraction`). One parser (`handler/cfgfile/parsers.go`,
`ParseDockerfile`) and `imageName` (`entities.go`) change; no predicate, setting or ID scheme changes.

## Why

#890: `ParseDockerfile` takes everything after `FROM` up to ` AS `, line by line. Ordinary multi-stage and
multi-arch Dockerfiles then give `config.image` entities named `--platform=$BUILDPLATFORM golang:1.23`, `build` (an
earlier stage's alias), `\` (a continued line) and `${BASE}` (an unexpanded build argument), and the images really
used (`golang`) get none. Agents asking "which base images does this repo build on?" over `graph_search` read junk.

## What Changes

- Continued lines (trailing `\`, or the character a `# escape=` directive names) are joined before an instruction is
  read; blank and comment lines inside a continuation are dropped, as Docker drops them.
- `FROM` reads `[--flag=value ...] <image> [AS <name>]`; leading flags are not part of the image, and a `--` token
  without `=value` is malformed.
- A `FROM` naming an earlier stage's alias (case-insensitive) yields no image.
- A reference whose image name still holds `$` yields no image. One whose only variable is in the tag or digest
  (`golang:${GO_VERSION}`, `golang:${GO_VERSION:-1.23}`) keeps its image `golang`, with the reference recorded as
  written (design Q1, D3). The image name is cut at the first tag colon, not the last, for filtering and identity alike.
- A `FROM` with no image or with tokens other than `AS <name>` after it, or a line longer than the scanner's buffer,
  is a parse error: the file publishes nothing and its last listing stands, so nothing is falsely marked stale (#421).
- Entity IDs: the real images of `--platform` and continued `FROM` lines get new entities; the old junk entities
  (`--platform=…`, `\`, stage aliases, `${VAR}` names) are left out of the next listing and marked
  `declaration_removed` by #421's staleness pass. No reseed.

Consumers: agents over MCP `graph_search` / GraphRAG config facts (SemTeams, the sem* and OSH proving corpora).

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **An unresolved image name is skipped, not resolved from `ARG` defaults (recommended; design Q1).** The common
  form, `ARG GO_VERSION=1.23` + `FROM golang:${GO_VERSION}`, keeps `golang` because tags are not identity. Only a
  whole image in a variable (`ARG BASE=alpine:3.20` + `FROM ${BASE}`) gets no entity, disclosed in the PR body.
  Alternative: substitute pre-`FROM` `ARG` defaults, which is more code and records the default even when the build
  passes `--build-arg BASE=…`.
- **A malformed `FROM` fails the file (recommended).** Docker rejects such a file; a parse error keeps the last
  listing, where skipping the line would mark its image stale. Alternative: skip the line.
- **`# escape=` is honoured (recommended).** Windows Dockerfiles use a backtick; without it their continued `FROM`
  gives an image named `` ` ``. Alternative: list it as an accepted limit.

## Non-goals (accepted limits, listed in the PR body)

- Resolving `ARG` values or `--build-arg` overrides; `FROM ${BASE}` yields nothing (Q1).
- Instructions inside a heredoc body (`RUN <<EOF` ... `EOF`) that start with `FROM`: read as instructions.
- `EXPOSE` parsing beyond joining continued lines; `FROM scratch` stays an image as today.
