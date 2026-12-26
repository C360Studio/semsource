# Dockerfile base images are read from each FROM instruction's image reference — tasks

## 0. Approval

- [ ] 0.1 Hold: OPEN-Q proposal awaits owner approval. Owner (or judge) approves `proposal.md`, `design.md` and the
  spec delta, with design.md Q1 answered.

## 1. Repro (each fails on main)

- [ ] 1.1 `handler/cfgfile` `ParseDockerfile` table test, expected images written by hand from Docker's FROM syntax:
  `--platform`, stage alias (also differently cased), `\` continuation with an interleaved comment, `# escape=`` `
  continuation, `golang:${GO_VERSION}` kept verbatim, `${BASE}` and `${REGISTRY}/app` absent, `as` lowercase.
- [ ] 1.2 Error cases: `FROM`, `FROM --platform alpine`, `FROM alpine 3.20`, `FROM a AS`, `FROM a AS b c`, a line over the scanner buffer.
- [ ] 1.3 Entity test: the `--platform` file yields the `golang` image ID that `FROM golang:1.23` yields; a manifest
  re-parse after a malformed edit marks nothing `declaration_removed`; editing `FROM golang:1.23` to
  `FROM golang:${GO_VERSION:-1.23}` keeps the ID, updates the reference and marks nothing stale. `imageName` cases
  (hand-written): `registry:5000/team/app:1.0`, `golang:${V:-1.23}`, `img@sha256:<hex>`, `img:1@sha256:<hex>`.

## 2. Implementation

- [ ] 2.1 `ParseDockerfile` logical-line reader, FROM grammar, alias and variable checks, scanner error, and
  `imageName` first-tag-colon cut (design D1–D4);
  `// spec:` citations on new and edited tests.
- [ ] 2.2 `openspec validate --all --strict`, `task lint` (exit code), `go test ./handler/cfgfile/...`,
  `go test -tags=integration ./handler/cfgfile/...`, `scripts/ateam test-spec --base origin/main`.
- [ ] 2.3 PR body: changed IDs, accepted limits (proposal § Non-goals).

## 3. Archive

- [ ] 3.1 Archive the change after the approving review record.
