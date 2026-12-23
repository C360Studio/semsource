# #795: which subscription logs `nats: slow consumer` on an OSH Tier 1 seed

One more `osh-t1` leg on the released beta.19 image, run on the mini on 2026-12-23. It used the same corpus, config and
overlay as #678. Two things changed: the leg's evidence went to a scratch directory, so the committed `osh-t1` files
were not replaced, and NATS monitoring was sampled every 5 s by [`natsmon.sh`](natsmon.sh). The result matches #678:
13/13 ([`beta19-osh-t1-sc795-B.json`](../../../beta19-osh-t1-sc795-B.json)), 28,467 entities, a seed of 21:44 against
21:43, and **16** slow-consumer lines, the same count as #678's `osh-t1`.

## Files

- `semsource.log`: the full service log. The slow-consumer lines are `grep 'slow consumer'`.
- `consumers.tsv`: every push consumer on ENTITY_STATES and EMBEDDING_INDEX the sampler saw, with its deliver subject.
  The sampler started at 15:17:12: the first one died with the shell that started it, so boot to 15:17 is not sampled.
- `timeline.txt`, `run.txt`, `samples.jsonl`, `status-final.json`, `cost.jsonl`, `disk.txt`: as for the other legs.

## What it shows

| Lines | Subject | Watch |
| --- | --- | --- |
| 5, 15:15:59–15:16:09, `dropped` up to 2,553 | `_INBOX…BJekE` | graph-embedding's ENTITY_STATES follower |
| 11, 15:24:18–15:34:56, `dropped` up to 15,024 | `_INBOX…BJecs` | consumer `Ar9dzzCw` on EMBEDDING_INDEX: the embedding Worker's watch |

- **Follower.** `BJekE` was gone before sampling began. Its replacement, `ljbneILK`, was read live from `/jsz` during
  the run (not saved to a file). It was created at 15:16:12.57 on ENTITY_STATES with `deliver_policy:
  by_start_sequence` and `opt_start_seq: 24827`: nats.go's ordered-consumer reset, resuming after the last entry
  delivered. Three ENTITY_STATES followers start at boot. graph-lexical's and graph-index's consumers are still listed
  here (`HJ3E1xNg`, and the headers-only `m1SmiWKC`), each created just before its component logged `initial build in
  progress`. graph-embedding's is the remaining one.
- **Worker.** `Ar9dzzCw` is listed with `BJecs` until 15:35:13. From 15:35:18 it is replaced by `0byIS0ts`, which fetched
  15,551 messages again. It is attributed to the Worker rather than the vector cache (`LKrVI0uS`, opened 0.1 ms later,
  never dropped) for two reasons. Only an embedding-bound reader keeps a buffer full for 11 minutes. And its inbox was
  opened first, as the Worker's goroutine is started first. This is an inference, not a trace.
- **No loss observed.** Both watches resumed where they stopped. The embedding index reached its target (28,474) at
  15:35:22, seconds after the Worker's reset. Through the drop window it climbed at embedding speed, so the drops
  discarded only backlog the Worker had not reached yet.

Filed upstream as C360Studio/semengine#1098 (same class as C360Studio/semengine#750).

## How it ran

```bash
scripts/scorecard/corpus-osh.sh $W/osh
# run-legs.sh, copied with O= pointed at a scratch directory and FLOOR_KB at 10 GiB
natsmon.sh <scratch>/mon &     # started beside the leg
<copy>/run-legs.sh $W osh-t1-sc795
```
