# v1.0.0-beta.17 released image: the dogfood band and the relationship band (#663)

Step 4 of #663: the beta.16 regrade ([`SUMMARY-beta16-regrade.md`](SUMMARY-beta16-regrade.md), #657) repeated on the
**released** `v1.0.0-beta.17` image, with the same corpora, configs, question sets and harness. **#660 shows up in the
relationship band: R01 and R02 now find their semsource callers, and R07 finds its governing docs once the doc links
land. Relationship 1/7 → 3/7 at the harness's ready gate, 4/7 once doc links are reconciled. Dogfood stays 33/36 and
the inventory stays 2/11 with 2 wrong assertions.**

**At `ready`, the doc links are not there yet.** `run.sh` starts asking once `phase: ready`, `index.ready` and
`embedding.ready` all hold. On both bands the links-only pass that writes doc-to-code links succeeded only *after*
that gate. Its retries and timing are as the beta.17 release notes describe, and no status field reports it.
- **Dogfood:** the links landed while the questions were being asked, in both legs that were asked at the gate.
- **Relationship band:** the last question completed at 03:09:36, and the successful reconcile followed at 03:11:20.

So each band is reported at the harness's gate and again **settled**, re-asked after the log records
`doc links reconciled` with `error: null`.
- **Relationship band:** the gate run and the settled run share one store, `semrel17`.
- **Dogfood:** the headline scored run used `semb17`. The same-store pair is the timed and settled runs on a second
  fresh project, `semb17b`.

**Date:** 2026-12-10 (UTC). **Machine:** the Intel Mac mini (i7-8700B, x86_64/Darwin), beside the live dogfood stack,
which was already on beta.17 (step 3) and was never named by these commands. **Image:**
`ghcr.io/c360studio/semsource:1.0.0-beta.17@sha256:c5a8cc1a830a1c990ed6a39d99e6765589736718a8c75562dc0f7c0fcd77364f`,
publish run [48456626681](https://github.com/C360Studio/semsource/actions/runs/48456626681), tag on `d2ef512`.

## Dogfood band

The corpus, config and question set are those of the beta.16 regrade:
- **Corpus:** `git archive 758a805` minus `scripts/scorecard`. Tree hash `b4c2cfd9026b20b5`, rechecked.
- **Config:** [`beta15-tier0/tier0.json`](beta15-tier0/tier0.json).
- **Question set:** [`beta16-tier0/questions-v8-d10-86626c0.json`](beta16-tier0/questions-v8-d10-86626c0.json).
- **Stack:** `docker-compose.yml` + [`beta17-tier0/compose.semb17.yml`](beta17-tier0/compose.semb17.yml), with fresh NATS storage for each project.

| | beta.16 | **beta.17 scored** (`semb17`) | beta.17 timed (`semb17b`) | **beta.17 settled** (`semb17b`) |
|---|---|---|---|---|
| score | 33/36 | **33/36** | 33/36 | **33/36** |
| misses | X02, L02, L07 | X02, L02, L07 | X02, L02, L07 | X02, L02, L07 |
| entities | 7,828 | 7,828 | 7,828 | 7,828 |
| context bytes | 645,737 | **649,947 (+4,210)** | 648,115 | **651,581 (+5,844, +0.9%)** |
| answers with linked `mentions` | 0 | 9 of 16 `doc_context` | 6 | **14 of 16 (82 mentions)** |
| tools/list schema | 10,175 B | 10,175 B | 10,175 B | 10,175 B |

Results: [`beta17-tier0-dogfood-B.json`](beta17-tier0-dogfood-B.json) (scored),
[`beta17-tier0/beta17-tier0-dogfood-B-timed.json`](beta17-tier0/beta17-tier0-dogfood-B-timed.json),
[`beta17-tier0/beta17-tier0-dogfood-B-linked.json`](beta17-tier0/beta17-tier0-dogfood-B-linked.json) (settled). Per band:
[`beta17-tier0/compare-dogfood.txt`](beta17-tier0/compare-dogfood.txt).

**Every changed byte is attributed.** In all 36 answers of the scored and the settled run, removing three things
leaves the answer equal to beta.16's, once the authority hash is normalized. The three are passages'
`relations.mentions`, the top-level `unlinked_mentions`, and the text of `note`.
- The 6 `code_impact` answers carry beta.17's longer function-dependents note: +180 B each, 1,080 B in all.
- The rest is `doc_context`. Mentions that now resolve move out of `unlinked_mentions` into the passage's
  `relations.mentions`, with path and line. That nets +3,130 B scored and +4,764 B settled.

**Which answers had links depended on when they were asked.** The `semb17b` leg's harness output was timestamped
([`beta17-tier0/evidence/semb17b-run-timestamped.txt`](beta17-tier0/evidence/semb17b-run-timestamped.txt)), and the
links-pass records of both legs were kept ([`beta17-tier0/evidence/links-pass.jsonl`](beta17-tier0/evidence/links-pass.jsonl)).
- **Timed leg.** The gate passed at 02:56:12, and D01–D10 had all answered by 02:56:33. Three links-only passes
  failed their revision fence (`min_revision 7828 is above the indexed revision …`), and the retry reconciled
  139 passages at 02:56:34. N02 onward carry links, and D01–D10 carry none.
- **Scored leg.** It was not timestamped. Its answers match the settled ones from D08 on and have none before it.
  The same 139-passage reconcile is logged there at 02:53:08, during the run (02:51:45–02:53:50).

**Latency is not compared.** Each dogfood leg ran while the live stack worked after its recreate, at 130–260% CPU
in each of its semsource and NATS containers. beta.16's scored run also ran under live load. The medians are in
`compare-dogfood.txt` for the record only.

## Relationship band and the inventory question

This band ran exactly as `SUMMARY-rel-v1.md` "How it ran". It used
[`rel-v1-beta17/compose.rel17.yml`](rel-v1-beta17/compose.rel17.yml), project `semrel17`, in place of
`compose.rel.yml`. `corpus-rel.sh` rebuilt the corpus at the same pins, and the store held 42,918 entities, as
on beta.16.

| Q | beta.16 | **beta.17 scored** | **beta.17 settled** | Context bytes (16 → 17 settled) | What changed |
|---|---|---|---|---|---|
| R01 | miss | **correct** | **correct** | 12,575 → 23,489 | 26 semsource dependents (`buildBodyResolver`, `bodyResolver`, tests), `linked_by: import_path_and_symbol`; total 34 → 60, `complete: true`; note +180 |
| R02 | miss | **correct** | **correct** | 2,211 → 7,484 | 13 semsource dependents (`resolveCodeFile`, `Resolve`, tests); total 3 → 16; control `fuseSeeds` still found; note +180 |
| R03 | miss | miss | miss | 1,591 → 1,591 | nothing (byte-identical once the authority hash is normalized) |
| R04 | correct | correct | correct | 41,025 → 43,155 | 37 linked `mentions`, `unlinked_mentions` smaller; unchanged when scored |
| R05 | miss | miss | miss | 6,955 → 6,955 | nothing |
| R06 | miss | miss | miss | 7,048 → 7,048 | nothing |
| R07 | miss | miss | **correct** | 4,098 → 5,676 | scored: semsource's `buildPayloadRegistry` gains 4 callees at semengine paths (`RegisterPayloads` ×3, `New`); settled: it is `mentioned_in` "SemSource § Architecture § Component pattern" and "… § 2. Components, payloads, and the substrate boundary" (the expected headings), plus 4 other sections; semteams' copy gets 2 |

In R01 and R02, the only other changes are the semsource dependents and the provenance `files`/`nodes` counts
that grow with them. Results: [`rel-v1-beta17-B.json`](rel-v1-beta17-B.json) (scored),
[`rel-v1-beta17/rel-v1-beta17-B-linked.json`](rel-v1-beta17/rel-v1-beta17-B-linked.json) (settled),
[`rel-v1-beta17/compare-rel.txt`](rel-v1-beta17/compare-rel.txt).

The inventory was taken twice:
[`rel-v1-beta17-inventory.json`](rel-v1-beta17-inventory.json) (at the gate) and
[`rel-v1-beta17/rel-v1-beta17-inventory-linked.json`](rel-v1-beta17/rel-v1-beta17-inventory-linked.json) (settled).
Both have `status: scored`, and both their served and local heads are at the pins.

| Inventory way | Found | Wrong assertions | Bytes | Calls |
|---|---|---|---|---|
| `grep` + `gopls` v0.20.0 | 11/11 (unchanged) | 0 | 33,363 | 4 |
| SemSource MCP | 2/11 (K4, D4; unchanged) | **2 (unchanged)** | 11,111 → 11,111 | 3 |

- **The inventory does not move.** SemSource's three answers are byte-identical to beta.16's, in both runs,
  once the authority hash and latency are normalized. Its seed `ManifestPayload` is a type. #637's type-use note
  covers it: uses of a type are not indexed. #660's call re-link links calls, not type uses, and the function
  note that grew is not on a type's reply. The same two wrong assertions count, as before (semsource's struct
  misses K1 and K3, and semteams' copy misses K5).
- The grep way's first wall time (21.5 s) includes a Go toolchain switch inside its `gopls` step; the re-ask took
  8.3 s. Its latency is not compared.

## How R01, R02 and R07 linked (what the logs show)

These are the `semrel17` records ([`rel-v1-beta17/evidence/links-and-relink.jsonl`](rel-v1-beta17/evidence/links-and-relink.jsonl);
`error` fields are cut to their first line).

- **Call re-link (R01, R02, and R07's new callees).** The three `Starting initial code index` records are at
  02:58:33.66. `Initial index complete` was logged for 725 files at 02:58:53, 891 files at 02:59:04 and 1,475 files
  at 02:59:45. Those records name no path, so this write-up does not attribute them to a repository.
  - `frozen path re-linked after another repository's first index` does name its path. It was logged five times:
    - 02:59:15: semteams, `files_republished` 0
    - 02:59:23: semsource, 0
    - 02:59:57: semteams, 0
    - **03:00:06: semsource, 165**
    - 03:00:28: semengine, 0
  - The scored answers already carry the semsource callers, so the 165-file republish landed before the questions
    were asked.
- **Doc links (R04, R07).** The first links-only requests came at 02:58:40 and 02:58:45. Then:
  - Three passes failed during the seed, each logging `the links-only listing is not shown complete`.
  - From 03:02:12 to 03:08:59, five passes completed, but each doc-link reconcile failed its revision fence
    (`min_revision 45214 is above the indexed revision …`). Each was followed by a re-run or a retry.
  - At **03:11:20**, `doc links reconciled` logged `passages_relinked: 1674` and `error: null`, followed by
    `staleness lifecycle pass recovered`.
  - The scored band had been asked between the gate at 03:09:16 and 03:09:36, before that reconcile. The settled re-ask came after it.
- **Readiness timing.** `up` was at 02:58:26, and the stack reported:
  - `phase: ready` at 02:59:53
  - `embedding.ready` at 03:00:43
  - `index.ready` only by 03:09:09. The retained samples read 36,996 of 45,214 at 03:08:39 and 45,214 at 03:09:09
    ([`index-samples.jsonl`](rel-v1-beta17/evidence/index-samples.jsonl)). The harness's readiness polls are in
    [`semrel17-run-timestamped.txt`](rel-v1-beta17/evidence/semrel17-run-timestamped.txt).
    A status read at 03:08:18 showed 36,987, but it is not retained.

  Between 03:01 and 03:08:35, `semrel17`'s NATS container ran at about 400% CPU, and the live stack at 15–20%.
  From `up` to the band's result took about 11 minutes; beta.16's took about 8. Whether the repeated links-only
  passes slowed the index is not established.

## How it ran

The scored legs ran as projects `semb17`, `semb17b` and `semrel17`. They were removed with their volumes after the
results were committed (PR #666 review round 1), so the names are free again. A repeat still uses its own names
(`semb17r`, `semrel17r` below). Run it with bash from the repository root. `W` is an empty directory.

On the mini, `docker pull` from an agent shell needs the credential-helper shim. The compose files pin the image
by digest, so `up` pulls it.

**Endpoints are pinned, not inherited.**
- **Broker:** both overlays set `NATS_URL=nats://nats:4222`, so each project's SemSource talks only to its own
  NATS whatever the shell exports. The original containers ran with that value. The pin itself was added in review.
- **HTTP:** every harness and inventory call sets `SEMSOURCE_HOST=127.0.0.1` and the project's loopback port.

**A leg fails loudly and still stops.**
- `pipefail` keeps a timestamped harness run's exit status.
- `linked` gives up when the service logs that links-only retrying stopped (`doc links stay unwritten`), or after
  40 minutes. Its bound is 30 minutes.
- Each leg runs its steps with `&&`, records the first failure, writes no settled result after a failed wait, and
  always stops its project.

```bash
set -o pipefail
W=<empty workdir>
mkdir -p $W/dogfood $W/configs-dog $W/configs-rel
git archive 758a805 | tar -x -C $W/dogfood && rm -rf $W/dogfood/scripts/scorecard
(cd $W/dogfood && find . -type f -print0 | LC_ALL=C sort -z | xargs -0 shasum -a 256 | shasum -a 256 | cut -c1-16)  # b4c2cfd9026b20b5
cp scripts/scorecard/results/beta15-tier0/tier0.json $W/configs-dog/
cp scripts/scorecard/results/rel-v1/rel.json $W/configs-rel/
scripts/scorecard/corpus-rel.sh $W/rel
Q=scripts/scorecard/results/beta16-tier0/questions-v8-d10-86626c0.json
QR=scripts/scorecard/questions-rel.json
ts() { while IFS= read -r l; do printf '%s %s\n' "$(date -u +%H:%M:%S)" "$l"; done; }
# linked <container>: wait for a doc-link reconcile with error null; fail on the terminal stop or after 40 min.
linked() {
  local end=$(( $(date +%s) + 2400 )) log
  while :; do
    log=$(docker logs "$1" 2>&1) || return 1
    grep 'doc links reconciled' <<<"$log" | grep -q '"error":null' && return 0
    grep -q 'doc links stay unwritten' <<<"$log" && { echo "$1: links-only retrying stopped" >&2; return 1; }
    [ "$(date +%s)" -lt "$end" ] || { echo "$1: no successful doc-link reconcile in 40 min" >&2; return 1; }
    sleep 15
  done
}
ask() { SEMSOURCE_HOST=127.0.0.1 SEMSOURCE_HTTP_PORT=$1 SCORECARD_QUESTIONS=$2 scripts/scorecard/run.sh "$3"; }
inv() { SEMSOURCE_HOST=127.0.0.1 SEMSOURCE_HTTP_PORT=38080 scripts/scorecard/inventory.sh $W/rel "$1"; }  # installs gopls v0.20.0 itself

# Dogfood: scored at the harness's gate (timestamped), then settled on the same store.
dog() { SEMB17_CONFIGS=$W/configs-dog SEMB17_CORPUS=$W/dogfood SEMSOURCE_CONFIG=tier0.json docker compose -p semb17r \
  -f docker-compose.yml -f scripts/scorecard/results/beta17-tier0/compose.semb17.yml "$@"; }
rc=0
dog up -d nats semsource \
  && ask 28080 $Q beta17-tier0-dogfood-B 2>&1 | ts > $W/dog-run.txt \
  && linked semb17r-semsource-1 \
  && ask 28080 $Q beta17-tier0-dogfood-B-linked || rc=$?
dog stop; [ $rc -eq 0 ] || echo "dogfood leg failed (exit $rc); see $W/dog-run.txt" >&2

# Relationship band and inventory: at the gate, then settled.
rel() { SEMREL_CONFIGS=$W/configs-rel SEMREL_CORPUS=$W/rel SEMSOURCE_CONFIG=rel.json docker compose -p semrel17r \
  -f docker-compose.yml -f scripts/scorecard/results/rel-v1-beta17/compose.rel17.yml "$@"; }
rc=0
rel up -d nats semsource \
  && ask 38080 $QR rel-v1-beta17-B 2>&1 | ts > $W/rel-run.txt \
  && inv rel-v1-beta17-inventory \
  && linked semrel17r-semsource-1 \
  && ask 38080 $QR rel-v1-beta17-B-linked \
  && inv rel-v1-beta17-inventory-linked || rc=$?
rel stop; [ $rc -eq 0 ] || echo "relationship leg failed (exit $rc); see $W/rel-run.txt" >&2
```

`run.sh` and `inventory.sh` write their results to `scripts/scorecard/results/<label>.json`. The committed
`-linked` and `-timed` files were then moved into `beta17-tier0/` and `rel-v1-beta17/`; compare with `git diff`
after the same moves.

As committed, the run differed from this recipe in four ways:
- **Scored dogfood.** It comes from `semb17`, which was not timestamped. The timestamped leg and the settled re-ask
  came from a second fresh project, `semb17b` (label `beta17-tier0-dogfood-B-timed`, then `-linked`).
- **Gopls.** `GOPLS` was left unset, so `inventory.sh` installed gopls itself.
- **Waits and failure handling.** The settled waits were plain unbounded log polls, and the steps ran one by one.
  Every step succeeded.
- **Endpoints.** `SEMSOURCE_HOST` was not set, and nothing in the shell set it or `NATS_URL`.

Each project ran alone and was stopped before the next started. The live stack was never named.

## Not covered

- OSH, R1 rank stability, setup03a, Tier 1, arms A and C, and a laptop (over-the-LAN) leg. The owner asked for the
  dogfood and relationship bands.
- A latency comparison. Neither beta.16's scored run nor these legs ran at the same steady load.
- Whether `run.sh` should also wait for doc links. No status field reports them, and the harness's gate is
  unchanged here. Settled answers come from a log-based wait, which is not part of the instrument.
- The cause of the index's slow last stretch on `semrel17`. That run is the only sample.
