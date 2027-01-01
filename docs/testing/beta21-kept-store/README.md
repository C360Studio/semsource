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
stops under 11 GiB of free disk or when any container runs, writes to a new `run.XXXXXX` folder, and removes only the
container it created, by ID, with that container's anonymous volume.

## The script changed after the run

[`console.txt`](console.txt) is the output of the recorded run, made with an earlier `check.sh` and `passages`. That
script used fixed container, volume and folder names and removed them whoever had made them; no container or volume
existed when it ran. It could also exit 0 when the leftovers were never all marked stale or the code answers differed,
and `passages` could print partial counts if its read was cut short. The console shows that the first two did not happen:
all 66 are stale, and the "same code answer" line is there. The third leaves no line of its own; the counts are complete
by their agreement, 486 passages per source in all three starts.

The committed script fails in each of those cases. [`check-test.sh`](check-test.sh) shows it with stubs: a failed
`docker ps`, create, start or removal, a timeout, a failed read, unmarked leftovers and a changed answer each exit
non-zero, a healthy run exits 0, an existing file stays, and nothing but the created container is removed. The committed
script has not been run against a real stack, and the change to `passages` has only been compiled.

## Limits

- One complete run, at Tier 0, on SemSource's own documents. Two earlier attempts stopped on faults in the script.
- `main` changed after `2318894f` (#960, #955): status, health and polling, not what is stored. Not run again on it.
- An `s3` source was not part of the run. That it marks leftovers stale with watching off is read from the code.
