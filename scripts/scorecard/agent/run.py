#!/usr/bin/env python3
"""Ask the v1 questions of an agent that writes its own queries (#818).

    run.py --corpus sem|osh --arm base|t0|t1 --runs-dir <dir> --cap <usd> [--questions I01,I05] [--pass 1] [--jobs 3]

One headless Claude Code session per question, in an empty folder, with no built-in tool
and one tool server: SemSource's seven read tools (t0, t1: the stack on --url), or a shell
in the container agent/baseline.sh started (base). Grade with grade.py.

ACCOUNTING. Every session is `claude -p` under this machine's claude.ai login and draws on
the plan's limits. Dollars are Claude Code's list-price estimates, not charges, and the
cap is this script's own count of them. The script refuses to start under any API key or
token, or another login, and stops every session at the first usage or rate limit.

<dir>/<corpus>-<arm>/<question>-p<pass>.json is a finished run, beside its transcript
(.jsonl). A finished run is never repeated: run the same command again to resume.
<dir>/ledger.jsonl holds every attempt's cost, finished or not.

Exit: 0 all asked are finished; 1 some are not; 2 refused before any session; 3 stopped.
"""
import argparse, concurrent.futures, json, os, pathlib, signal, subprocess, sys, tempfile, threading, time, urllib.request

import grade

HERE = pathlib.Path(__file__).resolve().parent
MODEL, EFFORT = "claude-opus-5-5", "medium"   # the owner's approval names these
PER_RUN = 2.5                                 # list-price dollars one session may reach
SEMSOURCE = ["code_changes", "code_context", "code_impact", "code_search", "doc_context", "graph_search", "source_status"]
WRITES = ["add_source", "remove_source"]      # SemSource's two write tools, never offered
ANSWER = "StructuredOutput"                   # Claude Code's tool for --json-schema
OWN_ENDS = ("error_max_budget_usd",)   # the session's own budget: no answer is then a finding
KEYS = ("ANTHROPIC_API_KEY", "ANTHROPIC_AUTH_TOKEN", "CLAUDE_CODE_OAUTH_TOKEN")
LANGUAGE = {
    "sem": "gopls, run from inside a repository: `gopls references <file>:<line>:<column>`, also `implementation`, `definition`, `call_hierarchy` and `workspace_symbol <name>`",
    "osh": "a Java language server: `jdtls references <repository>/<path>:<line>:<column>`, also `implementation`, `definition` and `workspace_symbol <name>`"}


def refuse(why):
    print("refusing:", why, file=sys.stderr)
    sys.exit(2)


def child_env():
    """This environment without any Claude or Anthropic setting of the session that started us."""
    env = {k: v for k, v in os.environ.items() if not k.startswith(("ANTHROPIC", "CLAUDE"))}
    # Tool answers reach the agent whole (with relay.py), and every tool is in view from the start.
    env.update(MAX_MCP_OUTPUT_TOKENS="200000", ENABLE_TOOL_SEARCH="false", MCP_TIMEOUT="30000", MCP_TOOL_TIMEOUT="150000",
               CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC="1")
    return env


def settings_files():
    home = pathlib.Path.home() / ".claude"
    managed = [pathlib.Path("/Library/Application Support/ClaudeCode"), pathlib.Path("/etc/claude-code")]
    return [home / "settings.json", home / "settings.local.json"] + [f for d in managed for f in d.glob("**/*.json")]


def login_problem(claude):
    """Why these sessions would not run on the claude.ai plan, or None."""
    for k in KEYS + ("ANTHROPIC_BASE_URL", "CLAUDE_CODE_USE_BEDROCK", "CLAUDE_CODE_USE_VERTEX", "CLAUDE_CODE_USE_FOUNDRY"):
        if os.environ.get(k):
            return f"{k} is set"
    for f in settings_files():
        if f.is_file() and "apiKeyHelper" in f.read_text():
            return f"{f} sets apiKeyHelper"
    p = subprocess.run([claude, "auth", "status"], capture_output=True, text=True, env=child_env())
    try:
        method = json.loads(p.stdout).get("authMethod")
    except ValueError:
        method = None
    return None if method == "claude.ai" else f"claude auth status reports authMethod {method!r}, not 'claude.ai'"


def tier_of(config):
    """The tier a stack's config file sets. Its status cannot say: at Tier 0 the word search
    also reports an embedding that is ready."""
    c = json.loads(config.read_text())
    return "t1" if ((c.get("model_registry") or {}).get("capabilities") or {}).get("embedding") else "t0"


def stack_problem(url, config, arm, pins):
    """Why the stack on url is not this arm's, or None."""
    if not config or not config.is_file() or tier_of(config) != arm:
        return f"--config must name the stack's config file, and it must set {arm}"
    try:
        with urllib.request.urlopen(url + "/source-manifest/status", timeout=10) as r:
            s = json.load(r)
    except (OSError, ValueError) as e:
        return f"no status from {url}: {e}"
    emb, links = s.get("embedding") or {}, (s.get("doc_links") or {}).get("state")
    ready = (s.get("phase") == "ready", (s.get("index") or {}).get("ready") is True, emb.get("ready") is True or emb.get("state") == "disabled",
             links in (None, "reconciled", "none_requested"))   # inventory-lib.sh's stack_ready
    if not all(ready):
        return f"the stack is not ready: phase, index, embedding, doc_links are {ready}"
    served = {x["instance_name"].lower().replace("git-source-", "", 1): x.get("head_commit") for x in s.get("sources", []) if x.get("source_type") == "git"}
    wrong = {r: served.get(r) for r, pin in pins.items() if served.get(r) != pin}
    return f"the stack serves {wrong}, not the keys' pins" if wrong else None


def container_problem(name, pins):
    for r, pin in pins.items():
        p = subprocess.run(["docker", "exec", name, "git", "-C", f"/corpus/{r}", "rev-parse", "HEAD"], capture_output=True, text=True)
        if p.stdout.strip() != pin:
            return f"{name} holds {r} at {p.stdout.strip() or 'nothing'}, the keys are written against {pin}"
    p = subprocess.run(["docker", "inspect", "-f", "{{len .NetworkSettings.Networks}}", name], capture_output=True, text=True)
    return None if p.stdout.strip() == "0" else f"{name} has a network"


def is_limit(e):
    """Whether one event says the plan's limit is reached. A failed result can say subtype
    "success", so only the error fields and the rate-limit report are read."""
    info = e.get("rate_limit_info") or {}
    if info.get("status") == "rejected" or info.get("isUsingOverage") is True:
        return True
    codes = [e.get(k) for k in ("error_status", "api_error_status")]
    kinds = [x for x in (e.get("error"), e.get("api_error_type")) if isinstance(x, str)]
    if any(c in (402, 429) for c in codes) or any(k in ("rate_limit", "rate_limit_error", "billing_error") for k in kinds):
        return True
    text = e.get("result") if e.get("type") == "result" and e.get("is_error") else ""
    return isinstance(text, str) and "limit" in text.lower() and any(w in text.lower() for w in ("usage", "rate", "session", "weekly", "reached", "hit your"))


def setup_problem(init, want):
    """Why a session's first event is not the arm's setup, or None."""
    if set(init.get("tools", [])) != want:
        return f"tools {sorted(init.get('tools', []))}, expected {sorted(want)}"
    if [s.get("status") for s in init.get("mcp_servers", [])] != ["connected"]:
        return f"tool servers {init.get('mcp_servers')}"
    if init.get("model") != MODEL:
        return f"model {init.get('model')}"
    return None


def measure(events):
    """Calls and bytes of the tool answers the agent received, its own answer call left out,
    and how many of them Claude Code cut short."""
    names, bytes_, calls, cut = {}, 0, [], 0
    for e in events:
        content = (e.get("message") or {}).get("content")
        for b in content if isinstance(content, list) else []:
            if b.get("type") == "tool_use":
                names[b["id"]] = b["name"]
                if b["name"] != ANSWER:
                    calls.append(b["name"].split("__")[-1])
            elif b.get("type") == "tool_result" and names.get(b.get("tool_use_id")) != ANSWER:
                c = b.get("content")
                text = c if isinstance(c, str) else "".join(x.get("text", "") for x in c or [])
                bytes_ += len(text.encode())
                cut += text.startswith("<persisted-output>")
    return {"cut": cut, "calls": len(calls), "tools": {n: calls.count(n) for n in sorted(set(calls))}, "bytes": bytes_}


# shortcut: the cap and the stop live in one process. They are not kept across an interruption,
# a restart while sessions are still running, or two runs sharing a ledger; a session's cost is
# written only when it ends. Persist reservations and serialize ledger owners before any further
# agent measurement (#827).
class Runner:
    def __init__(self, a, server, want, prompt):
        self.a, self.server, self.want, self.prompt = a, server, want, prompt
        self.dir = a.runs_dir / f"{a.corpus}-{a.arm}"
        self.dir.mkdir(parents=True, exist_ok=True)
        self.ledger = a.runs_dir / "ledger.jsonl"
        self.lock, self.live, self.why = threading.Lock(), {}, None
        self.spent = sum(json.loads(x)["cost_usd"] for x in self.ledger.read_text().splitlines()) if self.ledger.exists() else 0.0

    def stop(self, why, kill=True):
        with self.lock:
            if self.why is None:
                self.why = why
                print("STOPPING every session:" if kill else "starting no more:", why, file=sys.stderr, flush=True)
            for p in self.live.values() if kill else ():
                try:
                    os.killpg(p.pid, signal.SIGKILL)
                except ProcessLookupError:
                    pass

    def ask(self, n, q):
        out = self.dir / f"{q['id']}-p{self.a.passno}.json"
        if out.exists():
            return print(f"{q['id']}: already finished", flush=True)
        with tempfile.TemporaryDirectory(prefix="agent-") as cwd:
            argv = [self.a.claude, "-p", q["question"], "--model", MODEL, "--effort", EFFORT, "--system-prompt", self.prompt,
                    "--restricted", "--strict-mcp-config", "--mcp-config", json.dumps({"mcpServers": self.server(n)}), "--setting-sources", "",
                    "--tools", "", "--allowedTools", *sorted(self.want - {ANSWER}), "--disallowedTools", *[f"mcp__semsource__{w}" for w in WRITES],
                    "--json-schema", (HERE / "schema.json").read_text(), "--max-budget-usd", str(PER_RUN), "--no-session-persistence",
                    "--output-format", "stream-json", "--verbose"]
            env = child_env()
            if self.a.stub:
                env.update(ANTHROPIC_BASE_URL=self.a.stub, ANTHROPIC_API_KEY="stub")
            with self.lock:
                if self.why:
                    return
                if self.spent + PER_RUN * (len(self.live) + 1) > self.a.cap + 1e-9:
                    over = f"${self.spent:.2f} spent and {len(self.live)} running: another session could pass the ${self.a.cap:g} cap"
                else:
                    over, t0 = None, time.time()
                    p = self.live[q["id"]] = subprocess.Popen(argv, cwd=cwd, env=env, stdin=subprocess.DEVNULL, stdout=subprocess.PIPE,
                                                              stderr=subprocess.STDOUT, text=True, start_new_session=True)
            if over:
                return self.stop(over, kill=False)
            events, problem = [], None
            with open(out.with_suffix(".jsonl"), "w") as log:
                for line in p.stdout:
                    log.write(line)
                    try:
                        e = json.loads(line)
                    except ValueError:
                        continue
                    events.append(e)
                    if e.get("type") == "system" and e.get("subtype") == "init":
                        problem = setup_problem(e, self.want)
                        if problem:
                            self.stop(f"{q['id']} is void: {problem}")
                    elif is_limit(e):
                        self.stop(f"{q['id']} met a usage or rate limit")
            p.wait()
        self.finish(q, out, events, problem, round(time.time() - t0))

    def finish(self, q, out, events, problem, seconds):
        result = next((e for e in events if e.get("type") == "result"), None)
        init = next((e for e in events if e.get("subtype") == "init"), {})
        answer = (result or {}).get("structured_output")
        models = sorted((result or {}).get("modelUsage") or {})
        if problem or (models and models != [MODEL]):
            status = "void"
        elif not init:
            status = "unfinished"      # no evidence the arm's setup ran: asked again
        elif isinstance(answer, dict) and not result.get("is_error"):
            status = "answered"
        elif result and not is_limit(result) and (result.get("subtype") in OWN_ENDS or result.get("subtype") == "success" and not result.get("is_error")):
            status = "no answer"       # it ended by itself, or at its own budget: a finding, not repeated
        else:
            status = "unfinished"      # any other failure, a connection error without a status among them: asked again
        # A killed session reports no cost: count all it could have spent.
        cost = result["total_cost_usd"] if result else PER_RUN if any(e.get("type") == "assistant" for e in events) else 0.0
        with self.lock:
            self.live.pop(q["id"])
            self.spent += cost
            with open(self.ledger, "a") as f:
                f.write(json.dumps({"run": f"{self.dir.name}/{out.stem}", "status": status, "cost_usd": cost, "reported": bool(result)}) + "\n")
            spent = self.spent
        if status in ("answered", "no answer"):
            record = {"id": q["id"], "corpus": self.a.corpus, "arm": self.a.arm, "pass": self.a.passno, "status": status, "answer": answer, **measure(events),
                      "cost_usd": cost, "usage": result.get("usage"), "turns": result.get("num_turns"), "seconds": seconds, "ended": result.get("terminal_reason") or result.get("subtype"),
                      "model": init.get("model"), "effort": EFFORT, "claude_code": init.get("claude_code_version"), "stub": bool(self.a.stub)}
            tmp = out.with_suffix(".tmp")
            tmp.write_text(json.dumps(record, indent=1, ensure_ascii=False) + "\n")
            tmp.rename(out)
        elif status == "void":
            self.stop(f"{q['id']} is void: {problem or 'models ' + ' '.join(models)}")
        print(f"{q['id']}: {status}, {seconds} s, ${cost:.2f} list price; ${spent:.2f} of ${self.a.cap:g} so far", flush=True)


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--corpus", choices=["sem", "osh"], required=True)
    ap.add_argument("--arm", choices=list(grade.ARMS), required=True)
    ap.add_argument("--runs-dir", type=pathlib.Path, required=True)
    ap.add_argument("--cap", type=float, required=True, help="list-price dollars over every attempt in --runs-dir")
    ap.add_argument("--questions", help="comma-separated ids; default every question of the corpus")
    ap.add_argument("--pass", dest="passno", type=int, default=1)
    ap.add_argument("--jobs", type=int, default=3)
    ap.add_argument("--url", default="http://127.0.0.1:48080")
    ap.add_argument("--config", type=pathlib.Path, help="for t0 and t1: the config file the stack on --url runs, which says its tier")
    ap.add_argument("--claude", default="claude")
    ap.add_argument("--stub", help="a loopback stand-in for the Claude API, with a dummy key: no real session")
    a = ap.parse_args()

    qs = [q for q in grade.questions() if q["corpus"] == a.corpus and q["run"] == q["id"]]
    pins = qs[0]["pins"]
    if a.questions:
        asked = a.questions.split(",")
        if set(asked) - {q["id"] for q in qs}:
            refuse(f"not questions of {a.corpus}: {' '.join(sorted(set(asked) - {q['id'] for q in qs}))}")
        qs = [q for q in qs if q["id"] in asked]
    if a.stub and not a.stub.startswith("http://127.0.0.1:"):
        refuse("--stub must be on http://127.0.0.1")
    problem = None if a.stub else login_problem(a.claude)
    if a.arm == "base":
        container = {"sem": "agent-baseline-go", "osh": "agent-baseline-java"}[a.corpus]
        problem = problem or container_problem(container, pins)
        want = {"mcp__baseline__shell", ANSWER}
        tools = ("The `shell` tool runs commands in a container with the repositories checked out under /corpus, read-only, with their git history. "
                 "It has grep, rg, git and " + LANGUAGE[a.corpus] + ".")

        def server(n):
            return {"baseline": {"command": sys.executable, "args": [str(HERE / "shell.py"), container, str(20000 + 1000 * a.passno + n)]}}
    else:
        problem = problem or stack_problem(a.url, a.config, a.arm, pins)
        want = {f"mcp__semsource__{t}" for t in SEMSOURCE} | {ANSWER}
        tools = "The tools query SemSource, a service that has indexed the repositories: code, documents, configuration and commit history."

        def server(_):
            return {"semsource": {"command": sys.executable, "args": [str(HERE / "relay.py"), a.url + "/mcp-gateway/mcp"]}}
    if problem:
        refuse(problem)

    prompt = (HERE / "prompt.md").read_text().replace("{repositories}", ", ".join(sorted(pins))).replace("{tools}", tools)
    r = Runner(a, server, want, prompt)
    with concurrent.futures.ThreadPoolExecutor(a.jobs) as pool:
        for f in [pool.submit(r.ask, n, q) for n, q in enumerate(qs)]:
            f.result()
    left = [q["id"] for q in qs if not (r.dir / f"{q['id']}-p{a.passno}.json").exists()]
    if left:
        print("not finished:", " ".join(left), "- run the same command again to ask only these", file=sys.stderr)
    sys.exit(3 if r.why else 1 if left else 0)


if __name__ == "__main__":
    main()
