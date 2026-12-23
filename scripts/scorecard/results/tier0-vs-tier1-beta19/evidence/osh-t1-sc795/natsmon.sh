#!/usr/bin/env bash
# Sample NATS monitoring every 5 s while the tvt19 semsource container exists.
out=$1; mkdir -p "$out"
until docker inspect tvt19-semsource-1 >/dev/null 2>&1; do sleep 2; done
while [ "$(docker inspect -f '{{.State.Running}}' tvt19-semsource-1 2>/dev/null)" = true ]; do
  t=$(date -u +%H:%M:%S)
  curl -s --max-time 4 '127.0.0.1:49222/jsz?consumers=true&config=true' | jq -c --arg t "$t" '{t:$t, consumers:[.account_details[]?.stream_detail[]? | .name as $s | .consumer_detail[]? | {stream:$s, name, deliver:.config.deliver_subject, ack:.config.ack_policy, delivered:.delivered.consumer_seq, ack_floor:.ack_floor.consumer_seq, pending:.num_pending, ack_pending:.num_ack_pending, redelivered:.num_redelivered, waiting:.num_waiting}]}' >>"$out/jsz.jsonl" 2>/dev/null
  curl -s --max-time 4 '127.0.0.1:49222/connz?subs=detail' | jq -c --arg t "$t" '{t:$t, conns:[.connections[]? | {cid, name, pending_bytes, subs:[.subscriptions_list_detail[]? | select(.subject|startswith("_INBOX")) | {subject, msgs, sid}]}]}' >>"$out/connz.jsonl" 2>/dev/null
  sleep 5
done
