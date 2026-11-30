# Injective commit, media and document entity IDs — tasks

## 0. Approval

- [ ] 0.1 Hold: OPEN-Q proposal awaits owner approval

## 1. Repro (each fails on main)

- [ ] 1.1 Git: two SHAs sharing seven characters give two commit IDs; `a.b@x.com`/`a-b@x.com` and `feature/x`/`feature-x` stay distinct; `main` keeps its instance (`handler/git/handler.go:530`, `entities.go:39-215`).
- [ ] 1.2 Doc and object store: the four folding paths, and `2024.01/r.md` against `2024-01/r.md`, give distinct document and passage IDs (`handler/doc/entities.go:87`, `:144`; `handler/objectstore/handler.go:250`).
- [ ] 1.3 Media: two different images get distinct IDs and blob keys; an edit keeps one entity with the new hash; identical bytes at two paths are two entities (`handler/image/handler.go:184`, video and audio `:193`).
- [ ] 1.4 Media staleness: deleting a watched image marks it stale and re-creating clears it; a deleted video marks its keyframes stale.

## 2. Identity (D1, D2, D3)

- [ ] 2.1 Commit instance is the full SHA on both builder paths and the RawEntity edge hints; `shortSHA` stays for the short-SHA and branch `head_sha` facts.
- [ ] 2.2 The seven `SanitizeInstance` sites use `SanitizeSegment`; delete `SanitizeInstance` and its tests.
- [ ] 2.3 Media instance from `SanitizeSegment(filepath.ToSlash(relPath))` in image, video and audio; blob, thumbnail and keyframe keys and keyframe instances follow.

## 3. Staleness (D4)

- [ ] 3.1 Image, video and audio sources append the lifecycle owner triple; keyframes carry their video's media file path.
- [ ] 3.2 Each media source triggers the pass per root after its seed (only when watching) and on a watch delete or create (template `processor/cfgfile-source/component.go:377-590`).
- [ ] 3.3 `supersession.pathOf` reads `source.MediaFilePath` (`processor/supersession/lifecycle.go:567`).

## 4. Docs

- [ ] 4.1 AGENTS.md identity table: "shortened commit SHA" becomes "full commit SHA".
- [ ] 4.2 Identity-break and reseed note (commit, document, author, branch and media IDs; clear the media store) on #408 for the beta.12 adoption note and ROADMAP.
- [ ] 4.3 File the follow-up issue for keyframes an edit drops (design Open Question 1).

## 5. Gates

- [ ] 5.1 `task verify`; `go test -race -tags=integration ./handler/... ./processor/image-source/... ./processor/video-source/... ./processor/audio-source/... ./processor/supersession/...`.
- [ ] 5.2 `graph-event-reviewer` pass; review via `ateam review request`; archive after the approving record.
