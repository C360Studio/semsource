#!/usr/bin/env python3
"""Tests of the agent measurement (#818). No stack, no container and no real session.

Grading runs on a small repository made here; every expected value is written by hand. The
runner is tested with a scripted `claude`, and, where the real one is installed, against
stub.py in place of the API.
"""
import json, os, pathlib, shutil, socket, subprocess, sys, tempfile, time, unittest

HERE = pathlib.Path(__file__).resolve().parent
sys.path.insert(0, str(HERE))
import grade, judge, run  # noqa: E402

REPO = "github-com-acme-app"
GO = "package a\n\ntype T struct{}\n\nfunc (t *T) Load() {\n\tkey()\n}\n\nfunc key() {}\n"
DOC = "# Guide\n\nintro\n\n## Loading\n\nkey is read\n\n```sh\n# not a heading\n```\n\n### Details\n\nmore\n\n## Other\n\nx\n\n## Other\n\ny\n"


def git(d, *a):
    return subprocess.run(["git", "-C", str(d), "-c", "user.name=t", "-c", "user.email=t@example.com", *a], check=True, capture_output=True, text=True).stdout.strip()


class Grading(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.tmp = tempfile.TemporaryDirectory()
        cls.root = pathlib.Path(cls.tmp.name).resolve()
        d = cls.root / REPO
        (d / "pkg").mkdir(parents=True)
        (d / "docs").mkdir()
        (d / "pkg/a.go").write_text(GO)
        (d / "docs/guide.md").write_text(DOC)
        (d / "go.mod").write_text("module a\n\nrequire example.com/lib v1.2.3\n")
        git(d, "init", "-q")
        git(d, "add", "-A")
        git(d, "commit", "-qm", "first")
        cls.sha = git(d, "rev-parse", "HEAD")
        cls.q = {"id": "Q1", "run": "Q1", "corpus": "sem", "set": "inventory", "question": "?", "any": False, "pins": {REPO: cls.sha, "github-com-acme-lib": "0"}, "entries": [
            {"id": "K1", "kind": "code", "repo": REPO, "path": "pkg/a.go", "symbol": "Load", "lines": [[5, 7]]},
            {"id": "D1", "kind": "doc", "repo": REPO, "path": "docs/guide.md", "sections": ["Guide § Loading"], "lines": [[7, 7]]},
            {"id": "C1", "kind": "commit", "repo": REPO, "sha": cls.sha},
            {"id": "B1", "kind": "config", "repo": REPO, "path": "go.mod", "name": "example.com/lib", "version": "v1.2.3", "lines": [[3, 3]]}]}

    @classmethod
    def tearDownClass(cls):
        cls.tmp.cleanup()

    def earns(self, **item):
        _, lacks, ids = grade.earned({"repository": REPO, "why": "", **item}, self.q, self.root)
        return ids, lacks

    def test_code(self):
        p = {"kind": "code", "path": "pkg/a.go"}
        for item in ({"symbol": "Load"}, {"symbol": "(*T).Load"}, {"symbol": "T.Load()"}, {"symbol": "func (t *T) Load()"}, {"line": 6}):
            self.assertEqual(self.earns(**p, **item), (["K1"], None), item)
        self.assertEqual(self.earns(**p, symbol="key"), ([], None), "another symbol of the same file")
        self.assertEqual(self.earns(**p, symbol="Loa"), ([], "symbol"), "part of a name")
        self.assertEqual(self.earns(**p, line=9), ([], None), "a line outside the span")
        self.assertEqual(self.earns(**p, line=900), ([], "line"))
        self.assertEqual(self.earns(**p), ([], None), "a file alone names no symbol")
        self.assertEqual(self.earns(kind="code", path="pkg/b.go", symbol="Load"), ([], "file"))

    def test_spelling_of_places(self):
        for repo in (REPO, "acme/app", "app", "https://github.com/acme/app.git"):
            self.assertEqual(self.earns(kind="code", repository=repo, path="pkg/a.go", symbol="Load"), (["K1"], None), repo)
        self.assertEqual(self.earns(kind="code", repository="other", path="pkg/a.go", symbol="Load"), ([], "repository"))
        for path in ("a.go", f"/corpus/{REPO}/pkg/a.go"):
            self.assertEqual(self.earns(kind="code", path=path, symbol="Load"), (["K1"], None), path)

    def test_doc(self):
        p = {"kind": "doc", "path": "docs/guide.md"}
        for item in ({"section": "Loading"}, {"section": "## `Loading`"}, {"section": "Guide § Loading"}, {"section": "Details"}, {"line": 7}, {"line": 10}):
            self.assertEqual(self.earns(**p, **item), (["D1"], None), item)
        for item in ({"section": "Guide"}, {"section": "Other"}, {"section": "Other § Loading"}, {"line": 3}, {}):
            self.assertEqual(self.earns(**p, **item)[0], [], item)

    def test_commit_and_config(self):
        self.assertEqual(self.earns(kind="commit", commit=self.sha[:8]), (["C1"], None))
        self.assertEqual(self.earns(kind="commit", commit=self.sha[:5]), ([], "commit"), "too short to name one")
        self.assertEqual(self.earns(kind="commit", commit="f" * 40), ([], "commit"))
        self.assertEqual(self.earns(kind="config", path="go.mod", name="example.com/lib", version="v1.2.3"), (["B1"], None))
        self.assertEqual(self.earns(kind="config", path="go.mod", name="lib", version="v1.2.3", line=3), (["B1"], None))
        self.assertEqual(self.earns(kind="config", path="go.mod", name="example.com/lib", version="v1.2.4", line=3), ([], "version"))

    def test_one_kind_never_earns_another(self):
        self.assertEqual(self.earns(kind="doc", path="pkg/a.go", line=6)[0], [])

    def run_of(self, complete, *items):
        return {"id": "Q1", "arm": "t0", "pass": 1, "status": "answered", "bytes": 10, "calls": 2, "cost_usd": 0.1,
                "answer": {"complete": complete, "items": [{"repository": REPO, "why": "", **i} for i in items]}}

    def test_wrong_claims(self):
        load, key = {"kind": "code", "path": "pkg/a.go", "symbol": "Load"}, {"kind": "code", "path": "pkg/a.go", "symbol": "key"}
        g, out = grade.grade(self.run_of(True, load, key), [self.q], self.root, {})
        k = f"Q1|code|{REPO}|pkg/a.go|key|"
        self.assertEqual((g[0]["found"], g[0]["missed"], g[0]["false_complete"], g[0]["false_items"], g[0]["unjudged"], list(out)), (["K1"], ["D1", "C1", "B1"], True, [], 1, [k]))
        self.assertNotIn("arm", json.dumps(out))
        g, _ = grade.grade(self.run_of(False, load, key), [self.q], self.root, {k: {"verdict": "false"}})
        self.assertEqual((g[0]["false_complete"], g[0]["false_items"], g[0]["unjudged"]), (False, [k], 0))
        g, _ = grade.grade(self.run_of(False, load, key), [self.q], self.root, {k: {"verdict": "true"}})
        self.assertEqual(g[0]["false_items"], [])

    def test_one_run_two_keys(self):
        other = dict(self.q, id="Q2", any=True, entries=[self.q["entries"][0], dict(self.q["entries"][1], id="D9")])
        g, out = grade.grade(self.run_of(True, {"kind": "code", "path": "pkg/a.go", "symbol": "Load"}), [self.q, other], self.root, {})
        self.assertEqual([(x["id"], x["whole"], x["false_complete"], x["missed"]) for x in g], [("Q1", False, True, ["D1", "C1", "B1"]), ("Q2", True, False, [])])
        self.assertEqual(out, {}, "an item that earns under either key is not outside")

    def test_no_answer_scores_nothing(self):
        g, _ = grade.grade(dict(self.run_of(False), answer=None, status="no answer"), [self.q], self.root, {})
        self.assertEqual((g[0]["found"], g[0]["false_complete"], g[0]["of"]), ([], False, 4))

    def test_repeat_rule(self):
        rep, stop = "repeat", "stop"
        for corpus, band, scores, wrong, want in (
                ("sem", "relationship", [3], 0, stop), ("sem", "relationship", [4], 0, rep), ("sem", "relationship", [5], 0, rep), ("sem", "relationship", [6], 0, stop),
                ("osh", "relationship", [4], 0, rep), ("osh", "relationship", [6], 0, stop), ("sem", "inventory", [50], 0, stop), ("sem", "inventory", [51], 0, rep),
                ("sem", "inventory", [68], 0, rep), ("sem", "inventory", [69], 0, stop), ("osh", "inventory", [0], 0, rep), ("osh", "inventory", [13], 0, rep),
                ("sem", "inventory", [59, 61], 0, rep), ("sem", "inventory", [59, 51], 0, stop), ("sem", "inventory", [59, 61, 60], 0, stop), ("sem", "relationship", [4], 1, stop)):
            self.assertTrue(grade.decide(corpus, band, scores, wrong).startswith(want), (corpus, band, scores, wrong))

    def test_totals(self):
        qs = [dict(self.q, id=i, run=i, set="relationship") for i in ("A", "B")]
        row = {"corpus": "sem", "set": "relationship", "arm": "t0", "of": 1, "false_complete": False, "false_items": [], "unjudged": 0, "bytes": 5, "calls": 1, "found": []}
        sets, marks = grade.total([dict(row, id="A", whole=True, **{"pass": 1}), dict(row, id="B", whole=False, **{"pass": 1}), dict(row, id="A", whole=True, **{"pass": 2})], qs)
        self.assertEqual([(s["pass"], s["score"], s["of"], s["whole_set"], s["bytes"]) for s in sets], [(1, 1, 2, True, 10), (2, 1, 1, False, 5)])
        self.assertEqual([(m["scores"], m["score_met"]) for m in marks], [([1], False)], "half a pass is no score")

    def test_score_alone(self):
        g = lambda found, of, whole=False: {"found": ["x"] * found, "of": of, "whole": whole}  # noqa: E731
        self.assertTrue(grade.flips("inventory", [g(8, 10), g(53, 64)], 60), "losing the first question's 8 leaves 53")
        self.assertFalse(grade.flips("inventory", [g(3, 3)] * 22, 60), "66, and no question holds more than 3")
        self.assertTrue(grade.flips("inventory", [g(5, 10), g(50, 64)], 60), "the first question's 5 missing would reach 60")
        self.assertFalse(grade.flips("inventory", [g(5, 6), g(50, 52)], 60), "at most 2 more")
        self.assertTrue(grade.flips("relationship", [g(1, 1, True)] * 5 + [g(0, 1)] * 2, 5))
        self.assertFalse(grade.flips("relationship", [g(1, 1, True)] * 6 + [g(0, 1)], 5))
        self.assertTrue(grade.flips("relationship", [g(1, 1, True)] * 4 + [g(0, 1)] * 2, 5))

    def test_one_session_counts_once(self):
        row = {"corpus": "sem", "arm": "t0", "pass": 1, "bytes": 100, "calls": 3, "cost_usd": 0.5}
        got = grade.sessions([dict(row, id="I01", run="I01"), dict(row, id="R03", run="I01"), dict(row, id="I02", run="I02", bytes=10, calls=1)])
        self.assertEqual([(s["sessions"], s["bytes"], s["calls"], s["cost_usd"]) for s in got], [(2, 110, 4, 1.0)])

    def test_the_sets(self):
        qs = grade.questions()
        self.assertEqual({(c, s): sum(len(q["entries"]) if s == "inventory" else 1 for q in qs if (q["corpus"], q["set"]) == (c, s)) for c, s in grade.MARKS},
                         {("sem", "inventory"): 74, ("osh", "inventory"): 13, ("sem", "relationship"): 7, ("osh", "relationship"): 6})
        self.assertEqual(len({q["run"] for q in qs}), 21)
        self.assertTrue(all(q["question"] for q in qs if q["run"] == q["id"]))
        saved = {q["id"]: q for q in json.loads((grade.CARD / "questions-rel.json").read_text())["questions"]}
        for q in qs:
            if q["id"] in ("R04", "R05", "R06"):
                self.assertEqual(q["question"], saved[q["id"]]["args"]["query"])


class Judging(unittest.TestCase):
    def test_only_a_real_call_is_recorded(self):
        with tempfile.TemporaryDirectory() as t:
            root = pathlib.Path(t).resolve()
            home = root / "github-com-acme-lib/msg"
            (root / REPO).mkdir()
            home.mkdir(parents=True)
            imp = 'package a\n\nimport m "example.com/lib/msg"\n\n'
            (root / REPO / "a.go").write_text(imp + "func Calls() {\n\tm.New(1)\n}\n\nfunc Says() {\n\t// m.New(1)\n}\n\nfunc Other() {\n\tx.New(1)\n}\n\nfunc (t *T) Same() {\n}\n\nfunc (u *U) Same() {\n\tm.New(2)\n}\n")
            (root / REPO / "b.go").write_text('package a\n\nimport m "example.com/fork/msg"\n\nfunc Calls() {\n\tm.New(1)\n}\n')
            (home / "m.go").write_text("package msg\n\nfunc New(i int) {\n}\n\nfunc Own() {\n\tNew(3)\n}\n")
            target = ("New", "example.com/lib/msg", "github-com-acme-lib/msg")
            def ask(path, symbol, repo=REPO, **more):
                return judge.calls(target, {"kind": "code", "repository": repo, "path": path, "symbol": symbol, **more}, root)
            self.assertEqual(ask("a.go", "Calls"), "line 6: m.New(1)")
            self.assertEqual(ask("a.go", "Same", line=21), "line 21: m.New(2)")
            self.assertEqual(ask("msg/m.go", "Own", repo="github-com-acme-lib"), "line 7: New(3)")
            for path, symbol in (("a.go", "Says"), ("a.go", "Other"), ("a.go", "Absent"), ("b.go", "Calls"), ("c.go", "Calls")):
                self.assertIsNone(ask(path, symbol), (path, symbol))
            self.assertIsNone(ask("msg/m.go", "New", repo="github-com-acme-lib"), "its own declaration")

    def test_no_read_leaves_the_pinned_repository(self):
        with tempfile.TemporaryDirectory() as t:
            root = pathlib.Path(t).resolve() / "sem"
            pins = grade.questions()[0]["pins"]
            repo, run_id = root / sorted(pins)[0], grade.questions()[0]["run"]
            (root / "github-com-acme-other").mkdir(parents=True)
            (root / "github-com-acme-other/secret.md").write_text("SIBLING TEXT\n")
            repo.mkdir()
            (repo / "own.md").write_text("# Own\n\nown text\n")
            (repo / "link.md").symlink_to(root / "github-com-acme-other/secret.md")
            git(repo, "init", "-q")
            git(repo, "add", "-A")
            git(repo, "commit", "-qm", "first")
            escapes = [{"kind": "doc", "repository": repo.name, "path": "../github-com-acme-other/secret.md"},
                       {"kind": "doc", "repository": repo.name, "path": "link.md"},
                       {"kind": "doc", "repository": "github-com-acme-other", "path": "secret.md"},
                       {"kind": "commit", "repository": repo.name, "commit": "--output=" + t + "/x"}]
            for item in escapes[:2]:
                self.assertEqual(grade.resolve(item, root, {repo.name: "0"})[1], "file", item)
                self.assertEqual(judge.excerpt(item, root, set()), "no such file", item)
            self.assertEqual(judge.excerpt(escapes[3], root, set()), "no such commit")
            self.assertIn("own text", judge.excerpt({"kind": "doc", "repository": repo.name, "path": "own.md"}, root, set()))
            outside = {f"{run_id}|{i}": {"question": "?", "why": "", "not_in_corpus": None, "item": item} for i, item in enumerate(escapes)}
            runs = root.parent / "runs"
            runs.mkdir()
            (runs / "outside.json").write_text(json.dumps(outside))
            subprocess.run([sys.executable, str(HERE / "judge.py"), str(runs), "--corpora", str(root.parent)], check=True, capture_output=True)
            page = (runs / "to-judge.md").read_text()
            self.assertEqual((page.count("## "), "SIBLING" in page, (pathlib.Path(t) / "x").exists()), (4, False, False), page)


FAKE = '''#!/usr/bin/env python3
import json, os, sys, time
plan = json.load(open(os.environ["FAKE_PLAN"]))
if sys.argv[1:] == ["auth", "status"]:
    print(json.dumps({"authMethod": plan.get("auth", "claude.ai")})); sys.exit()
q = sys.argv[sys.argv.index("-p") + 1]
open(os.environ["FAKE_PLAN"] + ".log", "a").write(json.dumps({"q": q, "argv": sys.argv, "env": sorted(k for k in os.environ if k.startswith(("CLAUDE", "ANTHROPIC")))}) + "\\n")
for e in plan["events"].get(q, plan["events"]["*"]):
    if "sleep" in e: time.sleep(e["sleep"])
    else: print(json.dumps(e), flush=True)
'''
TOOLS = [f"mcp__semsource__{t}" for t in run.SEMSOURCE] + ["StructuredOutput"]
INIT = {"type": "system", "subtype": "init", "tools": TOOLS, "mcp_servers": [{"name": "semsource", "status": "connected"}], "model": run.MODEL}
DONE = {"type": "result", "subtype": "success", "is_error": False, "total_cost_usd": 0.5, "structured_output": {"complete": False, "items": []}, "modelUsage": {run.MODEL: {}}}
TALK = {"type": "assistant", "message": {"content": [{"type": "tool_use", "id": "1", "name": "mcp__semsource__code_search"}]}}


def free_port():
    with socket.socket() as s:
        s.bind(("127.0.0.1", 0))
        return s.getsockname()[1]


class Stub:
    def __init__(self, d, script):
        self.port, self.log = free_port(), d / "requests.jsonl"
        (d / "stub.json").write_text(json.dumps(script))
        self.p = subprocess.Popen([sys.executable, str(HERE / "stub.py"), str(self.port), str(d / "stub.json"), str(self.log)])
        self.url = f"http://127.0.0.1:{self.port}"
        for _ in range(100):
            with socket.socket() as s:
                if s.connect_ex(("127.0.0.1", self.port)) == 0:
                    return
            time.sleep(0.05)

    def close(self):
        self.p.kill()
        self.p.wait()


def stack(embedding="ready", pins=None):
    pins = pins or json.loads((HERE / "relationship-rel.json").read_text())["pins"]
    return {"phase": "ready", "index": {"ready": True}, "embedding": {"state": embedding, "ready": embedding == "ready"},
            "sources": [{"source_type": "git", "instance_name": "git-source-" + r, "head_commit": p} for r, p in pins.items()]}


class Running(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.d = pathlib.Path(tmp.name)
        self.texts = {q["id"]: q["question"] for q in grade.questions()}
        fake = self.d / "claude"
        fake.write_text(FAKE)
        fake.chmod(0o755)

    def start(self, events, asked="I02,I03", cap=15, env=None, script=None, arm="t0", jobs=1, auth="claude.ai", config="rel-v1/rel.json"):
        stub = Stub(self.d, {"turns": [], "tools": [], "status": stack(), **(script or {})})
        self.addCleanup(stub.close)
        plan = self.d / "plan.json"
        plan.write_text(json.dumps({"auth": auth, "events": {self.texts.get(k, k): v for k, v in events.items()}}))
        clean = {k: v for k, v in os.environ.items() if not k.startswith(("CLAUDE", "ANTHROPIC"))}
        p = subprocess.run([sys.executable, str(HERE / "run.py"), "--corpus", "sem", "--arm", arm, "--runs-dir", str(self.d / "runs"), "--cap", str(cap), "--questions", asked,
                            "--jobs", str(jobs), "--url", stub.url, "--claude", str(self.d / "claude"), "--config", str(grade.CARD / "results" / config)], capture_output=True, text=True,
                           env={**clean, "HOME": str(self.d), "FAKE_PLAN": str(plan), **(env or {})}, timeout=60)
        log = pathlib.Path(str(plan) + ".log")
        return p.returncode, p.stdout + p.stderr, [json.loads(x) for x in log.read_text().splitlines()] if log.exists() else []

    def ledger(self):
        return [(x["run"], x["status"], x["cost_usd"]) for x in map(json.loads, (self.d / "runs/ledger.jsonl").read_text().splitlines())]

    def test_finished_runs_are_not_repeated(self):
        rc, _, asked = self.start({"*": [INIT, DONE]}, asked="I02")
        self.assertEqual((rc, len(asked)), (0, 1))
        rc, _, asked = self.start({"*": [INIT, DONE]})
        self.assertEqual((rc, [a["q"] for a in asked]), (0, [self.texts["I02"], self.texts["I03"]]))
        self.assertEqual(self.ledger(), [("sem-t0/I02-p1", "answered", 0.5), ("sem-t0/I03-p1", "answered", 0.5)])
        argv = asked[0]["argv"]
        self.assertNotIn("--bare", argv)
        self.assertEqual((argv[argv.index("--model") + 1], argv[argv.index("--effort") + 1]), ("claude-opus-5-5", "medium"))
        self.assertEqual([k for k in asked[0]["env"] if k != "CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC"], [])

    def test_refuses_any_login_but_the_plan(self):
        for k in run.KEYS + ("ANTHROPIC_BASE_URL",):
            rc, out, asked = self.start({"*": [INIT, DONE]}, env={k: "x"})
            self.assertEqual((rc, asked), (2, []), k)
            self.assertIn(k + " is set", out)
        self.assertEqual(self.start({"*": [INIT, DONE]}, auth="api_key")[0], 2)
        (self.d / ".claude").mkdir()
        (self.d / ".claude/settings.json").write_text('{"apiKeyHelper": "x"}')
        rc, out, asked = self.start({"*": [INIT, DONE]})
        self.assertEqual((rc, asked), (2, []))
        self.assertIn("apiKeyHelper", out)

    def test_refuses_another_stack(self):
        tier1 = "rel-v1-beta17-tier1/rel-tier1.json"
        for status, arm, config in ((stack(), "t1", "rel-v1/rel.json"), (stack(), "t0", tier1), (stack(), "t0", "none.json"), (stack("building"), "t0", "rel-v1/rel.json"),
                                    (stack(pins={"github-com-c360studio-semsource": "0"}), "t0", "rel-v1/rel.json"), (dict(stack(), phase="seeding"), "t0", "rel-v1/rel.json"),
                                    (dict(stack(), doc_links={"state": "pending"}), "t0", "rel-v1/rel.json")):
            rc, _, asked = self.start({"*": [INIT, DONE]}, script={"status": status}, arm=arm, config=config)
            self.assertEqual((rc, asked), (2, []), (status, arm, config))
        self.assertEqual(self.start({"*": [INIT, DONE]}, arm="t1", config=tier1)[0], 0)

    def test_the_saved_statuses_do_not_tell_the_tier(self):
        saved = grade.CARD / "results/tier0-vs-tier1-beta19/evidence"
        for leg in ("rel-t0-set2006", "rel-t1-set2006"):
            self.assertEqual(json.loads((saved / leg / "status-final.json").read_text())["embedding"]["state"], "ready")
        for name, tier in (("osh-rel/osh-rel-tier0.json", "t0"), ("osh-rel/osh-rel-tier1.json", "t1"), ("rel-v1/rel.json", "t0"), ("rel-v1-beta17-tier1/rel-tier1.json", "t1")):
            self.assertEqual(run.tier_of(grade.CARD / "results" / name), tier)

    def test_a_limit_stops_every_session(self):
        # The second session is running and the third is queued when the first meets the limit.
        slow = [INIT, TALK, {"sleep": 50}, DONE]
        limit = {"type": "rate_limit_event", "rate_limit_info": {"status": "rejected"}}
        t0 = time.time()
        rc, out, asked = self.start({"I02": [INIT, TALK, {"sleep": 2}, limit, {"sleep": 50}], "*": slow}, asked="I02,I03,I04", jobs=2)
        self.assertEqual((rc, len(asked)), (3, 2), out)
        self.assertLess(time.time() - t0, 30)
        self.assertEqual(sorted(self.ledger()), [("sem-t0/I02-p1", "unfinished", 2.5), ("sem-t0/I03-p1", "unfinished", 2.5)], "a killed session counts at its own cap")
        rc, _, asked = self.start({"*": [INIT, DONE]}, asked="I02,I03,I04")
        self.assertEqual((rc, len(asked)), (0, 5), "the rest are asked on a restart")

    def test_what_is_a_limit(self):
        for e in ({"type": "system", "subtype": "api_retry", "error": "rate_limit", "error_status": 429},
                  {"type": "rate_limit_event", "rate_limit_info": {"status": "rejected"}},
                  {"type": "rate_limit_event", "rate_limit_info": {"status": "allowed", "isUsingOverage": True}},
                  {"type": "assistant", "error": "billing_error"},
                  {"type": "result", "subtype": "success", "is_error": True, "api_error_status": 429, "result": "x"},
                  {"type": "result", "subtype": "success", "is_error": True, "result": "You've hit your session limit"}):
            self.assertTrue(run.is_limit(e), e)
        for e in (DONE, INIT, {"type": "rate_limit_event", "rate_limit_info": {"status": "allowed_warning"}},
                  {"type": "result", "subtype": "success", "is_error": False, "result": "the rate limit is reached in code"},
                  {"type": "result", "subtype": "success", "is_error": True, "api_error_status": 400, "result": "API Error: 400 stub"}):
            self.assertFalse(run.is_limit(e), e)

    def test_another_error_is_asked_again_and_stops_nothing(self):
        failed = {"type": "result", "subtype": "success", "is_error": True, "api_error_status": 500, "result": "API Error", "total_cost_usd": 0.1}
        rc, _, asked = self.start({"I02": [INIT, failed], "*": [INIT, DONE]})
        self.assertEqual((rc, len(asked), self.ledger()), (1, 2, [("sem-t0/I02-p1", "unfinished", 0.1), ("sem-t0/I03-p1", "answered", 0.5)]))
        self.assertFalse((self.d / "runs/sem-t0/I02-p1.json").exists())

    def test_a_wrong_setup_is_void(self):
        for init in (dict(INIT, tools=TOOLS + ["Bash"]), dict(INIT, tools=TOOLS + ["mcp__semsource__add_source"]), dict(INIT, tools=TOOLS[1:]), dict(INIT, model="other"),
                     dict(INIT, mcp_servers=[{"name": "semsource", "status": "failed"}])):
            self.assertIsNotNone(run.setup_problem(init, set(TOOLS)))
        self.assertIsNone(run.setup_problem(INIT, set(TOOLS)))
        rc, out, asked = self.start({"*": [dict(INIT, tools=TOOLS + ["Bash"]), {"sleep": 50}, DONE]})
        self.assertEqual((rc, len(asked), self.ledger()), (3, 1, [("sem-t0/I02-p1", "void", 0.0)]), out)
        rc, _, _ = self.start({"*": [INIT, dict(DONE, modelUsage={"other": {}})]})
        self.assertEqual((rc, (self.d / "runs/sem-t0/I02-p1.json").exists()), (3, False), "a fallback model's answer is not kept")

    def test_the_cap(self):
        rc, _, asked = self.start({"*": [INIT, dict(DONE, total_cost_usd=2.4)]}, asked="I02,I03,I04", cap=6)
        self.assertEqual((rc, len(asked)), (3, 2), "after 4.8 a third could reach 7.3")
        rc, _, asked = self.start({"*": [INIT, DONE]}, asked="I02,I03,I04", cap=6)
        self.assertEqual((rc, len(asked)), (3, 2), "a restart counts what was spent before")
        rc, _, _ = self.start({"I05": [INIT, {"sleep": 2}, DONE], "*": [INIT, DONE]}, asked="I04,I05", cap=7.5, jobs=2)
        self.assertEqual((rc, len(list((self.d / "runs/sem-t0").glob("*.json")))), (3, 3), "a session already running is left to finish")

    def test_an_agent_that_gives_no_answer_is_a_result(self):
        rc, _, _ = self.start({"*": [INIT, {"type": "result", "subtype": "error_max_budget_usd", "is_error": True, "total_cost_usd": 2.5}]}, asked="I02")
        got = json.loads((self.d / "runs/sem-t0/I02-p1.json").read_text())
        self.assertEqual((rc, got["status"], got["answer"]), (0, "no answer", None))

    def test_incomplete_evidence_is_asked_again(self):
        connection = {"type": "result", "subtype": "success", "is_error": True, "result": "API Error: Connection error.", "total_cost_usd": 0.1}
        for events in ([DONE], [INIT, connection]):
            shutil.rmtree(self.d / "runs", ignore_errors=True)
            rc, out, _ = self.start({"*": events}, asked="I02")
            self.assertEqual((rc, self.ledger()[0][1], (self.d / "runs/sem-t0/I02-p1.json").exists()), (1, "unfinished", False), out)
        shutil.rmtree(self.d / "runs")
        rc, _, _ = self.start({"*": [INIT, dict(DONE, structured_output=None)]}, asked="I02")
        self.assertEqual((rc, self.ledger()[0][1]), (0, "no answer"), "an agent that stops without answering")

    def test_calls_and_bytes(self):
        use = lambda i, name: {"type": "assistant", "message": {"content": [{"type": "tool_use", "id": i, "name": name}]}}  # noqa: E731
        res = lambda i, c: {"type": "user", "message": {"content": [{"type": "tool_result", "tool_use_id": i, "content": c}]}}  # noqa: E731
        got = run.measure([use("1", "mcp__semsource__code_search"), res("1", [{"type": "text", "text": "é1"}]), use("2", "mcp__semsource__code_search"),
                           res("2", "<persisted-output>"), use("3", "StructuredOutput"), res("3", "ok"), {"type": "user", "message": {"content": "text"}}])
        self.assertEqual(got, {"calls": 2, "tools": {"code_search": 2}, "bytes": 21, "cut": 1})

    @unittest.skipUnless(shutil.which("claude"), "Claude Code is not installed")
    def test_the_real_program_against_the_stub(self):
        answer = {"complete": False, "items": [{"kind": "commit", "repository": "r", "commit": "c", "why": "w"}]}
        script = {"status": stack(), "tools": run.SEMSOURCE + run.WRITES, "answer": "BEGIN" + "ab 12 " * 20000 + "END",
                  "turns": [{"tool": "mcp__semsource__code_search", "input": {"query": "x"}}, {"tool": "StructuredOutput", "input": answer}]}
        stub = Stub(self.d, script)
        self.addCleanup(stub.close)
        argv = [sys.executable, str(HERE / "run.py"), "--corpus", "sem", "--arm", "t0", "--runs-dir", str(self.d / "runs"), "--cap", "15", "--questions", "I05", "--url", stub.url, "--stub", stub.url,
                "--config", str(grade.CARD / "results/rel-v1/rel.json")]
        p = subprocess.run(argv, capture_output=True, text=True, timeout=60)
        self.assertEqual(p.returncode, 0, p.stdout + p.stderr)
        got = json.loads((self.d / "runs/sem-t0/I05-p1.json").read_text())
        self.assertEqual((got["answer"], got["calls"], got["bytes"], got["cut"], got["stub"]), (answer, 1, 120008, 0, True))
        first, last = [json.loads(x) for x in stub.log.read_text().splitlines()]
        self.assertEqual({t["name"] for t in first["tools"]}, set(TOOLS))
        self.assertEqual((first["model"], first["output_config"]["effort"]), ("claude-opus-5-5", "medium"))
        sent = json.dumps(first)
        for leak in ("CLAUDE.md", "AGENTS.md", str(HERE.parent)):
            self.assertNotIn(leak, sent)
        told = [b["content"] for m in last["messages"] if isinstance(m["content"], list) for b in m["content"] if b.get("type") == "tool_result"]
        self.assertTrue(json.dumps(told[0]).count("ab 12 ") == 20000 and "END" in json.dumps(told[0]), "the whole answer reached the agent")


if __name__ == "__main__":
    unittest.main()
