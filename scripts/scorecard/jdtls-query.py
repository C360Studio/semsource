#!/usr/bin/env python3
"""Answer the Java language server steps of OSH question sets (#680).

Runs INSIDE the throwaway container, never beside a SemSource stack:

    jdtls-query.py <jdtls-home> <checkout> <repo-name> <out.json> <set.json>...
    jdtls-query.py <jdtls-home> <checkout> <repo-name> --serve <port>

It reads every `"$JDTLS" <op> <repo>/<path>:<line>:<col>` step of the sets, asks
Eclipse JDT Language Server each one, and writes the answers with three timings
per step. JDTLS_JAVA is the Java the server itself runs on (1.64.0 needs 25);
the project's Gradle build uses JAVA_HOME. inventory.sh replays them (jdtls-replay.sh). It never reads a key. With --serve it stays up instead
and answers one query at a time on the loopback address (#818: agent/jdtls-client.sh).
"""
import glob, json, os, re, subprocess, sys, threading, time
from urllib.parse import unquote

home, root, repo, out, *sets = sys.argv[1:]
port = int(sets.pop()) if out == "--serve" else None
steps = []
for s in sets:
    for q in json.load(open(s))["questions"]:
        for c in q["grep_gopls"]:
            for m in re.finditer(r'"\$JDTLS" (references|implementation) (\S+):(\d+):(\d+)', c["cmd"]):
                if m.groups() not in steps:
                    steps.append(m.groups())

launcher = glob.glob(home + "/plugins/org.eclipse.equinox.launcher_*.jar")[0]
p = subprocess.Popen(
    [os.environ.get("JDTLS_JAVA", "java"), "-Declipse.application=org.eclipse.jdt.ls.core.id1", "-Dosgi.bundles.defaultStartLevel=4",
     "-Declipse.product=org.eclipse.jdt.ls.core.product", "-Xmx4g", "--add-modules=ALL-SYSTEM",
     "--add-opens", "java.base/java.util=ALL-UNNAMED", "--add-opens", "java.base/java.lang=ALL-UNNAMED",
     "-jar", launcher, "-configuration", home + "/config_linux", "-data", "/work/jdtls-data"],
    stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=open("/work/jdtls.err", "w"))
replies, diags, ready = {}, {}, threading.Event()
lock, replied = threading.Lock(), threading.Condition()


def send(msg):
    b = json.dumps({"jsonrpc": "2.0", **msg}).encode()
    with lock:
        p.stdin.write(b"Content-Length: %d\r\n\r\n" % len(b) + b)
        p.stdin.flush()


def pump():
    while True:
        n = 0
        while True:
            line = p.stdout.readline()
            if not line:
                p.wait()  # the server is gone: wake the waiters, which check
                ready.set()
                with replied:
                    replied.notify_all()
                return
            if line == b"\r\n":
                break
            if line.lower().startswith(b"content-length:"):
                n = int(line.split(b":")[1])
        m = json.loads(p.stdout.read(n))
        if "method" in m:
            if m["method"] == "language/status":
                if m["params"].get("type") == "ServiceReady":
                    ready.set()
            if m["method"] == "textDocument/publishDiagnostics":
                errs = [d["message"] for d in m["params"]["diagnostics"] if d.get("severity") == 1]
                diags[m["params"]["uri"]] = errs
            if "id" in m:  # a server request: answer it, or the import stalls
                r = [None] * len(m["params"]["items"]) if m["method"] == "workspace/configuration" else None
                send({"id": m["id"], "result": r})
        else:
            with replied:
                replies[m["id"]] = m
                replied.notify_all()


threading.Thread(target=pump, daemon=True).start()
ids = iter(range(1, 10**6))


def call(method, params, timeout=1800):
    i = next(ids)
    send({"id": i, "method": method, "params": params})
    with replied:
        replied.wait_for(lambda: i in replies or p.poll() is not None, timeout)
        if i not in replies:
            raise SystemExit(f"{method}: no reply (server exit status {p.poll()}; see /work/jdtls.err)")
    if "error" in replies[i]:
        raise SystemExit(f"{method}: {replies[i]['error']}")
    return replies.pop(i)["result"]


settings = {"java": {"import": {"gradle": {"enabled": True, "wrapper": {"enabled": True},
                                           "java": {"home": os.environ.get("JAVA_HOME")}}},
                     "autobuild": {"enabled": True}, "references": {"includeDecompiledSources": False}}}
t0 = time.time()
uri = "file://" + root
call("initialize", {"processId": None, "rootUri": uri, "workspaceFolders": [{"uri": uri, "name": repo}],
                    "initializationOptions": {"settings": settings, "workspaceFolders": [uri]},
                    "capabilities": {"workspace": {"configuration": True, "workspaceFolders": True},
                                     "textDocument": {"implementation": {"linkSupport": False}}}})
send({"method": "initialized", "params": {}})
if not ready.wait(2400) or p.poll() is not None:
    raise SystemExit("the server never became ready")
call("java/buildWorkspace", True)   # a full build, so every project is indexed and compiled
ready_s = round(time.time() - t0)
projects = call("workspace/executeCommand", {"command": "java.project.getAll", "arguments": []})
print("ready after", ready_s, "s;", len(projects), "projects;", sum(1 for e in diags.values() if e), "files with errors", flush=True)



def lookup(op, at):
    """One agent query: the lines to print, or ValueError with what was wrong."""
    if op == "workspace_symbol":
        found = [(s["location"], f'{s["name"]} ({s.get("containerName", "")})') for s in call("workspace/symbol", {"query": at}) or []]
    else:
        m = re.fullmatch(r"(?:\./|/corpus/)?" + re.escape(repo) + r"/(\S+):(\d+):(\d+)", at)
        if op not in ("references", "implementation", "definition") or not m:
            raise ValueError("expected references, implementation or definition and <repository>/<path>:<line>:<column>")
        f = os.path.realpath(os.path.join(root, m[1]))
        if not f.startswith(root + "/") or not os.path.isfile(f):
            raise ValueError("no such file: " + at)
        params = {"textDocument": {"uri": "file://" + f}, "position": {"line": int(m[2]) - 1, "character": int(m[3]) - 1}}
        if op == "references":
            params["context"] = {"includeDeclaration": False}
        send({"method": "textDocument/didOpen", "params": {"textDocument": {
            "uri": "file://" + f, "languageId": "java", "version": 1, "text": open(f).read()}}})
        res = call("textDocument/" + op, params) or []
        send({"method": "textDocument/didClose", "params": {"textDocument": {"uri": "file://" + f}}})
        found = [(x, "") for x in ([res] if isinstance(res, dict) else res)]
    return sorted({f'{unquote(x["uri"]).replace(uri, repo, 1)}:{x["range"]["start"]["line"] + 1}:{x["range"]["start"]["character"] + 1} {label}'.strip()
                   for x, label in found if x["uri"].startswith(uri)})


if port:
    import http.server
    from urllib.parse import parse_qs, urlparse

    class Handler(http.server.BaseHTTPRequestHandler):
        def do_GET(self):
            q = {k: v[0] for k, v in parse_qs(urlparse(self.path).query).items()}
            try:
                code, text = 200, "\n".join(lookup(q.get("op"), q.get("at", ""))) or "no locations found"
            except (ValueError, SystemExit) as e:
                code, text = 400, str(e)
            body = (text + "\n").encode()
            self.send_response(code)
            self.send_header("Content-Length", str(len(body)))
            self.end_headers()
            self.wfile.write(body)

        def log_message(self, *args):
            pass

    http.server.HTTPServer(("127.0.0.1", port), Handler).serve_forever()

answers = {}
for op, path, line, col in steps:
    rel = path.split("/", 1)[1]
    u = f"{uri}/{rel}"
    send({"method": "textDocument/didOpen", "params": {"textDocument": {
        "uri": u, "languageId": "java", "version": 1, "text": open(f"{root}/{rel}").read()}}})
    ms = []
    for _ in range(3):
        params = {"textDocument": {"uri": u}, "position": {"line": int(line) - 1, "character": int(col) - 1}}
        if op == "references":
            params["context"] = {"includeDeclaration": False}
        t = time.time()
        res = call("textDocument/" + op, params) or []
        ms.append(round((time.time() - t) * 1000))
    lines = sorted({(unquote(r["uri"]).replace(uri, repo, 1), r["range"]["start"]["line"] + 1,
                     r["range"]["start"]["character"] + 1) for r in res if r["uri"].startswith(uri)})
    answers[f"{op} {path}:{line}:{col}"] = {"lines": [f"{a}:{b}:{c}" for a, b, c in lines], "latency_ms": ms}
    print(op, path, line, len(lines), "locations", ms, flush=True)

head = subprocess.run(["git", "-C", root, "rev-parse", "HEAD"], capture_output=True, text=True).stdout.strip()
json.dump({"server": "Eclipse JDT Language Server 1.64.0", "pins": {repo: head}, "ready_seconds": ready_s,
           "projects": sorted(x.replace(uri, "").strip("/") or "(root)" for x in projects),
           "files_with_errors": sorted(k.replace(uri + "/", "") for k, e in diags.items() if e),
           "answers": answers}, open(out, "w"), indent=1)
p.kill()
