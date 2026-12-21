#!/usr/bin/env bash
# The baseline arm's container (#818).
#
#   baseline.sh up <go|java> <corpus-dir>    build, prepare, cut the network
#   baseline.sh down <go|java>               remove the container and its image
#
# The corpus (agent/corpus.sh) is mounted read-only at /corpus. Dependencies are
# fetched and the language server is started while the container has a network;
# then it has none, so no session can reach the forge, where the answer keys are.
set -euo pipefail
here="$(cd "$(dirname "$0")" && pwd)"
usage="usage: baseline.sh up <go|java> <corpus-dir> | down <go|java>"
cmd="${1:?$usage}" kind="${2:?$usage}"
case "$kind" in go | java) ;; *) echo "$usage" >&2; exit 2 ;; esac
name="agent-baseline-$kind"
if [ "$cmd" = down ]; then docker rm -fv "$name" >/dev/null; docker rmi "$name" >/dev/null; exit; fi
[ "$cmd" = up ] || { echo "$usage" >&2; exit 2; }
corpus="$(cd "${3:?$usage}" && pwd)"

ctx=$(mktemp -d)
trap 'rm -rf "$ctx"' EXIT
cp "$here/Dockerfile" "$here/jdtls-client.sh" "$here/gopls-client.sh" "$here/../jdtls-query.py" "$ctx/"
chmod 755 "$ctx"/*-client.sh
docker build -q --target "$kind" -t "$name" "$ctx" >/dev/null
docker rm -fv "$name" >/dev/null 2>&1 || true
docker run -d --init --name "$name" --memory 12g -v "$corpus:/corpus:ro" "$name" sleep infinity >/dev/null
run() { docker exec "$name" bash -euo pipefail -c "$1"; }
if [ "$kind" = go ]; then
	# Resolved as one workspace, the way gopls loads it: each module's own
	# download leaves out versions the workspace picks, and gopls then answers
	# from a partial load without saying so.
	run 'go work init /corpus/*/ && for d in /corpus/*/; do (cd "$d" && go list -deps -test ./... >/dev/null); done && find /go/pkg/mod/cache/download -name "*.zip" -delete'
	docker exec -d "$name" bash -c 'umask 0; exec /usr/local/libexec/gopls serve -listen="unix;/run/gopls.sock" >/var/log/gopls.log 2>&1'
	run 'until [ -S /run/gopls.sock ]; do sleep 0.2; done'
else
	run 'mkdir -p /work && cp -r /corpus/*/ /work/'
	docker exec -d "$name" bash -c 'cd /work && exec python3 /opt/jdtls-query.py /opt/jdtls /work/* "$(basename /corpus/*)" --serve 7777 >/var/log/jdtls.log 2>&1'
	run 'for i in $(seq 900); do curl -s -o /dev/null http://127.0.0.1:7777/ && exit; pgrep -f jdtls-query >/dev/null || [ $i -lt 5 ] || break; sleep 1; done; cat /var/log/jdtls.log; exit 1'
fi
docker network disconnect bridge "$name"
if docker exec "$name" bash -c 'exec 3<>/dev/tcp/1.1.1.1/443' 2>/dev/null; then echo "refusing: $name still has a network" >&2; exit 1; fi
echo "$name is up, without a network"
