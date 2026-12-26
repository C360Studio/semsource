# Dockerfile base images are read from each FROM instruction's image reference — tasks

## 0. Approval

- [x] 0.1 Owner (or judge) approves `proposal.md`, `design.md` and the
  spec delta, with design.md Q1 answered.

## 1. Repro (each fails on main)

- [x] 1.1 `handler/cfgfile` `ParseDockerfile` table test, expected images written by hand from Docker's FROM syntax:
  `--platform`, stage alias (also differently cased), `\` continuation with an interleaved comment, `# escape=`` `
  continuation, `golang:${GO_VERSION}` kept verbatim, `${BASE}` and `${REGISTRY}/app` absent, `as` lowercase.
- [x] 1.2 Error cases: `FROM`, `FROM --platform alpine`, `FROM alpine 3.20`, `FROM a AS`, `FROM a AS b c`, a line over the scanner buffer.
- [x] 1.3 Entity test: the `--platform` file yields the `golang` image ID that `FROM golang:1.23` yields; a manifest
  re-parse after a malformed edit marks nothing `declaration_removed`; editing `FROM golang:1.23` to
  `FROM golang:${GO_VERSION:-1.23}` keeps the ID, updates the reference and marks nothing stale. `imageName` cases
  (hand-written): `registry:5000/team/app:1.0`, `golang:${V:-1.23}`, `img@sha256:<hex>`, `img:1@sha256:<hex>`.

## 2. Implementation

- [x] 2.1 `ParseDockerfile` logical-line reader, FROM grammar, alias and variable checks, scanner error, and
  `imageName` first-tag-colon cut (design D1–D4);
  `// spec:` citations on new and edited tests.
- [x] 2.2 `openspec validate --all --strict`, `task lint` (exit code), `go test ./handler/cfgfile/...`,
  `go test -tags=integration ./handler/cfgfile/...`, `scripts/ateam test-spec --base origin/main`.
- [x] 2.3 PR body: changed IDs, accepted limits (proposal § Non-goals).

## 3. Review round 1 (REQUEST CHANGES at f3678a7; coordinator routing under the owner's real-world filter)

- [x] 3.1 A terminal escape preceded by the escape character does not continue the line, as BuildKit's
  `([^e])e[ \t]*$|^e[ \t]*$`, for `\` and `` ` `` (`TestParseDockerfile_FromShapes/doubled_*`,
  `TestIngestEntityStates_DockerfileWindowsSpellingsKeepTheListing/doubled_backslash_destination`).
- [x] 3.2 One leading UTF-8 byte order mark is stripped before directive and instruction recognition
  (`TestParseDockerfile_FromShapes/byte_order_mark_*`, `.../byte_order_mark`).

## 4. Archive

- [x] 4.1 Archive the change after the approving review record.
