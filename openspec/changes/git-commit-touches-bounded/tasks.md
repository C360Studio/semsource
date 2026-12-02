## 0. Approval

- [x] 0.1 Judge approved the proposal and design.

## 1. Shallow-boundary commits (D1)

- [x] 1.1 Test first: in `handler/git`, a scratch repository of three commits each adding one file, cloned `--depth 1` through `file://`. Premise: `parseGitLog` collects every listed path (`handler/git/handler.go:527`) and the boundary commit lists the whole tree. Check: `go test -run TestIngest_ShallowBoundaryCommitClaimsNoTouches ./handler/git/` — the one commit entity has zero `touches` triples, one `commit-touches-omitted` = `shallow-boundary`, and its SHA, subject and authored-by triples; the same clone with a linked worktree (`git worktree add`) ingests the same way; a depth-one clone whose boundary tree holds 1,001 files is marked `shallow-boundary`, never `over-limit` (precedence).
- [x] 1.2 Implement: read `git rev-parse --git-path shallow` once in `listCommits` (missing file = not shallow; other read errors fail the ingest), mark matching records, leave their `TouchedFiles` empty and set the marker. Register `source.git.commit-touches-omitted` (D4) and add it to both git vocabulary tests. Check: 1.1 passes; `go test ./handler/git/ ./source/vocabulary/`.

## 2. The bound (D2, D3)

- [x] 2.1 Test first: full scratch repositories whose second commit adds 1,001 files and exactly 1,000 files; the byte bound through the bounding function with synthetic paths (a file name cannot be that long on disk): 512 paths of 512 bytes (exactly 262,144) keep all 512, and the same with one byte more is `over-limit`. Check: `go test -run TestIngest_CommitTouchesBound ./handler/git/` — literal counts per scenario in the spec delta; the 1,001-file entity marshalled through `entitypub.PayloadFromState` and `message.NewBaseMessage` is under 1,048,576 bytes; an ordinary two-commit repository touches 2 and 1 files with no marker.
- [x] 2.2 Implement: constants `maxTouchedPaths = 1000`, `maxTouchedPathBytes = 262144` in `handler/git` with the `// shortcut:` for an over-long subject (design Risks); over either, no `touches`, marker `over-limit`. Check: 2.1 passes; mutation via `task mutate:check` on the bound comparisons and the shallow lookup, reporting detection or survivors.

## 3. Documents and gates

- [x] 3.1 ROADMAP beta.12 bullet: a shallow-boundary or bulk commit carries no `touches` and is marked. Check: `task lint`, `task spec:check`, `go test ./...`.

## 4. Review round 1 (REQUEST CHANGES at `cfeeb6b`, https://github.com/C360Studio/semsource/pull/525#issuecomment-7345125458)

- [x] 4.1 Test first, then implement (finding 1): count and publish the paths git stores. Premise: `parseGitLog` read `--name-only` display lines, quoted under `core.quotePath` and whitespace-trimmed (`handler/git/handler.go:593`, `:603` at `cfeeb6b`). Fix: `git log -z --raw --no-abbrev` with NUL-separated header fields; each path is the token after a fixed-shape raw status token, so a path is never read as a header; anything else fails the parse. Check: `TestIngest_CommitTouchesCountRawPaths` (400 names of 3 digits + 60 x 日 under `core.quotePath=true`, 73,200 raw bytes: 400 touches, no marker; 1,000 numbered files plus one named a space: `over-limit`; names ` `, `\nlead`, `COMMIT <40 hex>`, `:100644 100644 x y M`: one commit touching exactly those) and `TestParseGitLog_RefusesWhatItCannotFrame`.
- [x] 4.2 Test first, then implement (finding 2): one boundary state for walk and classification. Premise: the shallow file was read once, after the walk (`:587`). Fix: read it before and after; use the walk only when both agree, else retry, failing after 3 walks. Check: `TestIngest_ShallowBoundaryMovedDuringWalk` with a stub git on `PATH` that unshallows a depth-one clone right after the first walk (`deepen`) or cuts a full clone to depth one right before it (`shallow`); `add c` is the marker alone or exactly `[c.txt]`.
- [x] 4.3 Test first, then implement (finding 3): `--root` (with `--no-renames`, `--no-color`, `--no-show-signature`), so `log.showRoot`, `diff.renames`, color and `log.showSignature` do not change the listing. Check: `TestIngest_CommitTouchesBound` under `log.showRoot=false` and `diff.renames=true`: the genuine root touches `[a.go b.go]`, a rename touches `[b.go c.go]`.
- [x] 4.4 Non-blocking: the bounds govern raw path bytes; JSON escaping can grow a path up to sixfold (1,000 paths of 200 ampersands, 203,000 raw bytes, marshalled to 1,425,113 bytes), so the ~520 KiB worst case in design D3 holds only for paths JSON writes unescaped, and such a commit, like one with a subject over about 500 KiB, can still exceed `max_payload`. Recorded in the `// shortcut:` beside the bound and the spec delta. `design.md` itself is unchanged: editing it stales the approved digest and fails `task spec:check`; correcting D3's text there needs a fresh approval.

## 5. Review round 2 (REQUEST CHANGES at `86f46ef`, https://github.com/C360Studio/semsource/pull/525#issuecomment-7345679046)

- [x] 5.1 Test first, then implement (finding 2): pin the walk to the classified boundary. Premise: 4.2's before/after compare accepts a walk when a fetch cuts a full clone to depth one just before it and unshallows it just after, since both reads see a full clone (`handler/git/handler.go:575` at `86f46ef`). Fix: read the shallow file once, hand that snapshot to the walk as `GIT_SHALLOW_FILE` (an empty file for a full clone) and classify against the same snapshot; the compare and retry are removed. Check: `TestIngest_ShallowBoundaryMovedDuringWalk/both` (exactly `[c.txt]` or the marker alone), with `deepen` and `shallow` unchanged.
- [x] 5.2 Test first, then implement (finding 3): `--ignore-submodules=none`, so `diff.ignoreSubmodules=all` does not hide a changed gitlink. Check: `TestIngest_CommitTouchesBound` adds a gitlink `module` under that setting and asserts touches exactly `[module]`.
- [ ] 5.3 Finding 1, open: a non-UTF-8 name (bytes `FE`, `FF`) becomes U+FFFD in the JSON message, so two names collapse into one. Choosing a reversible string form is a design question, posted on #525 for a ruling; once ruled, `design.md` takes it and needs a fresh approval.

## 6. Close

- [ ] 6.1 Archive the change once the review record approves.
