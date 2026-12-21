#!/bin/bash
# gopls through the container's one warm server (#818). The server prints a
# harmless warning whenever a client leaves; only that line is dropped.
exec /usr/local/libexec/gopls -remote="unix;/run/gopls.sock" "$@" \
	2> >(grep -v 'while diagnosing orphaned files: session is shut down' >&2)
