#!/usr/bin/env python3
"""A stand-in for the Claude API and for a SemSource stack, so run.py is tested without a real session (#818).

    stub.py <port> <script.json> <requests.jsonl>

<script.json> is {"turns": [...], "status": {...}, "tools": [...]}. Each API request gets the
turn its conversation has reached: {"tool": name, "input": {...}} or {"error": <http status>}.
"status" answers /source-manifest/status, and "tools" names the tools of a stand-in MCP
server whose every answer is "answer" in the script. Requests are written without headers.
"""
import http.server, json, sys

port, script, log = int(sys.argv[1]), json.load(open(sys.argv[2])), sys.argv[3]


class Stub(http.server.BaseHTTPRequestHandler):
    def reply(self, code, body, kind="application/json"):
        body = body.encode()
        self.send_response(code)
        self.send_header("Content-Type", kind)
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def do_GET(self):
        ok = self.path == "/source-manifest/status" and "status" in script
        self.reply(200 if ok else 404 if self.path != "/mcp-gateway/mcp" else 405, json.dumps(script.get("status", {})))

    do_HEAD = do_GET

    def do_POST(self):
        req = json.loads(self.rfile.read(int(self.headers.get("Content-Length", 0))) or "{}")
        if self.path == "/mcp-gateway/mcp":
            return self.mcp(req)
        if not self.path.startswith("/v1/messages") or "count_tokens" in self.path:
            return self.reply(404, "{}")
        with open(log, "a") as f:
            f.write(json.dumps(req) + "\n")
        turn = script["turns"][min(sum(m["role"] == "assistant" for m in req["messages"]), len(script["turns"]) - 1)]
        if "error" in turn:
            kind = "rate_limit_error" if turn["error"] == 429 else "invalid_request_error"
            return self.reply(turn["error"], json.dumps({"type": "error", "error": {"type": kind, "message": "stub"}}))
        usage = {"input_tokens": 1000, "cache_creation_input_tokens": 0, "cache_read_input_tokens": 0, "output_tokens": 1}
        n = len(req["messages"])
        events = [
            {"type": "message_start", "message": {"id": f"msg_{n}", "type": "message", "role": "assistant", "model": req["model"], "content": [],
                                                  "stop_reason": None, "stop_sequence": None, "usage": usage}},
            {"type": "content_block_start", "index": 0, "content_block": {"type": "tool_use", "id": f"toolu_{n}", "name": turn["tool"], "input": {}}},
            {"type": "content_block_delta", "index": 0, "delta": {"type": "input_json_delta", "partial_json": json.dumps(turn["input"])}},
            {"type": "content_block_stop", "index": 0},
            {"type": "message_delta", "delta": {"stop_reason": "tool_use", "stop_sequence": None}, "usage": {"output_tokens": 100}},
            {"type": "message_stop"}]
        self.reply(200, "".join(f"event: {e['type']}\ndata: {json.dumps(e)}\n\n" for e in events), "text/event-stream")

    def mcp(self, req):
        if "id" not in req:
            return self.reply(202, "")
        result = {"initialize": lambda: {"protocolVersion": req["params"]["protocolVersion"], "capabilities": {"tools": {}}, "serverInfo": {"name": "stub", "version": "1"}},
                  "tools/list": lambda: {"tools": [{"name": t, "description": t, "inputSchema": {"type": "object"}} for t in script["tools"]]},
                  "tools/call": lambda: {"content": [{"type": "text", "text": script["answer"]}]}}.get(req["method"], lambda: {})()
        self.reply(200, json.dumps({"jsonrpc": "2.0", "id": req["id"], "result": result}))

    def log_message(self, *args):
        pass


http.server.ThreadingHTTPServer(("127.0.0.1", port), Stub).serve_forever()
