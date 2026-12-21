#!/usr/bin/env python3
"""SemSource's MCP endpoint, passed through unchanged but for one mark (#818).

    relay.py <mcp-url>        an MCP server on stdin and stdout

Claude Code puts a tool answer over about 50,000 characters into a file and shows the
agent 2 KB of it. SemSource's answers reach 53 KB, and these agents have no file tool, so
each tool is marked as allowed a larger answer. Nothing the agent reads is changed.
"""
import json, sys, urllib.error, urllib.request

url, session, version = sys.argv[1], None, None
for line in sys.stdin:
    m = json.loads(line)
    head = {"Content-Type": "application/json", "Accept": "application/json, text/event-stream"}
    head.update({k: v for k, v in (("Mcp-Session-Id", session), ("MCP-Protocol-Version", version)) if v})
    try:
        with urllib.request.urlopen(urllib.request.Request(url, line.encode(), head), timeout=150) as r:
            session = r.headers.get("Mcp-Session-Id") or session
            body = r.read().decode()
    except (OSError, urllib.error.URLError) as e:
        body = json.dumps({"jsonrpc": "2.0", "id": m.get("id"), "error": {"code": -32000, "message": f"SemSource did not answer: {e}"}})
    if "id" not in m:
        continue
    frames = [x[6:] for x in body.splitlines() if x.startswith("data: ")] or [body]
    reply = next(f for f in map(json.loads, frames) if f.get("id") == m["id"])
    if m["method"] == "initialize":
        version = reply.get("result", {}).get("protocolVersion")
    if m["method"] == "tools/list":
        for t in reply.get("result", {}).get("tools", []):
            t.setdefault("_meta", {})["anthropic/maxResultSizeChars"] = 500000
    print(json.dumps(reply), flush=True)
