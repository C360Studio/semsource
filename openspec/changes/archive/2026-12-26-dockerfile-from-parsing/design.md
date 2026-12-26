# Design

Drafted by the developer run for #890 at `ade27262` (`claude`, `claude-opus-5-5`, `medium`).

## Context

- `ParseDockerfile` (`handler/cfgfile/parsers.go:119`) scans lines with `bufio.Scanner`; `FROM ` lines keep the text
  before ` AS ` (`:131`); `scanner.Err()` is never checked, so a line over 64 KiB ends the scan with a short result
  and no error.
- `imageName` cuts at the last colon after the last slash, so a tag variable with a `:-` fallback
  leaves `golang:${GO_VERSION` as the name (judge ruling on PR #897, round 1).
- Both callers (`dockerEntityStates`, `entities.go:765`, and the legacy `dockerfileEntities`, `handler.go:456`) take
  `DockerfileResult{BaseImages, ExposedPorts}` unchanged and, on an error, publish nothing for the file.
- Since #421, the manifest entity lists what the latest successful parse declared; an image missing from a
  successful parse is marked `declaration_removed`. So the reader must be total: an error, never a shorter list.
- `newDockerImageEntity` (`entities.go:310`) keys identity on `imageName` (tag and digest stripped); the full
  reference is a fact.

## Goals / Non-Goals

Goals: the images ordinary Dockerfiles build on, under multi-stage, `--platform`, continued lines and version
build arguments. Non-goals: proposal § Non-goals.

## Decisions

### D1. Logical lines first

Read the file as Docker's parser does: an optional `# escape=<c>` directive among the leading `#` lines (default
`\`); a physical line ending in the escape character continues onto the next; blank and `#` lines inside a
continuation are dropped. Each joined logical line is one instruction, named by its first whitespace-separated
token, case-insensitive. A file ending inside a continuation still yields its last logical line.

### D2. FROM grammar

`strings.Fields` after `FROM`: drop leading tokens of the shape `--<name>=<value>` (non-empty name and value); a
leading `--` token of any other shape (`--platform alpine`) is an error; the next is the image; then nothing, or exactly
`AS <name>` (case-insensitive `AS`). Any other shape (no image, a lone `AS`, extra tokens) returns an error naming the
line number. A recorded alias is stored lowercased; a later `FROM` whose image lowercased equals one yields nothing.

### D3. Variables, and one image name for filtering and identity

`imageName` (`entities.go:331`) strips the digest, then cuts at the **first** colon after the last slash (today: the
last), so a registry port still stays in the name and `golang:${GO_VERSION:-1.23}` gives `golang`, not
`golang:${GO_VERSION`. A tag holds no colon, so every reference that parses today keeps its name and ID. After D2, if
`imageName(ref)` contains `$` the reference yields nothing; otherwise the full reference is kept verbatim as a fact.
The same `imageName` result drives that check and the entity ID (`newDockerImageEntity`), so the two cannot
disagree.

### D4. Scanner errors

`scanner.Err()` is returned, so an over-long line fails the file instead of truncating it.

## Risks / Trade-offs

- A reference with a variable tag records `golang:${GO_VERSION}` as written, which reads as unresolved. It is what the
  file says, and identity is unaffected.
- A heredoc body line beginning `FROM` is read as an instruction (non-goal); such files are rare.

## Migration Plan

None. Junk entities drop out of the next listing and are marked `declaration_removed`; real images appear on the
next publish. The PR body states which IDs change.

## Open Questions

### Q1. Unresolved `${VAR}` in the image name: skip or resolve from `ARG` defaults?

Answered: **A**. Owner, relayed unchanged by the coordinator (t167) on 2026-12-26: "#890: A".

- **A (recommended): skip.** Smaller (D3 is one check). Version arguments keep their image, since tags are not
  identity. A whole image in an `ARG` (`FROM ${BASE}`) gets no entity, disclosed in the PR body.
- **B: resolve.** Substitute `$V`/`${V}` from `ARG V=default` lines before the first `FROM`, then skip what is still
  unresolved. Covers `FROM ${BASE}`, but needs `ARG` scoping and `${V:-x}` handling, and records the default even
  when `--build-arg` builds another image.
