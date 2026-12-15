#!/usr/bin/env sh
# Contract test for scripts/go-mod-download.sh and its use in the Dockerfile
# (#490). A fake `go` on PATH fails its first N calls, so the retry is
# exercised without the network.
set -eu

project_dir=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
script="$project_dir/scripts/go-mod-download.sh"
tmp_dir=$(mktemp -d "${TMPDIR:-/tmp}/go-mod-download-test.XXXXXX")
cleanup() {
	rm -rf "$tmp_dir"
}
trap cleanup EXIT INT TERM

fail() {
	echo "test-go-mod-download: $*" >&2
	exit 1
}

# The fake go records each call's arguments and exits 42 for its first
# $FAKE_GO_FAILURES calls, then 0.
mkdir "$tmp_dir/bin"
cat >"$tmp_dir/bin/go" <<'EOF'
#!/usr/bin/env sh
echo "$*" >>"$FAKE_GO_LOG"
calls=$(wc -l <"$FAKE_GO_LOG")
[ "$calls" -le "$FAKE_GO_FAILURES" ] && exit 42
exit 0
EOF
chmod +x "$tmp_dir/bin/go"

# run <failures>: runs the script; sets status and calls.
run() {
	log="$tmp_dir/calls.$1"
	: >"$log"
	status=0
	PATH="$tmp_dir/bin:$PATH" FAKE_GO_LOG="$log" FAKE_GO_FAILURES="$1" \
		GO_MOD_DOWNLOAD_DELAY=0 "$script" 2>"$tmp_dir/stderr.$1" || status=$?
	calls=$(wc -l <"$log" | tr -d ' ')
}

run 0
[ "$status" -eq 0 ] || fail "clean download: exit $status, want 0"
[ "$calls" -eq 1 ] || fail "clean download: $calls go calls, want 1"
grep -Fx "mod download" "$tmp_dir/calls.0" >/dev/null || fail "go was not called as 'go mod download'"

# The #490 case: one transient failure, then success.
run 1
[ "$status" -eq 0 ] || fail "one transient failure: exit $status, want 0"
[ "$calls" -eq 2 ] || fail "one transient failure: $calls go calls, want 2"
grep -F "attempt 1/3 failed (exit 42)" "$tmp_dir/stderr.1" >/dev/null ||
	fail "a retried failure must be logged"

run 2
[ "$status" -eq 0 ] || fail "two failures: exit $status, want 0"
[ "$calls" -eq 3 ] || fail "two failures: $calls go calls, want 3"

# A persistent failure stops after three attempts with go's exit status.
run 5
[ "$status" -eq 42 ] || fail "persistent failure: exit $status, want go's 42"
[ "$calls" -eq 3 ] || fail "persistent failure: $calls go calls, want 3 (bounded)"
grep -F "failed after 3 attempts (exit 42)" "$tmp_dir/stderr.5" >/dev/null ||
	fail "the final failure must be logged"

# The image build must go through the script, never a bare download.
dockerfile="$project_dir/Dockerfile"
grep -Eq '^RUN (sh )?\./scripts/go-mod-download\.sh$' "$dockerfile" ||
	fail "Dockerfile must RUN ./scripts/go-mod-download.sh"
if grep -Eq '^RUN .*go mod download' "$dockerfile"; then
	fail "Dockerfile must not run a bare 'go mod download'"
fi

# The e2e-local job downloads through the script before its tests build.
awk '
	/^  [a-z0-9-]+:$/ { job = $1 }
	job == "e2e-local:" && /run: sh scripts\/go-mod-download\.sh$/ { got = 1 }
	job == "e2e-local:" && /go test -tags=e2e/ { exit !got }
' "$project_dir/.github/workflows/ci.yml" || fail "e2e-local must run scripts/go-mod-download.sh before its tests"

echo "test-go-mod-download: ok"
