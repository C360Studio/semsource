# A beta.20 store kept in place on beta.21's code (#959)

Settles the upgrade note of `v1.0.0-beta.21`. Run on 2026-12-31 on the mini (Intel Mac mini, x86_64), at Tier 0: one NATS
container and native binaries. beta.20 filled an empty store once, then `main` started on it twice.

**It starts in place, but old document passages stay.** That is why the note asks for a reset.

| | beta.20 | `main`, first start | `main`, second start |
| --- | --- | --- | --- |
| Ready after | 26 s | 16 s | 16 s |
| Entities | 1,037 | 1,039 | 1,039 |
| Leftover passages, watched source | 0 of 486 | 66 of 486, all stale | 66 of 486, all stale |
| Leftover passages, `watch: false` source | 0 of 486 | 66 of 486, none stale | 66 of 486, none stale |
| Leftovers in the 40 rows of one `doc_context` question | 0 | 8, 4 per source | 8, 4 per source |

A leftover is a stored passage whose number is past its document's current passage count. The code answer and its entity
ID were the same in all three. Neither start of `main` logged an error. The two new entities are the manifest and the
dependency of a Gradle script that beta.20 did not read (#845).

## Inputs

| Input | Value |
| --- | --- |
| beta.20 binary | tag `v1.0.0-beta.20`, built from `git archive`; SHA-256 `4bdbd0e8…e259e196d` |
| `main` binary | `a2f0cfab`, whose code is `main` at `2318894f`; SHA-256 `5a1b0563…04a974e3c`. Go stamped it `+dirty`: the release documents were being edited in the checkout |
| Documents | `ROADMAP.md`, `docs/spec`, `docs/integration` and `docs/adr` at the beta.20 tag, once per source |
| Code and config | `test/setup03a/fixtures/v1`, plus a two-file Gradle build the script writes |
| NATS | `nats:2.15.4-alpine@sha256:fa092d22…a523` |

## Run it again

[`check.sh`](check.sh) works in its own folder, so copy it to a scratch folder that holds three binaries:
`semsource-beta20`, `semsource-main`, and `passages`, built with
`go build -tags qualification -o passages ./docs/testing/beta21-kept-store/passages`. Then run `check.sh <repo root>`. It
stops under 11 GiB of free disk or when any container runs, and removes the container and volume it made.
[`console.txt`](console.txt) is the output of this run.

## Limits

- One complete run, at Tier 0, on SemSource's own documents. Two earlier attempts stopped on faults in the script.
- `main` changed after `2318894f` (#960, #955): status, health and polling, not what is stored. Not run again on it.
- An `s3` source was not part of the run. That it marks leftovers stale with watching off is read from the code.
