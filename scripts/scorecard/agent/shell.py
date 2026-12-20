#!/usr/bin/env python3
"""The baseline agent's only tool (#818): a shell inside the baseline container.

    shell.py <container> <uid>        an MCP server on stdin and stdout

Each session runs as its own unprivileged user, so it can neither change the corpus
nor read another session's files. Output over LIMIT is cut, as Claude Code's own
shell tool does, and says so.
"""
import json, subprocess, sys

LIMIT, SECONDS = 30000, 120
container, uid = sys.argv[1:]
TOOL = {"name": "shell", "description": "Run a bash command in the container that holds the repositories, starting in /corpus. "
        f"Returns stdout and stderr together, at most {LIMIT} characters. A command may take {SECONDS} seconds.",
        "inputSchema": {"type": "object", "properties": {"command": {"type": "string"}}, "required": ["command"]}}


def shell(command):
    p = subprocess.run(["docker", "exec", "-u", uid, "-w", "/corpus", "-e", f"HOME=/tmp/{uid}", container, "timeout", "-k", "5", str(SECONDS),
                        "bash", "-c", 'umask 077; mkdir -p "$HOME"; exec 2>&1; eval "$1"', "bash", command],
                       stdin=subprocess.DEVNULL, stdout=subprocess.PIPE, stderr=subprocess.STDOUT)
    text = p.stdout.decode(errors="replace")
    if len(text) > LIMIT:
        text = text[:LIMIT] + f"\n[cut: {len(text) - LIMIT} more characters]"
    if p.returncode:
        text += f"\n[exit status {p.returncode}]" + (" timed out" if p.returncode == 124 else "")
    return text or "[no output]"


for line in sys.stdin:
    m = json.loads(line)
    if "id" not in m:
        continue
    result = {}
    if m["method"] == "initialize":
        result = {"protocolVersion": m["params"]["protocolVersion"], "capabilities": {"tools": {}}, "serverInfo": {"name": "shell", "version": "1"}}
    elif m["method"] == "tools/list":
        result = {"tools": [TOOL]}
    elif m["method"] == "tools/call":
        result = {"content": [{"type": "text", "text": shell(m["params"]["arguments"]["command"])}]}
    print(json.dumps({"jsonrpc": "2.0", "id": m["id"], "result": result}), flush=True)
