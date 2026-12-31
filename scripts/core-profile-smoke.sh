#!/usr/bin/env sh
set -eu

project_dir=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
cd "$project_dir"

fail() {
	echo "core:smoke preflight failed: $*" >&2
	exit 1
}

# require_triple LABEL BODY PREDICATE OBJECT fails unless BODY holds the triple.
# GraphQL does not fix the key order inside a triple object, so both orders
# count; matching one literal order broke on a reorder that changed no data.
require_triple() {
	if printf '%s' "$2" | grep -Fq "\"predicate\":\"$3\",\"object\":\"$4\"" ||
		printf '%s' "$2" | grep -Fq "\"object\":\"$4\",\"predicate\":\"$3\""; then
		return 0
	fi
	echo "$1 missing triple $3=$4: $2" >&2
	exit 1
}

command -v docker >/dev/null 2>&1 || fail "docker is required"
command -v curl >/dev/null 2>&1 || fail "curl is required"
[ -n "${SEMSOURCE_SMOKE_VERSION_LINE:-}" ] || command -v go >/dev/null 2>&1 || fail "go is required"
docker compose version >/dev/null 2>&1 || fail "docker compose is required"

# Never attach smoke containers, networks, or volumes to an operator's default
# Compose project. A caller may choose a stable isolated name for diagnostics;
# otherwise the shell PID makes concurrent smoke invocations distinct.
export COMPOSE_PROJECT_NAME="${SEMSOURCE_SMOKE_PROJECT_NAME:-semsource-core-smoke-$$}"

# SEMSOURCE_SMOKE_IMAGE runs an already-pulled image (the published digest in
# CI's core-release-smoke) instead of building one from this checkout.
# It must be built from the commit checked out here. SEMSOURCE_SMOKE_VERSION_LINE
# is the `semsource version` line it must print; unset, a native build says it.
image_override=""
build_flag="--build"
if [ -n "${SEMSOURCE_SMOKE_IMAGE:-}" ]; then
	docker image inspect "$SEMSOURCE_SMOKE_IMAGE" >/dev/null 2>&1 ||
		fail "SEMSOURCE_SMOKE_IMAGE '$SEMSOURCE_SMOKE_IMAGE' is not present; docker pull it first"
	image_override=$(mktemp "${TMPDIR:-/tmp}/semsource-smoke-image.XXXXXX")
	printf 'services:\n  semsource:\n    build: !reset null\n    image: "%s"\n    pull_policy: never\n' \
		"$SEMSOURCE_SMOKE_IMAGE" >"$image_override"
	export COMPOSE_FILE="$project_dir/docker-compose.yml:$image_override"
	export COMPOSE_PATH_SEPARATOR=:
	build_flag="--no-build"
fi

# This smoke covers the compose start-step of the documented quickstart
# (docs/QUICKSTART.md, onboarding-quickstart D3): the doc's compose option and
# this smoke must exercise the same config artifact. If the doc stops naming
# the config this smoke boots, the coverage claim is broken — fail loudly.
quickstart_doc="$project_dir/docs/QUICKSTART.md"
[ -f "$quickstart_doc" ] || fail "docs/QUICKSTART.md is missing — this smoke covers its documented compose start"
grep -q 'configs/mvp\.json' "$quickstart_doc" ||
	fail "docs/QUICKSTART.md no longer documents configs/mvp.json — repoint this smoke (or the doc) so the smoked config is the documented one"
grep -q 'SEMSOURCE_TARGET' "$quickstart_doc" ||
	fail "docs/QUICKSTART.md no longer documents SEMSOURCE_TARGET — the compose start this smoke exercises is undocumented"

# The default profile must neither resolve nor authenticate for the UI image.
# A deliberately impossible immutable ref makes accidental profile leakage fail
# before any paid or long-running stack work begins.
export SEMSOURCE_UI_IMAGE="${SEMSOURCE_UI_IMAGE:-registry.invalid/c360/semsource-ui:unavailable@sha256:ffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff}"
core_services=$(docker compose config --services | sort)
expected_core_services=$(printf '%s\n' nats semsource | sort)
if [ "$core_services" != "$expected_core_services" ]; then
	echo "Default Compose resolved unexpected services:" >&2
	printf '%s\n' "$core_services" >&2
	exit 1
fi
core_images=$(docker compose config --images)
if printf '%s\n' "$core_images" | grep -Eq 'semsource-ui|registry\.invalid|caddy|semembed'; then
	echo "Default Compose unexpectedly resolved a UI, proxy, or semembed image" >&2
	printf '%s\n' "$core_images" >&2
	exit 1
fi
# D6: no floating image in what this run starts, SEMSOURCE_SMOKE_IMAGE and
# Compose overlays included: no tag, latest, or a major or minor line. The
# untagged name Compose gives the local build is the one exception.
if printf '%s\n' "$core_images" | grep -vxF "$COMPOSE_PROJECT_NAME-semsource" |
	grep -E '(^|/)[^:/]+$|:(latest|v?[0-9]+(\.[0-9]+)?(-[a-z]+)?)$'; then
	echo "Core profile resolves the floating image above; name an exact version or a digest" >&2
	exit 1
fi
echo "Default Compose resolves exactly nats and semsource; UI image, Caddy, and semembed are absent"

created_workspace=0
smoke_workspace=${SEMSOURCE_SMOKE_WORKSPACE:-}
if [ -z "$smoke_workspace" ]; then
	smoke_workspace=$(mktemp -d "${TMPDIR:-/tmp}/semsource-core-smoke.XXXXXX")
	created_workspace=1
	mkdir -p "$smoke_workspace/src" "$smoke_workspace/docs" "$smoke_workspace/config"
	touch "$smoke_workspace/.semsource-core-smoke"
	cat >"$smoke_workspace/src/main.go" <<'GO'
package main

import "fmt"

func main() {
	fmt.Println("semsource core smoke")
}
GO
	cat >"$smoke_workspace/docs/README.md" <<'MD'
# SemSource Core Smoke

This disposable workspace gives the core profile a tiny document to index.
MD
	cat >"$smoke_workspace/config/app.yaml" <<'YAML'
service: semsource-core-smoke
owner: semsource
YAML
fi

case "$smoke_workspace" in
/*) ;;
*) smoke_workspace="$project_dir/$smoke_workspace" ;;
esac

[ -d "$smoke_workspace" ] || fail "SEMSOURCE_SMOKE_WORKSPACE '$smoke_workspace' does not exist"

export SEMSOURCE_TARGET="$smoke_workspace"
export SEMSOURCE_HTTP_PORT="${SEMSOURCE_HTTP_PORT:-28080}"
export NATS_HOST_PORT="${NATS_HOST_PORT:-24222}"
export NATS_MONITOR_HOST_PORT="${NATS_MONITOR_HOST_PORT:-28222}"
# Credential policy (#504): this smoke calls every route without a header.
# For the generated fixture, an exported empty token outranks one from the
# parent shell or the project's .env. A caller's own workspace keeps the token
# Compose would use, so the smoke refuses before startup instead of serving
# that tree unauthenticated on the published ports.
if [ "$created_workspace" = "1" ]; then
	export SEMSOURCE_API_TOKEN=
elif docker compose config --format json | grep -q '"SEMSOURCE_API_TOKEN": "[^"]'; then
	fail "SEMSOURCE_API_TOKEN is set (shell or .env) and SEMSOURCE_SMOKE_WORKSPACE names your own workspace; this smoke sends no token, so unset it or use the built-in fixture"
fi

status_url="http://127.0.0.1:${SEMSOURCE_HTTP_PORT}/source-manifest/status"
sources_url="http://127.0.0.1:${SEMSOURCE_HTTP_PORT}/source-manifest/sources"
mcp_url="http://127.0.0.1:${SEMSOURCE_HTTP_PORT}/mcp-gateway/mcp"
graphql_url="http://127.0.0.1:${SEMSOURCE_HTTP_PORT}/graph-gateway/graphql"
timeout_seconds=${CORE_PROFILE_TIMEOUT_SECONDS:-300}
poll_seconds=${CORE_PROFILE_POLL_SECONDS:-2}
last_body="no response yet"
graphql_get_body=$(mktemp "${TMPDIR:-/tmp}/semsource-graphql-get.XXXXXX")
graphql_post_body=$(mktemp "${TMPDIR:-/tmp}/semsource-graphql-post.XXXXXX")
mcp_probe_body=$(mktemp "${TMPDIR:-/tmp}/semsource-mcp-probe.XXXXXX")
mcp_init_headers=$(mktemp "${TMPDIR:-/tmp}/semsource-mcp-init-headers.XXXXXX")
mcp_init_body=$(mktemp "${TMPDIR:-/tmp}/semsource-mcp-init-body.XXXXXX")
mcp_initialized_body=$(mktemp "${TMPDIR:-/tmp}/semsource-mcp-initialized-body.XXXXXX")
mcp_tools_body=$(mktemp "${TMPDIR:-/tmp}/semsource-mcp-tools-body.XXXXXX")

print_diagnostics() {
	echo "Recent Docker Compose state:" >&2
	docker compose ps >&2 || true
	docker compose logs --tail=120 semsource >&2 || true
}

cleanup() {
	status=$?
	if [ "$status" -ne 0 ]; then
		print_diagnostics
	fi

	rm -f "$graphql_get_body" "$graphql_post_body" "$mcp_probe_body" "$mcp_init_headers" "$mcp_init_body" "$mcp_initialized_body" "$mcp_tools_body"

	if [ "${KEEP_CORE_PROFILE:-0}" = "1" ]; then
		[ -z "$image_override" ] || echo "Compose image override retained at $image_override"
		echo "KEEP_CORE_PROFILE=1 set; leaving SemSource core profile running"
		if [ "$created_workspace" = "1" ]; then
			echo "Smoke workspace retained at $smoke_workspace"
		fi
		exit "$status"
	fi

	echo "Tearing down SemSource core profile"
	if ! docker compose down -v; then
		echo "Warning: failed to tear down SemSource core profile" >&2
	fi
	[ -z "$image_override" ] || rm -f "$image_override"

	if [ "$created_workspace" = "1" ] && [ -f "$smoke_workspace/.semsource-core-smoke" ]; then
		rm -rf "$smoke_workspace"
	fi
	exit "$status"
}

trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

echo "Starting SemSource core profile with SEMSOURCE_TARGET=$SEMSOURCE_TARGET"
echo "Using isolated Compose project: $COMPOSE_PROJECT_NAME"
echo "Using host ports: SEMSOURCE_HTTP_PORT=$SEMSOURCE_HTTP_PORT NATS_HOST_PORT=$NATS_HOST_PORT NATS_MONITOR_HOST_PORT=$NATS_MONITOR_HOST_PORT"
docker compose up -d "$build_flag" --wait

running_services=$(docker compose ps --services --status running | sort)
if [ "$running_services" != "$expected_core_services" ]; then
	echo "Core profile running-service set is not exact:" >&2
	printf '%s\n' "$running_services" >&2
	exit 1
fi
echo "Core profile runs no UI, Node service, or Caddy proxy"

deadline=$(( $(date +%s) + timeout_seconds ))
ready=0
echo "Polling $status_url for ready source-manifest status"
while [ "$(date +%s)" -le "$deadline" ]; do
	if body=$(curl -fsS --max-time 5 "$status_url" 2>/dev/null); then
		last_body=$body
		total_entities=$(printf '%s' "$body" | sed -n 's/.*"total_entities":\([0-9][0-9]*\).*/\1/p')
		if printf '%s' "$body" | grep -q '"phase":"degraded"'; then
			echo "source-manifest/status degraded: $body" >&2
			exit 1
		fi
		if printf '%s' "$body" | grep -Eq '"namespace":"[^"]+"' &&
			printf '%s' "$body" | grep -q '"phase":"ready"' &&
			[ -n "$total_entities" ] &&
			[ "$total_entities" -gt 0 ]; then
			echo "Core profile ready with total_entities=$total_entities"
			ready=1
			break
		fi
	fi
	sleep "$poll_seconds"
done

if [ "$ready" -ne 1 ]; then
	echo "Timed out waiting for source-manifest/status to become ready" >&2
	echo "Last response: $last_body" >&2
	exit 1
fi

echo "Checking $sources_url"
sources_body=$(curl -fsS --max-time 5 "$sources_url") || fail "source-manifest/sources is not reachable"
if ! printf '%s' "$sources_body" | grep -Eq '"namespace":"[^"]+"' ||
	! printf '%s' "$sources_body" | grep -q '"sources":\['; then
	echo "Unexpected source-manifest/sources response: $sources_body" >&2
	exit 1
fi
for source_type in ast docs config; do
	if ! printf '%s' "$sources_body" | grep -q "\"type\":\"$source_type\""; then
		echo "source-manifest/sources missing $source_type source: $sources_body" >&2
		exit 1
	fi
done
echo "Source manifest reachable with ast/docs/config sources"

echo "Checking $graphql_url GET route"
graphql_get_code=$(curl -sS --max-time 10 \
	-o "$graphql_get_body" \
	-w '%{http_code}' \
	"$graphql_url") || fail "graph-gateway/graphql GET route is not reachable"
if [ "$graphql_get_code" = "404" ] || [ "$graphql_get_code" -ge 500 ]; then
	echo "Unexpected graph-gateway/graphql GET status: $graphql_get_code" >&2
	echo "Body: $(cat "$graphql_get_body")" >&2
	exit 1
fi
echo "GraphQL gateway GET route reachable"

echo "Checking $mcp_url"
mcp_code=$(curl -sS --max-time 5 \
	-o "$mcp_probe_body" \
	-w '%{http_code}' \
	-X POST \
	-H 'Content-Type: application/json' \
	-H 'Accept: application/json, text/event-stream' \
	"$mcp_url") || fail "mcp-gateway/mcp is not reachable"
if [ "$mcp_code" != "400" ]; then
	echo "Unexpected mcp-gateway/mcp probe status: $mcp_code" >&2
	echo "Body: $(cat "$mcp_probe_body")" >&2
	exit 1
fi
if ! grep -q "POST requires a non-empty body" "$mcp_probe_body"; then
	echo "Unexpected mcp-gateway/mcp probe body: $(cat "$mcp_probe_body")" >&2
	exit 1
fi
echo "MCP gateway endpoint reachable"

echo "Checking MCP initialize + tools/list happy path"
mcp_init_code=$(curl -sS --max-time 10 \
	-D "$mcp_init_headers" \
	-o "$mcp_init_body" \
	-w '%{http_code}' \
	-X POST \
	-H 'Content-Type: application/json' \
	-H 'Accept: application/json, text/event-stream' \
	-d '{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"semsource-core-smoke","version":"0.0.1"}}}' \
	"$mcp_url") || fail "MCP initialize request failed"
if [ "$mcp_init_code" != "200" ]; then
	echo "Unexpected MCP initialize status: $mcp_init_code" >&2
	echo "Body: $(cat "$mcp_init_body")" >&2
	exit 1
fi
if ! grep -q '"serverInfo":{"name":"semsource"' "$mcp_init_body"; then
	echo "Unexpected MCP initialize body: $(cat "$mcp_init_body")" >&2
	exit 1
fi
mcp_session_id=$(grep -i '^Mcp-Session-Id:' "$mcp_init_headers" | sed -n 's/^[^:]*:[[:space:]]*//p' | tr -d '\r' | sed -n '1p')
if [ -z "$mcp_session_id" ]; then
	echo "MCP initialize response did not include Mcp-Session-Id" >&2
	echo "Headers: $(cat "$mcp_init_headers")" >&2
	exit 1
fi

mcp_initialized_code=$(curl -sS --max-time 5 \
	-o "$mcp_initialized_body" \
	-w '%{http_code}' \
	-X POST \
	-H 'Content-Type: application/json' \
	-H 'Accept: application/json, text/event-stream' \
	-H 'MCP-Protocol-Version: 2025-06-18' \
	-H "Mcp-Session-Id: $mcp_session_id" \
	-d '{"jsonrpc":"2.0","method":"notifications/initialized","params":{}}' \
	"$mcp_url") || fail "MCP initialized notification failed"
if [ "$mcp_initialized_code" != "202" ]; then
	echo "Unexpected MCP initialized notification status: $mcp_initialized_code" >&2
	echo "Body: $(cat "$mcp_initialized_body")" >&2
	exit 1
fi

mcp_tools_code=$(curl -sS --max-time 10 \
	-o "$mcp_tools_body" \
	-w '%{http_code}' \
	-X POST \
	-H 'Content-Type: application/json' \
	-H 'Accept: application/json, text/event-stream' \
	-H 'MCP-Protocol-Version: 2025-06-18' \
	-H "Mcp-Session-Id: $mcp_session_id" \
	-d '{"jsonrpc":"2.0","id":2,"method":"tools/list","params":{}}' \
	"$mcp_url") || fail "MCP tools/list request failed"
if [ "$mcp_tools_code" != "200" ]; then
	echo "Unexpected MCP tools/list status: $mcp_tools_code" >&2
	echo "Body: $(cat "$mcp_tools_body")" >&2
	exit 1
fi
for tool_name in add_source code_changes code_context code_impact code_search doc_context graph_search remove_source source_status; do
	if ! grep -q "\"name\":\"$tool_name\"" "$mcp_tools_body"; then
		echo "MCP tools/list missing $tool_name: $(cat "$mcp_tools_body")" >&2
		exit 1
	fi
done
echo "MCP tools/list returned the expected SemSource tools"

# Removal-integrity round-trip (source-removal-integrity): a real tools/call
# per lifecycle tool, asserting answer content — not just name listing.
mcp_call() {
	# The tool result's inner JSON rides escaped inside the SSE frame's "text"
	# field; strip the escapes so content assertions match the actual payload.
	curl -sS --max-time 10 \
		-X POST \
		-H 'Content-Type: application/json' \
		-H 'Accept: application/json, text/event-stream' \
		-H 'MCP-Protocol-Version: 2025-06-18' \
		-H "Mcp-Session-Id: $mcp_session_id" \
		-d "{\"jsonrpc\":\"2.0\",\"id\":9,\"method\":\"tools/call\",\"params\":{\"name\":\"$1\",\"arguments\":$2}}" \
		"$mcp_url" | sed -n 's/^data: //p' | tr -d '\\'
}

# /workspace/docs (not /workspace): the config-declared docs source already
# owns /workspace, and re-adding it answers created:false — the round-trip
# needs a source this call genuinely creates.
add_reply=$(mcp_call add_source '{"type":"docs","path":"/workspace/docs","actor":"core-smoke"}')
handle=$(printf '%s' "$add_reply" | sed -n 's/.*"instance_name":"\([^"]*\)".*/\1/p' | head -1)
if [ -z "$handle" ]; then
	echo "add_source returned no instance handle: $add_reply" >&2
	exit 1
fi
echo "add_source registered $handle"

remove_reply=$(mcp_call remove_source "{\"instance_name\":\"$handle\",\"actor\":\"core-smoke\"}")
if ! printf '%s' "$remove_reply" | grep -q '"removed":true'; then
	echo "remove_source did not confirm removal: $remove_reply" >&2
	exit 1
fi

# Removal must be observable: the handle leaves source_status within 15s.
removal_seen=""
for _ in $(seq 1 15); do
	status_reply=$(mcp_call source_status '{}')
	if ! printf '%s' "$status_reply" | grep -q "$handle"; then
		removal_seen="yes"
		break
	fi
	sleep 1
done
if [ -z "$removal_seen" ]; then
	echo "removed source $handle still present in source_status: $status_reply" >&2
	exit 1
fi
echo "remove_source removal observable in source_status"

# Unknown handles are NOT_FOUND, never removed:true (honest removal).
unknown_reply=$(mcp_call remove_source '{"instance_name":"smoke-no-such-source"}')
if printf '%s' "$unknown_reply" | grep -q '"removed":true'; then
	echo "remove_source claimed success for an unknown handle: $unknown_reply" >&2
	exit 1
fi
if ! printf '%s' "$unknown_reply" | grep -q 'NOT_FOUND'; then
	echo "remove_source unknown-handle reply lacks NOT_FOUND: $unknown_reply" >&2
	exit 1
fi
echo "remove_source rejects unknown handles with NOT_FOUND"

# --- MCP answer-content coverage (ci-proof-chain D2) ---
# tools/list name-matching alone is not MCP coverage: one real, content-
# asserting tools/call per remaining tool, against the fixture workspace
# (src/main.go's `main`, docs/README.md's body).

# wait_for_status_readiness polls source-manifest/status until it contains the
# given substring (e.g. an "<facet>":{"available":true,"ready":true nesting),
# or fails after timeout_seconds. source-manifest's own phase:ready means every
# source finished its initial seed — it does NOT mean the structural graph-index
# or the semantic embedding index have caught up to that write (mcp-gateway's
# own tool descriptions document this: gate structural queries on phase ready
# AND index.ready; code_search reliability tracks embedding.ready).
wait_for_status_readiness() {
	label=$1
	pattern=$2
	deadline=$(( $(date +%s) + timeout_seconds ))
	while [ "$(date +%s)" -le "$deadline" ]; do
		body=$(curl -fsS --max-time 5 "$status_url" 2>/dev/null) || { sleep "$poll_seconds"; continue; }
		if printf '%s' "$body" | grep -q "$pattern"; then
			return 0
		fi
		sleep "$poll_seconds"
	done
	echo "Timed out waiting for $label" >&2
	echo "Last status: ${body:-no response}" >&2
	return 1
}

echo "Waiting for index.ready before checking structural queries (GraphQL + code_context/code_impact)"
wait_for_status_readiness 'index.ready' '"index":{"available":true,"ready":true' || exit 1

graphql_post() {
	label=$1
	payload=$2
	code=$(curl -sS --max-time 10 \
		-o "$graphql_post_body" \
		-w '%{http_code}' \
		-X POST \
		-H 'Content-Type: application/json' \
		-d "$payload" \
		"$graphql_url") || fail "graph-gateway/graphql POST ($label) is not reachable"
	if [ "$code" != "200" ]; then
		echo "Unexpected graph-gateway/graphql POST ($label) status: $code" >&2
		echo "Body: $(cat "$graphql_post_body")" >&2
		exit 1
	fi
	if grep -q '"errors":\[' "$graphql_post_body"; then
		echo "graph-gateway/graphql POST ($label) returned errors: $(cat "$graphql_post_body")" >&2
		exit 1
	fi
	if ! grep -q '"data":{' "$graphql_post_body"; then
		echo "graph-gateway/graphql POST ($label) missing data: $(cat "$graphql_post_body")" >&2
		exit 1
	fi
	cat "$graphql_post_body"
}

main_suffix=".workspace.golang.function.src-main-go-main"

echo "Checking GraphQL entitiesByPredicate(predicate, value) and entitiesByPredicate(predicate)"
gql_by_title=$(graphql_post "entitiesByPredicate(predicate, value)" \
	'{"query":"query($predicate: String!, $value: String!) { entitiesByPredicate(predicate: $predicate, value: $value) { entities } }","variables":{"predicate":"dc.terms.title","value":"main"}}')
if ! printf '%s' "$gql_by_title" | grep -Fq '"entitiesByPredicate":{"entities":['; then
	echo "entitiesByPredicate(dc.terms.title, main) did not return {\"entities\":[...]} shape: $gql_by_title" >&2
	exit 1
fi
main_entity_id=$(printf '%s' "$gql_by_title" | sed -n 's/.*"\([^".]*\.[^".]*\.workspace\.golang\.function\.src-main-go-main\)".*/\1/p' | head -1)
if [ -z "$main_entity_id" ]; then
	echo "entitiesByPredicate(dc.terms.title, main) did not return a main function entity ID: $gql_by_title" >&2
	exit 1
fi
authority=${main_entity_id%"$main_suffix"}
main_file_id="${authority}.workspace.golang.file.src-main-go"

gql_by_type=$(graphql_post "entitiesByPredicate(predicate)" \
	'{"query":"query($predicate: String!) { entitiesByPredicate(predicate: $predicate) { entities } }","variables":{"predicate":"code.artifact.type"}}')
if ! printf '%s' "$gql_by_type" | grep -Fq '"entitiesByPredicate":{"entities":['; then
	echo "entitiesByPredicate(code.artifact.type) did not return {\"entities\":[...]} shape: $gql_by_type" >&2
	exit 1
fi
for expected_id in "$main_entity_id" "$main_file_id"; do
	if ! printf '%s' "$gql_by_type" | grep -Fq "\"$expected_id\""; then
		echo "entitiesByPredicate(code.artifact.type) missing $expected_id: $gql_by_type" >&2
		exit 1
	fi
done

echo "Checking GraphQL entity(id) ID and triples"
gql_entity=$(graphql_post "entity(id)" \
	"{\"query\":\"query(\$id: String!) { entity(id: \$id) { entity { id triples { predicate object } } kvRevision } }\",\"variables\":{\"id\":\"$main_entity_id\"}}")
if ! printf '%s' "$gql_entity" | grep -Fq "\"entity\":{\"entity\":{\"id\":\"$main_entity_id\""; then
	echo "entity($main_entity_id) did not return its ID: $gql_entity" >&2
	exit 1
fi
for expected_triple in \
	"dc.terms.title main" \
	"code.artifact.type function" \
	"code.artifact.path src/main.go" \
	"code.structure.belongs $main_file_id"; do
	# shellcheck disable=SC2086 # split "predicate object" into two arguments
	require_triple "entity($main_entity_id)" "$gql_entity" $expected_triple
done

echo "Checking GraphQL entitiesByPrefix(prefix) IDs and triples"
gql_prefix=$(graphql_post "entitiesByPrefix(prefix)" \
	"{\"query\":\"query(\$prefix: String!) { entitiesByPrefix(prefix: \$prefix) { entities { id triples { predicate object } } next_cursor } }\",\"variables\":{\"prefix\":\"${authority}.workspace.golang\"}}")
for expected_fragment in \
	'"entitiesByPrefix":{"entities":[' \
	"\"id\":\"$main_entity_id\"" \
	"\"id\":\"$main_file_id\""; do
	if ! printf '%s' "$gql_prefix" | grep -Fq "$expected_fragment"; then
		echo "entitiesByPrefix(${authority}.workspace.golang) missing $expected_fragment: $gql_prefix" >&2
		exit 1
	fi
done
require_triple "entitiesByPrefix(${authority}.workspace.golang)" "$gql_prefix" dc.terms.title main
require_triple "entitiesByPrefix(${authority}.workspace.golang)" "$gql_prefix" code.artifact.path src/main.go

echo "Checking GraphQL pathSearch(startEntity, maxDepth, direction[, predicates])"
gql_path_search=$(graphql_post "pathSearch(startEntity, maxDepth, direction, predicates)" \
	"{\"query\":\"query(\$startEntity: String!, \$maxDepth: Int!, \$direction: String!, \$predicates: [String]) { pathSearch(startEntity: \$startEntity, maxDepth: \$maxDepth, direction: \$direction, predicates: \$predicates) { entities { id } paths { from predicate to } } }\",\"variables\":{\"startEntity\":\"$main_entity_id\",\"maxDepth\":1,\"direction\":\"OUTGOING\",\"predicates\":[\"code.structure.belongs\"]}}")
for expected_fragment in \
	"\"id\":\"$main_entity_id\"" \
	"\"id\":\"$main_file_id\"" \
	"\"from\":\"$main_entity_id\"" \
	'"predicate":"code.structure.belongs"' \
	"\"to\":\"$main_file_id\""; do
	if ! printf '%s' "$gql_path_search" | grep -Fq "$expected_fragment"; then
		echo "pathSearch($main_entity_id) missing $expected_fragment: $gql_path_search" >&2
		exit 1
	fi
done
echo "GraphQL gateway verified for entity, entitiesByPrefix, entitiesByPredicate, and pathSearch"

echo "Checking code_context content for the known fixture symbol"
context_body=$(mcp_call code_context '{"query":"main"}')
if ! printf '%s' "$context_body" | grep -q '"name":"main"'; then
	echo "code_context did not resolve the known fixture symbol: $context_body" >&2
	exit 1
fi
if ! printf '%s' "$context_body" | grep -q 'semsource core smoke'; then
	echo "code_context did not return the verbatim body fragment: $context_body" >&2
	exit 1
fi
echo "code_context returns the known symbol with its verbatim body"

echo "Checking code_context honest-miss for a nonexistent symbol"
miss_body=$(mcp_call code_context '{"query":"totallyNonexistentSymbolXYZ123"}')
if printf '%s' "$miss_body" | grep -q '"name":"totallyNonexistentSymbolXYZ123"'; then
	echo "code_context fabricated a node for a nonexistent symbol: $miss_body" >&2
	exit 1
fi
if ! printf '%s' "$miss_body" | grep -q '"misses"'; then
	echo "code_context did not report an honest miss for a nonexistent symbol: $miss_body" >&2
	exit 1
fi
echo "code_context reports an honest miss for a nonexistent symbol (no fabricated node)"

echo "Checking code_impact relations/impact shape"
impact_body=$(mcp_call code_impact '{"query":"main"}')
if ! printf '%s' "$impact_body" | grep -q '"impact"'; then
	echo "code_impact response is missing the impact facet: $impact_body" >&2
	exit 1
fi
echo "code_impact returns the impact facet"

echo "Checking doc_context returns headings by default"
doc_headings=$(mcp_call doc_context '{"query":"core smoke"}')
if ! printf '%s' "$doc_headings" | grep -q '"handle"' || printf '%s' "$doc_headings" | grep -q '"body"'; then
	echo "doc_context default did not return headings without bodies: $doc_headings" >&2
	exit 1
fi
echo "doc_context returns headings (handle, no body) by default"

echo "Checking doc_context fixture README content"
doc_body=$(mcp_call doc_context '{"query":"core smoke","bodies":true}')
if ! printf '%s' "$doc_body" | grep -q 'disposable workspace'; then
	echo "doc_context did not return the fixture README content: $doc_body" >&2
	exit 1
fi
echo "doc_context returns the fixture README content"

echo "Waiting for embedding.ready before checking code_search"
wait_for_status_readiness 'embedding.ready' '"embedding":{"available":true,"ready":true' || exit 1

search_body=$(mcp_call code_search '{"query":"core smoke","bodies":true}')
if ! printf '%s' "$search_body" | grep -q 'semsource core smoke'; then
	echo "code_search (embedding-gated) did not return the fixture hit: $search_body" >&2
	exit 1
fi
echo "code_search (embedding-gated) returns the fixture hit"

echo "Checking code_changes honest no-versions note"
changes_body=$(mcp_call code_changes '{"project":"core-smoke-unregistered-project","from":"1.0.0","to":"2.0.0"}')
if ! printf '%s' "$changes_body" | grep -q 'no indexed entities for project'; then
	echo "code_changes did not return the honest no-versions note: $changes_body" >&2
	exit 1
fi
echo "code_changes returns the honest no-versions note"

# --- graphrag-access assertions (this is the default tier: no clustering) ---
#
# graph_search must ANSWER here, not refuse: graph.query.searchGraph does not
# need clustering. And it must say its answer is not community-backed — without
# that, an agent reads a similarity hit list as thematic community reasoning,
# which is the honesty hole this tool would otherwise open.

# The source-manifest summary moved off the contested graph.query.summary; this
# proves its payload is still served. graph.query.summary itself is now the
# substrate's alone — pinned statically by the subject-ownership guard and at
# runtime by the governance integration test, which asserts the substrate shape.
echo "Checking the source-manifest summary still serves its payload"
source_summary=$(curl -fsS --max-time 5 "http://127.0.0.1:${SEMSOURCE_HTTP_PORT}/source-manifest/summary") ||
	fail "source-manifest/summary is not reachable"
if ! printf '%s' "$source_summary" | grep -q '"entity_id_format"'; then
	echo "source-manifest/summary lost its payload: $source_summary" >&2
	exit 1
fi
echo "source-manifest/summary still serves the SemSource summary"

echo "Checking graph_search answers and discloses its retrieval rung"
graph_search_body=$(mcp_call graph_search '{"query":"core smoke documentation"}')
if printf '%s' "$graph_search_body" | grep -q '"isError":true'; then
	echo "graph_search refused on the default tier: $graph_search_body" >&2
	exit 1
fi
if ! printf '%s' "$graph_search_body" | grep -q '"matches"'; then
	echo "graph_search returned no ranked match list: $graph_search_body" >&2
	exit 1
fi
# A search verb ranks; it must not ship the entity dump. Triple predicates in the
# payload mean the bounded shape regressed.
if printf '%s' "$graph_search_body" | grep -q '"triples"'; then
	echo "graph_search leaked raw entity triples — the bounded shape regressed: $graph_search_body" >&2
	exit 1
fi
if ! printf '%s' "$graph_search_body" | grep -q '"rung":"entities_only"'; then
	echo "graph_search did not disclose the entities-only rung: $graph_search_body" >&2
	exit 1
fi
if ! printf '%s' "$graph_search_body" | grep -q '"community_backed":false'; then
	echo "graph_search failed to disclose that the answer is not community-backed: $graph_search_body" >&2
	exit 1
fi
if printf '%s' "$graph_search_body" | grep -q '"answer_source":"llm"'; then
	echo "graph_search claimed an LLM answer on a stack with no LLM: $graph_search_body" >&2
	exit 1
fi
echo "graph_search returns a bounded ranked list and discloses a non-community, non-LLM rung"

# --- compose-packaging-hardening assertions ---

# D5: the image must report the version and commit a native build of its source
# reports (#470), and that commit must be the one checked out.
built_version=$(docker compose exec -T semsource semsource version) ||
	fail "semsource version not runnable in the container"
want_version=${SEMSOURCE_SMOKE_VERSION_LINE:-}
if [ -z "$want_version" ]; then
	native_dir=$(mktemp -d "${TMPDIR:-/tmp}/semsource-smoke-native.XXXXXX")
	go build -o "$native_dir/semsource" ./cmd/semsource && want_version=$("$native_dir/semsource" version) ||
		want_version=""
	rm -rf "$native_dir"
	[ -n "$want_version" ] || fail "could not build semsource natively for its expected version"
fi
case "$want_version" in
*" ($(git rev-parse HEAD))") ;;
*)
	echo "expected version line is '$want_version', want commit $(git rev-parse HEAD)" >&2
	exit 1
	;;
esac
if [ "$built_version" != "$want_version" ]; then
	echo "image reports '$built_version', want '$want_version'" >&2
	exit 1
fi
echo "Image identifies itself: $built_version"

# D2: the rendered healthcheck must target the HTTP serving surface, and the
# probe must discriminate serving from not-serving (same binary present in both
# cases — the audit's 'semsource version' check could not tell them apart).
rendered=$(docker compose config)
if ! printf '%s' "$rendered" | grep -q 'source-manifest/status'; then
	echo "semsource healthcheck does not target the HTTP status endpoint" >&2
	exit 1
fi
docker compose exec -T semsource wget --quiet --tries=1 --spider \
	"http://localhost:8080/source-manifest/status" ||
	fail "healthcheck probe fails against the live serving surface"
if docker compose exec -T semsource wget --quiet --tries=1 --spider \
	"http://localhost:1/source-manifest/status" 2>/dev/null; then
	echo "healthcheck probe cannot discriminate a non-serving endpoint" >&2
	exit 1
fi
echo "Healthcheck targets the serving surface and discriminates serving from not"

# D3: graph state must survive NATS container recreation (named volume).
echo "Recreating the nats container to prove state durability"
docker compose rm -sf nats >/dev/null
docker compose up -d --wait nats
durable=""
durability_deadline=$(( $(date +%s) + 120 ))
while [ "$(date +%s)" -le "$durability_deadline" ]; do
	post_body=$(curl -fsS --max-time 5 "$status_url" 2>/dev/null) || { sleep 2; continue; }
	post_entities=$(printf '%s' "$post_body" | sed -n 's/.*"total_entities":\([0-9][0-9]*\).*/\1/p')
	if printf '%s' "$post_body" | grep -q '"phase":"ready"' &&
		[ -n "$post_entities" ] && [ "$post_entities" -gt 0 ]; then
		context_reply=$(mcp_call code_context '{"query":"main"}')
		if printf '%s' "$context_reply" | grep -q '"name":"main"'; then
			durable="yes"
			break
		fi
	fi
	sleep 2
done
if [ -z "$durable" ]; then
	echo "entities not queryable after nats recreation (graph state lost?)" >&2
	echo "last status: ${post_body:-none}" >&2
	echo "last code_context: ${context_reply:-none}" >&2
	exit 1
fi
echo "Graph state survived nats recreation (code_context answers post-recreate)"

# D1: the documented tier0 path must boot exactly as written (BM25, no
# semembed dependency, no crash loop). Runs LAST — it replaces the config.
echo "Rebooting semsource with SEMSOURCE_CONFIG=tiers/tier0-statistical.json"
docker compose rm -sf semsource >/dev/null
SEMSOURCE_CONFIG=tiers/tier0-statistical.json docker compose up -d --wait semsource ||
	fail "tier0 config did not reach healthy (documented path crash-loops?)"
tier0_ready=""
tier0_deadline=$(( $(date +%s) + timeout_seconds ))
while [ "$(date +%s)" -le "$tier0_deadline" ]; do
	tier0_body=$(curl -fsS --max-time 5 "$status_url" 2>/dev/null) || { sleep "$poll_seconds"; continue; }
	if printf '%s' "$tier0_body" | grep -q '"phase":"ready"'; then
		tier0_ready="yes"
		break
	fi
	if printf '%s' "$tier0_body" | grep -q '"phase":"degraded"'; then
		echo "tier0 boot degraded: $tier0_body" >&2
		exit 1
	fi
	sleep "$poll_seconds"
done
if [ -z "$tier0_ready" ]; then
	echo "tier0 config never reached ready: ${tier0_body:-no response}" >&2
	exit 1
fi
echo "tier0 documented path boots ready (BM25 mode)"
exit 0
