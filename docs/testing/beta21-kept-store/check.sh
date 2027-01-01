#!/usr/bin/env bash
# A store written by beta.20 (Tier 0), started in place on this main, twice.
# One NATS container, native binaries. Creates only beta21up-nats / beta21up-data.
#   check.sh <repo root>
set -euo pipefail
repo=$1; here=$(cd "$(dirname "$0")" && pwd); cd "$here"
name=beta21up-nats vol=beta21up-data port=24222 http=18090
free=$(df -Pk "$here" | awk 'NR==2{print $4}')
[ "$free" -ge $((11*1024*1024)) ] || { echo "free $free KB is under 11 GiB"; exit 3; }
[ -z "$(docker ps -q)" ] || { echo "containers are running"; exit 3; }
rm -rf run; mkdir -p run/w/{watched,frozen,code}
for d in watched frozen; do git -C "$repo" archive v1.0.0-beta.20 ROADMAP.md docs/spec docs/integration docs/adr | tar -x -C run/w/$d; done
cp -R "$repo/test/setup03a/fixtures/v1/." run/w/code/
printf "apply from: 'common.gradle'\n" >run/w/code/build.gradle
printf "subprojects {\n  dependencies {\n    testImplementation 'xmlunit:xmlunit:1.6'\n  }\n}\n" >run/w/code/common.gradle
R=$here/run
cat >run/semsource.json <<J
{"namespace":"up","http_port":$http,"websocket_bind":"127.0.0.1:17891","source_roots":["$R/w"],"sources":[
 {"type":"ast","path":"$R/w/code","languages":["go"],"watch":false},
 {"type":"config","paths":["$R/w/code"],"watch":false},
 {"type":"docs","paths":["$R/w/watched"],"project":"watched","watch":true},
 {"type":"docs","paths":["$R/w/frozen"],"project":"frozen","watch":false}]}
J
pid=
cleanup(){ [ -z "$pid" ] || { kill "$pid" 2>/dev/null; wait "$pid"; } || true; docker rm -f $name >/dev/null 2>&1 || true; docker volume rm $vol >/dev/null 2>&1 || true; }
trap cleanup EXIT
docker run -d --name $name -p 127.0.0.1:$port:4222 -v $vol:/data nats:2.15.4-alpine@sha256:fa092d225d8f01cf6a2e8dd0cb51f2dc9457a4cabc47996c18eb1c0bd79aa523 -js -sd /data >/dev/null
for _ in $(seq 50); do nc -z 127.0.0.1 $port 2>/dev/null && break; sleep .2; done
export NATS_URL=nats://127.0.0.1:$port
ask(){ curl -sf --max-time 20 -XPOST -H 'Content-Type: application/json' 127.0.0.1:$http/$1/context -d "$2"; }
start(){ # LABEL BINARY WANT_STALE
  local t0=$SECONDS s
  "$2" run --config run/semsource.json >run/$1.log 2>&1 & pid=$!
  until s=$(curl -sf --max-time 5 127.0.0.1:$http/source-manifest/status) && jq -e '.phase=="ready" and .index.ready==true' <<<"$s" >/dev/null; do
    [ "$(df -Pk "$here" | awk 'NR==2{print $4}')" -ge $((11*1024*1024)) ] || { echo "disk under 11 GiB"; exit 3; }
    kill -0 $pid 2>/dev/null || { echo "$1 exited"; tail -20 run/$1.log; exit 1; }
    [ $((SECONDS-t0)) -lt 240 ] || { echo "$1 not ready: $s"; exit 1; }
    sleep 1
  done
  echo "$1 ready after $((SECONDS-t0)) s"
  for _ in $(seq 20); do # bounded wait for the watched root's staleness pass
    ./passages >run/$1.json
    [ "$3" = no ] || jq -e '.docs.watched|.Past>0 and .Past==.PastStale' run/$1.json >/dev/null || { sleep 3; continue; }
    break
  done
  jq -c --arg l "$1" '{label:$l,entities,docs,config:(.types|with_entries(select(.key|test("config\\."))))}' run/$1.json
  ask code-context '{"query":"Run","want":["body"],"budget":{"max_nodes":1}}' | jq -c '[.nodes[]|{handle,body}]' | tee run/$1.code
  ask doc-context '{"query":"how does a reset keep the sources in the config file","want":["body"],"budget":{"max_nodes":40}}' | jq -r '.nodes[].handle' | sort >run/$1.hits
  echo "doc_context: $(wc -l <run/$1.hits) rows, $(jq -r '.past_ids[]?' run/$1.json | sort | comm -12 - run/$1.hits | wc -l) leftover"
  jq -r '.past_ids[]?' run/$1.json | sort | comm -12 - run/$1.hits | cut -d. -f3 | sort | uniq -c
  kill -TERM $pid; wait $pid && echo "$1 clean exit" || echo "$1 exit $?"; pid=
}
start beta20 ./semsource-beta20 no
start main1 ./semsource-main yes
start main2 ./semsource-main yes
cmp run/beta20.code run/main1.code && cmp run/main1.code run/main2.code && echo "same code answer and handle"
grep -hE '"level":"(ERROR|WARN)"' run/main*.log | jq -r .msg | sort | uniq -c
