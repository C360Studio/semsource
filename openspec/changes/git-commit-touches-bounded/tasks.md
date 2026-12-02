## 0. Approval

- [ ] 0.1 Hold: OPEN-Q proposal awaits owner approval

## 1. Shallow-boundary commits (D1)

- [ ] 1.1 Test first: in `handler/git`, a scratch repository of three commits each adding one file, cloned `--depth 1` through `file://`. Premise: `parseGitLog` collects every listed path (`handler/git/handler.go:527`) and the boundary commit lists the whole tree. Check: `go test -run TestIngest_ShallowBoundaryCommitClaimsNoTouches ./handler/git/` — the one commit entity has zero `touches` triples, one `commit-touches-omitted` = `shallow-boundary`, and its SHA, subject and authored-by triples; the same clone with a linked worktree (`git worktree add`) ingests the same way; a depth-one clone whose boundary tree holds 1,001 files is marked `shallow-boundary`, never `over-limit` (precedence).
- [ ] 1.2 Implement: read `git rev-parse --git-path shallow` once in `listCommits` (missing file = not shallow; other read errors fail the ingest), mark matching records, leave their `TouchedFiles` empty and set the marker. Register `source.git.commit-touches-omitted` (D4) and add it to both git vocabulary tests. Check: 1.1 passes; `go test ./handler/git/ ./source/vocabulary/`.

## 2. The bound (D2, D3)

- [ ] 2.1 Test first: full scratch repositories whose second commit adds 1,001 files and exactly 1,000 files; the byte bound through the bounding function with synthetic paths (a file name cannot be that long on disk): 512 paths of 512 bytes (exactly 262,144) keep all 512, and the same with one byte more is `over-limit`. Check: `go test -run TestIngest_CommitTouchesBound ./handler/git/` — literal counts per scenario in the spec delta; the 1,001-file entity marshalled through `entitypub.PayloadFromState` and `message.NewBaseMessage` is under 1,048,576 bytes; an ordinary two-commit repository touches 2 and 1 files with no marker.
- [ ] 2.2 Implement: constants `maxTouchedPaths = 1000`, `maxTouchedPathBytes = 262144` in `handler/git` with the `// shortcut:` for an over-long subject (design Risks); over either, no `touches`, marker `over-limit`. Check: 2.1 passes; mutation via `task mutate:check` on the bound comparisons and the shallow lookup, reporting detection or survivors.

## 3. Documents and gates

- [ ] 3.1 ROADMAP beta.12 bullet: a shallow-boundary or bulk commit carries no `touches` and is marked. Check: `task lint`, `task spec:check`, `go test ./...`.

## 4. Close

- [ ] 4.1 Archive the change once the review record approves.
