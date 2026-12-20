#!/bin/sh
# The agent's Java language server command, shaped like the gopls one (#818).
usage="usage: jdtls references|implementation|definition <path>:<line>:<column>
       jdtls workspace_symbol <name>"
[ $# -eq 2 ] || { echo "$usage" >&2; exit 2; }
exec curl -sS --fail-with-body --max-time 110 --get http://127.0.0.1:7777/ --data-urlencode "op=$1" --data-urlencode "at=$2"
