# Injective commit, media and document entity IDs — tasks

## 0. Approval

- [ ] 0.1 Hold: OPEN-Q proposal awaits owner approval (judged at sha256:0181684a06b1; D4/D5 add the application fence after the round-3 ruling, §9)

## 1. Repro (each fails on main)

- [x] 1.1 Git: SHAs sharing seven characters give two commit IDs; `feature/x` and `feature-x-217d2bf5`, and `a.b@x.com` and `a-b@x.com`, stay distinct; `main` keeps its instance (`handler/git/handler.go:530`, `entities.go:39-215`).
- [x] 1.2 Doc and object store: the four folding paths and `2024.01/r.md` against `2024-01/r.md` give distinct document and passage IDs (`handler/doc/entities.go:87`, `:144`; `handler/objectstore/handler.go:250`).
- [x] 1.3 Size boundary: an ID at exactly 256 bytes stays encoded; two 300-byte-prefix paths stay distinct and within the limit; an over-long authority refuses the item with a count and a log (`entityid/entityid.go:69-88`).
- [x] 1.4 Media identity: two different images get distinct IDs and blob keys; an edit keeps one entity with the new hash; identical bytes at two paths are two entities (`handler/image/handler.go:184-216`, video and audio `:193-233`).
- [x] 1.5 Media roots: `/a/photos` and `/b/photos` in one image source, each with a `cover.png` of different bytes, are refused at validate, at runtime add, and by the handler, before any write (`internal/sourcespawn/collisions.go:177-312`).
- [x] 1.6 Media staleness: deleting a watched image marks it stale and re-creating it clears the mark; a deleted video marks its keyframes stale.
- [x] 1.7 Keyframes through the real extraction path (ffmpeg on generated clips, not timestamp lists injected into the reconciler): a shorter video marks the dropped frame stale; a scene cut moved 10s→12s, and 10.2s→10.6s, at the same frame count marks the old frame and gives the new one its own ID and blob key; in interval mode, a clip whose per-slot first frames move from 0s/1s/2s to 0.2s/1.2s/2.2s at equal count marks the old keyframes stale, and the new blob keys and parent references carry the moved times; a returning frame is cleared (`handler/video/handler.go:243-290`, `:425-489`).
- [x] 1.8 Extraction failure: a failed ffmpeg run, and an unreadable frame JPEG, leave a live keyframe live and a marked one marked, with the video recording `failed` (`handler/video/handler.go:469-489`).

## 2. Encoding (D1, D2)

- [x] 2.1 `entityid.EncodeInstance` and `BuildEncoded` (with the `Authority` method): escape rules, the `0` prefix, the `0h` SHA-256 form, an error past the limit; unit tests round-trip through a test-owned decoder and cover the `0`, `_`, `-` and empty cases.
- [x] 2.2 Commit instance is the full SHA on both builder paths and the edge hints; `shortSHA` stays for the two facts.
- [x] 2.3 Doc parent, passage, git author and git branch builders use `BuildEncoded` and refuse on error with a count and a log; delete `SanitizeInstance` and its tests.

## 3. Media (D3, D4, D5)

- [x] 3.1 Image, video and audio build the ID before any write; blob, thumbnail and keyframe keys come from system and instance; images drop `slugify(root)`.
- [x] 3.2 Media handlers refuse two roots with one system; add the sourcespawn test for one source's two paths.
- [x] 3.3 Owner triple on every media state; keyframes carry the video's file path; `pathOf` reads `source.MediaFilePath` (`processor/supersession/lifecycle.go:567`).
- [x] 3.4 Per-root lifecycle triggers after the seed (when watching) and on watch delete or create (template `processor/cfgfile-source/component.go:377-590`).
- [x] 3.5 Register `source.media.keyframe-extraction` and `source.media.keyframe` (`source/vocabulary/media.go`); the video publishes them per D5.
- [x] 3.6 Pass judgement for keyframes against the parent's list (`lifecycle.go:442-457` pattern); video-source triggers the pass when the published ID set changes.
- [x] 3.7 D6: `-copyts` and `-fps_mode passthrough` in every mode; interval mode uses the slot `select` instead of `fps`; append `showinfo` in every mode, parse `pts` and the time base, pair record k with `frame_<k+1>`, compute integer microseconds; the ID, blob key, reference and timestamp fact use it; drop the index × interval time and `formatTimestamp` from identity.
- [x] 3.8 D5 success check: contiguous frame files, count equal to `showinfo` records, every read succeeds, every frame timed, no shared time; otherwise `failed` with no keyframe entity or blob published.
- [x] 3.9 CI runs the 1.7 and 1.8 tests with ffmpeg present (install it in the test job if the runner lacks it; then run `task ui:image:release:test`).

## 4. Docs

- [x] 4.1 AGENTS.md identity table: "shortened commit SHA" becomes "full commit SHA"; the URL/document row names the encoded logical path.
- [x] 4.2 Identity-break and reseed note on #408 (commit, document, passage, author, branch, media and keyframe IDs; clear the media store).

## 5. Gates

- [x] 5.1 `task verify`; `go test -race -tags=integration ./entityid/... ./handler/... ./internal/sourcespawn/... ./processor/image-source/... ./processor/video-source/... ./processor/audio-source/... ./processor/supersession/...`.
- [ ] 5.2 `graph-event-reviewer` pass; review via `ateam review request`; archive after the approving record.

## 6. Review round 1 (codex REQUEST CHANGES at fb6133b, PR #492 comment 7290631784)

Where these fixes refine design.md text, this section is the record: design.md stays at the judged digest and
`proposal.md`'s decisions are unchanged.

- [x] 6.1 P1-1: every media blob key (original, thumbnail, keyframe) is `<kind>/<lowercase hex SHA-256 of the full
      entity ID>/<suffix>` (`mediaroots.BlobKey`), so keys stay distinct on a case-folding store. This refines D3's
      `<kind>/<system>/<instance>` text; the key is still derived from system and instance only.
- [x] 6.2 P1-2 (#515): a commit whose full-SHA ID cannot fit is refused, logged and counted; no shortened commit ID
      is published.
- [x] 6.3 P1-3 (#518): before publishing an ok video, video-source reads the stored video by exact ID; a differing
      listing (or failed read, or unjudged earlier change) is a change. The source polls the exact read until the
      graph holds the new listing (bounded), then triggers the pass; a cancelled publish, superseded or unapplied
      wait, or refused trigger leaves the change unjudged so the next publish triggers again. This replaces D5's
      in-memory set.
- [x] 6.4 P1-4: a listing is the references plus `source.media.keyframe-count`; a count of zero is an empty listing
      whatever references remain (`graph.KeyframeListing`). The seed reconciles a video whose stored listing
      differs, removing stale references; an unchanged restart still skips reconcile (#336 D4).
- [x] 6.5 P2-5: media presence follows the media walk (`inroot`): real directories down to the file, not a
      directory, a link only inside the root.
- [x] 6.6 P2-6 (#517): a missing path takes a filesystem reason (`file_deleted` from a delete trigger, else
      `path_missing`) whatever the trigger's reason; `keyframe_removed` is only for an unlisted keyframe of a present
      video.
- [x] 6.7 P2-7 (#516, counting half): media refusals are counted on seed and watch and shown in the source's status
      ErrorCount.
- [x] 6.8 #516 (judge placement, gates #408): `MaxAuthorityPairLen` reserves the 66-byte hashed instance (83-byte
      pair, was 141), so under any validated authority a media, doc, passage or object-store name is hashed, never
      refused; refusal counts stay wired. Git systems are uncapped, so git refusals remain reachable and counted.

## 7. Q1 ruling: eventual keyframe marking (PR #492, after the revised proposal is judged)

- [x] 7.1 Synchronized `-race` test, failing at 497004a: hold the A-only listing write past the first wait budget,
      release it with no publish, seed or other pass; B gets `keyframe_removed` and A stays live.
- [x] 7.2 `judgeWhenApplied` re-arms with capped backoff while its change is current and the component runs, and
      retries a refused trigger; the 2-minute `// shortcut:` is removed.

## 8. Codex round 2 and the write-stamp ruling (PR #492)

- [x] 8.1 A seed whose extraction failed or was skipped reconciles stored keyframe edges away and triggers no pass;
      real-NATS test fails at c120e65.
- [x] 8.2 A watch-disabled source triggers no keyframe pass from its seed (D4); component test fails at c120e65.
- [x] 8.3 Adoption note shows the digest blob-key layout; PR body names the NATS keyframe tests.
- [x] 8.4 Tests for both write-stamp scenarios (1 -> 2 -> 1 with an unrelated revision bump while held; a missing
      parent with its first publish held), each failing at c120e65.
- [x] 8.5 `source.media.keyframe-publication` stamp and the applied-means-own-stamp-and-listing rule (D5).

## 9. Round-3 ruling: the application fence (PR #492)

- [ ] 9.1 Tests, each failing at ffed4ad: a dropped keyframe whose first write applies after the final parent and the
      first pass (lane-ordered component test); a restart with writes still queued, against retained NATS, plus the
      frozen-source guard.
- [ ] 9.2 The fence (GRAPH last sequence after settle, graph-ingest consumers' ack floor) gates the keyframe worker's
      pass and the settled seed's sweep; upstream ask for a SemEngine applied watermark.
