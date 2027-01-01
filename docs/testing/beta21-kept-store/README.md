# A beta.20 store kept in place on beta.21's code (#959)

Settles the upgrade note of `v1.0.0-beta.21`. Run on 2027-01-01 on the mini (Intel Mac mini, x86_64), at Tier 0: one NATS
container and native binaries. beta.20 (SemEngine beta.1) filled an empty store once, then `main` (SemEngine beta.3)
started on it twice.

**It starts in place, but old document passages stay.** That is why the note asks for a reset.

| | beta.20 | `main`, first start | `main`, second start |
| --- | --- | --- | --- |
| Ready after | 26 s | 35 s | 6 s |
| Entities | 1,037 | 1,039 | 1,039 |
| Leftover passages, watched source | 0 of 486 | 66 of 486, all stale | 66 of 486, all stale |
| Leftover passages, `watch: false` source | 0 of 486 | 66 of 486, none stale | 66 of 486, none stale |
| Leftovers in the 40 rows of one `doc_context` question | 0 | 8, 4 per source | 8, 4 per source |

A leftover is a stored passage whose number is past its document's current passage count. The code answer and its entity
ID were the same in all three. Neither start of `main` logged an error; for the 35 s see
[below](#a-slow-first-start). The two new entities are the manifest and the
dependency of a Gradle script that beta.20 did not read (#845).

## A slow first start

On its first start `main` logged one body-read warning: the word index's read of one passage from the object store timed
out after about 10 s. The index read it again 30 s after its start and was then ready. Until then the status said
`embedding.ready: false`; afterwards the answers were the same `Run` handle and body, and 40 document rows with eight
leftovers.

**It is not new in SemEngine beta.3, and our own start sets it off. beta.21 has it; `main` fixed it afterwards
([below](#fixed-after-beta21-969)).** First starts on one beta.20 store, restored before
each, builds alternating, 2027-01-01 (the logs are kept on the mini, not here):

| Build | Starts with a read timeout | Word index ready |
| --- | --- | --- |
| `0dc57b41`, SemEngine beta.2 | 2 of 8 | 5 to 6 s, or 35 s after a timeout |
| `af7884ee`, SemEngine beta.3, which differs only by the pin | 5 of 8, then 4 of 8 | the same |
| `af7884ee` that does not store an unchanged passage again | 0 of 8, alternating with the 4 of 8 | 5 to 6 s |

These counts are too small to say whether the rate differs between beta.2 and beta.3; the code of this path does not.

- *What the read waits on.* nats.go v1.56.0 looks the object up (`jetstream/object.go:852`) and then subscribes to its
  chunks (`:947`). A second write of the same name in between deletes those chunks (`:803`), so nothing arrives and the
  read waits until its deadline. Alone, 400 of 400 reads of one object succeeded; while the same bytes were written again
  and again, 15 of 327 waited out their deadline.
- *Who writes.* SemSource stores every document passage again at each start, changed or not (`handler/doc/entities.go:500`),
  as beta.20 does. This test has the same documents in two sources, so each passage is written twice.
- *Why 35 s.* The word index allows 10 s for a read, then leaves that store alone until its next 30 s pass
  (SemEngine `graph/entitytext/body.go:17`, `processor/graph-lexical/bodies.go:13`).

## Fixed after beta.21 (#969)

A start now reads each document or code body first, and writes it only when the same bytes do not come back. Measured on
2027-01-01 on the same mini at Tier 0, one NATS container per start, each start on a fresh copy of the store, builds
alternating: `main` at `0503863e` against the fix at `cf41ec5c`.

| Kept store | `main`: starts with a read timeout | Fix | Word index ready without, with a timeout |
| --- | --- | --- | --- |
| beta.20 store, filled for this run | 0 of 8 | 0 of 8 | 5 to 6 s, none seen |
| beta.20 store of the runs above | 4 of 8 | 0 of 8 | 5 s, 35 s |
| The same store after one start of the fix | 0 of 2 | 0 of 2 | 5 s, none seen |
| Go code only, 2,014 bodies, filled by `main` | 1 of 6 | 0 of 6 | 10 s, 35 s |

- *No unchanged body is written.* On the last two stores, whose bodies were all current, a start of the fix added nothing
  to the body store's stream; a start of `main` added 1,688 messages and about 3,610. On the beta.20 stores the fix still
  writes the passages that beta.20 cut differently, 392 to 504 messages.
- *Code bodies caused the wait too.* Two of the five timeouts on `main` were reads of a code body.
- *The word index is ready no later.* On the kept stores every start of the fix was ready as fast as `main` without a timeout. Cold starts on
  899 Go files (10,298 code bodies), four of each: sources done in 14.2 to 14.5 s against 14.0 to 14.2 s, word index ready in
  40.7 to 40.8 s on both. So the sources finished about 0.3 s later with the fix.

The first row shows that the timeout depends on the store or on chance, so 0 of 8 alone proves little; that no write is
made is the stronger evidence.

**Left out of the table:** 12 starts on a larger Go-only store (10,298 code bodies). NATS dropped SemSource's connection
as a slow consumer and it exited with code 1 in 6 of 6 starts of `main` and 3 of 6 of the fix. This is a documented
limit (#351), not a new one: the test starts NATS without [`configs/nats.conf`](../../../configs/nats.conf), so
`max_pending` was the 64 MB default, and the shipped compose file sets 512 MB for this restart. These starts were not
run again at 512 MB. The fix wrote no body in any of its six; two of
its three exited starts also logged a read timeout.

## Inputs

| Input | Value |
| --- | --- |
| beta.20 binary | tag `v1.0.0-beta.20`, built from `git archive`; SHA-256 `4bdbd0e8…e259e196d` |
| `main` binary | `57bd63ad`, a clean build whose code is `main` at `af7884ee`; SHA-256 `5deed5e2…e35b40a62` |
| Documents | `ROADMAP.md`, `docs/spec`, `docs/integration` and `docs/adr` at the beta.20 tag, once per source |
| Code and config | `test/setup03a/fixtures/v1`, plus a two-file Gradle build the script writes |
| NATS | `nats:2.15.4-alpine@sha256:fa092d22…a523` |

## Run it again

[`check.sh`](check.sh) works in its own folder, so copy it to a scratch folder that holds three binaries:
`semsource-beta20`, `semsource-main`, and `passages`, built with
`go build -tags qualification -o passages ./docs/testing/beta21-kept-store/passages`. Then run `check.sh <repo root>`. It
stops under 11 GiB of free disk or when any container runs, writes to a new `run.XXXXXX` folder, and removes only the
container it created, by ID, with that container's anonymous volume.

[`console.txt`](console.txt) is the output of the recorded run without its first line, the folder name. The script fails
on a timeout, leftovers that are never all marked stale, a failed or empty answer and a changed answer.
[`check-test.sh`](check-test.sh) shows that with stubs, and that only the created container is removed.

## Earlier runs

- *2026-12-31, on SemEngine beta.2* (`main` at `2318894f`), with an earlier script: the same counts, ready in 26, 16 and
  16 s.
- *2027-01-01, same binaries, stopped at the first start of `main`.* `doc_context` answered without `nodes`. The script
  waited for `phase` and `index.ready` only, and the log shows the word index still in its initial build. At Tier 0 that
  index is `embedding.ready` in the status. The script now waits for it too, and the upgrade note asks users to.
- *2027-01-01, same binaries, complete:* the same counts, ready in 26, 10 and 7 s. The stub test then showed that
  unpacking the documents through a pipe could stop the script, so they go through a file, and the recorded run followed.

After the recorded run the script got one more guard: an empty answer now fails it. The
committed script then ran once more on the same binaries: exit 0, the same counts, ready in 25, 10 and 7 s.

## Limits

- Three complete runs on this code, at Tier 0, on SemSource's own documents.
- An `s3` source was not part of the run. That it marks leftovers stale with watching off is read from the code.
