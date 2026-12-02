# A git commit entity states only the files it knows it touched, within a bounded path count and size

Approved-by: Coby Leuschke (2026-12-02) sha256:cf1d1bef6e3b
Track: design (adds a spec Requirement and a registered predicate).

## Why

A remote `repo` source is cloned with `--depth 1` (`workspace/workspace.go:200`), so the first-cloned HEAD is a
shallow boundary: git has no parent for it and `git log --name-only` (`handler/git/handler.go:503`) lists its whole
tree. `IngestEntityStates` copies that list into `TouchedFiles` (`:249`) and `CommitEntity.Triples` emits one
`source.git.commit-touches` triple per path (`handler/git/entities.go:128`). On the mini (#523, #407) semengine's
boundary commit `32c14eca` touches 1 file on GitHub but "touches" 3,475 here; the message passes NATS `max_payload`
(1 MiB), the publish is terminal, `seed_lost: 1` holds the manifest at `degraded`
(`processor/source-manifest/status.go:138`) and every consumer gating on `ready` (ADR-109) waits forever. Measured on
this tree: a commit message is about 2 KiB plus about 260 bytes and the path per `touches` triple, so any commit over
roughly 3,500 paths (a genuine root, a vendoring commit, a mass reformat) is lost the same way in a full clone.

## What Changes

- **A shallow-boundary commit emits no `touches`.** Its parent is unknown, not empty; the commit entity is still
  published with its SHA, author, subject and authored-by. This reason takes precedence over size.
- **A commit with more than 1,000 paths or more than 262,144 bytes of summed path text emits no `touches`**
  (equality is within bounds), including a genuine root commit. The changed-path list a commit entity carries is then
  bounded in count and summed bytes whatever the repository holds; a commit subject is not bounded (design Risks).
- **Either omission is stated** by a new string predicate `source.git.commit-touches-omitted`, object
  `shallow-boundary` or `over-limit`; a commit that carries `touches` carries its complete set.
- Consumers: SemTeams and SemDragon read commit history through graph query and MCP; a query for the commits that
  touched a file no longer returns a shallow-boundary or bulk commit, and can see why from the marker.

## Capabilities

`entity-publish-integrity`: one ADDED requirement.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another. Each option below is the one the
judge ruling on #525 (https://github.com/C360Studio/semsource/pull/525#issuecomment-7344419543) chose.

- When SemSource's own shallow clone (or any shallow checkout) reaches its first commit, that commit is stored without
  a list of changed files, instead of claiming it changed every file in the repository, however large its tree.
- When one commit changes more than 1,000 files, or more than 256 KiB (262,144 bytes) of file names, it is stored without any list of
  changed files rather than with the first part of the list; a file-history question will not find that commit.
- Both cases are marked on the commit with a new fact, `commit-touches-omitted`, saying which case applied, so a reader
  can tell "not listed" from "changed nothing". This adds one predicate to the vocabulary #444 is moving.
- A file name that is not valid UTF-8, or holds a quote, backslash or control character, is stored in git's own quoted
  form (for example `"\376"`), so two such names stay distinct and a reader can recover the bytes; every other name is
  stored exactly as git keeps it.

## Non-goals

Deepening or unshallowing clones; a general size guard in the publisher for every handler; removing `touches` already
stored for a small shallow-boundary commit (beta.12 already requires a fresh reseed, #453); SemEngine. Every new or
modified test carries a `// spec:` citation and asserts literal expected values.
