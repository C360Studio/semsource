# Tasks: smaller MCP replies and short IDs

## 0. Approval

- [x] 0.1 Proposal approved by the owner

## 1. Tests first (`processor/mcp-gateway`)

- [x] 1.1 Short form table with hand-written IDs: code, passage, `.github/a.md`, a hashed path, a path with a space, another
  authority, config and document entities. Fuzz: a shortened ID always expands to the ID it came from.
- [x] 1.2 Recognition table: `java.util.List`, `java.class.path`, `semengine#932`, `#12`, `issue #932`, `README.md#3`.
- [x] 1.3 Following: one match, two, none, a failed lookup, with and without `repository`; full IDs unchanged. Two matches
  and a failed lookup send no second request.
- [x] 1.4 Replies: no `class`; no `fragment`; the shared note once; differing notes both; two seeds with one short form.
- [x] 1.5 `code_impact` asks for `impact` alone, and its node's ID gets the body from `code_context`.

## 2. Implementation (`processor/mcp-gateway`)

- [x] 2.1 `class`, `fragment`, notes and the `code_impact` request (cuts 1 to 4).
- [x] 2.2 Short IDs out, and the lookup in (cut 5).
- [x] 2.3 Tool descriptions; `TestToolsListSchemaBudget` passes at 11,264 B without raising it.
- [x] 2.4 Integration test on a real graph: two repositories sharing a passage ID and a code ID, and one entity whose
  source is not configured. HTTP replies keep `class` and `fragment`.
- [x] 2.5 `docs/integration/mcp-quickstart.md`, `rank-diff.sh`'s header, and `ROADMAP.md`'s breaking note.

## 3. Live run (approved with this proposal; one stack at a time on the mini)

Six legs with `run-legs.sh`: `rel`, OSH with history, and `dogfood`, each at Tier 0 and Tier 1, from empty stores. Start
at 15 GiB free, stop at 11, remove only what the run created.

- [x] 3.1 Bytes per set against `main`'s, with no entry lost and no wrong assertion.
- [x] 3.2 Relationship band at 5 of 7 or better; OSH and dogfood regression verdicts unchanged. Dogfood is graded with the
  question set the beta.20 legs used, so D10 compares.
- [x] 3.3 Every distinct ID the run returned, passed back once without `repository`: each answers its own entity or is
  refused naming its repository. Every refused one, passed again with `repository`, answers its own entity.
  (The sem\* Tier 0 IDs were followed on the Tier 1 store; see the summary.)
- [x] 3.4 Time of a followed short ID against the same full ID; over 500 ms more goes back to the owner.
- [x] 3.5 `SUMMARY-935-*.md`, and `ROADMAP.md` row 2 with the new figures.

## 3b. Review round 1: a file name was taken for a short ID

- [x] 3b.1 `python.component.ts` and `rust.module.ts` reach the query again in both code tools. A code ID's last part starts
  with its file's path, so it always has a dash; three parts whose last has none are an ordinary query, and an entity
  that would read so keeps its full ID. This also returns `java.class.path` and `c.file.Close` to what they were.
- [x] 3b.2 Tests: both tools with and without `repository`, the file's returned short ID, every extension the parsers read, and
  the real name index.
- [x] 3b.3 `follow.py` encodes a path that starts with `0` or `-` as `entityid` does.
- [x] 3b.4 No saved ID lacks the dash, so the published bytes stand.

## 4. Close

- [x] 4.1 `task verify`, integration tests with `-race`, `scripts/ateam test-spec --base origin/main`, specialist review.
- [ ] 4.2 Archive this change after the approving review record.
