#!/usr/bin/env sh
# Run `go mod download` with a bounded retry, so one transient module-proxy
# error (a dropped HTTP/2 stream from proxy.golang.org, #490) does not fail the
# image build and every required job that builds it. A persistent failure (a
# bad go.sum, a missing module) still fails, after the last attempt, with go's
# own exit status.
#
# GO_MOD_DOWNLOAD_ATTEMPTS (default 3) and GO_MOD_DOWNLOAD_DELAY seconds
# between attempts (default 5) exist for scripts/test-go-mod-download.sh.
set -u

attempts=${GO_MOD_DOWNLOAD_ATTEMPTS:-3}
delay=${GO_MOD_DOWNLOAD_DELAY:-5}

n=1
while :; do
	go mod download && exit 0
	status=$?
	if [ "$n" -ge "$attempts" ]; then
		echo "go mod download: failed after $n attempts (exit $status)" >&2
		exit "$status"
	fi
	echo "go mod download: attempt $n/$attempts failed (exit $status); retrying in ${delay}s" >&2
	sleep "$delay"
	n=$((n + 1))
done
