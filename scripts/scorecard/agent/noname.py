#!/usr/bin/env python3
"""The questions with no name to search for (#936), over the unchanged #818 harness.

    noname.py check   --corpora <dir> [--leads]            the key against the pinned files and the grader
    noname.py run     <run.py's arguments>                one invocation of run.py on this set
    noname.py all     --runs-dir <dir> --cap 82 --config <stack config> --claude <binary>
                                                          the 72 sessions, in the plan's order; run again to resume
    noname.py grade   <runs-dir> --corpora <dir>          grade.py on this set
    noname.py judge   <runs-dir> --corpora <dir>          judge.py on this set, with each question's scope
    noname.py verdict <runs-dir> --corpora <dir>          the issue's marks, once every item is judged

run.py, grade.py, judge.py and inventory-grade.jq are used as they are: this file only puts
noname.json in place of the question sets they read. The rules it applies are in
results/noname-936/PLAN.md. Python 3, jq, git; no model of its own.
"""
import argparse, contextlib, decimal, io, json, pathlib, re, shutil, statistics, subprocess, sys

import grade, judge, run

HERE = pathlib.Path(__file__).resolve().parent
SET = json.loads((HERE / "noname.json").read_text())
IDS = [q["id"] for q in SET["questions"]]
A, B, PASSES = "t0", "base", (1, 2, 3)
BLOCKS = (IDS[:6], IDS[6:])
FLOOR_KB = 11 * 1024 * 1024
TOOLS = re.compile(r"\b(?:" + "|".join(run.SEMSOURCE) + r"|gopls|ripgrep|rg|grep\w*|jq|git (?:log|show|grep|blame)|MCP|shell)\b", re.I)


def questions():
    return [{"id": q["id"], "corpus": "sem", "set": "noname", "question": q["question"], "run": q["id"], "entries": q["entries"],
             "pins": SET["pins"], "any": False} for q in SET["questions"]]


grade.questions = questions


def order():
    """(pass, block, arm) of the 12 invocations. Each pass and block is asked of both arms back
    to back. Which arm goes first alternates by pass and by block: each goes first three times."""
    return [(p, b, arm) for p in PASSES for b in range(len(BLOCKS)) for arm in ((A, B) if (p + b) % 2 else (B, A))]


def settle(runs):
    """Set aside the transcript of each session that failed and will be asked again. Refuse while
    one is not in the ledger (an interruption loses it, #827) or has failed three times."""
    ledger = runs / "ledger.jsonl"
    counted = [json.loads(x)["run"] for x in ledger.read_text().splitlines()] if ledger.exists() else []
    for log in sorted(runs.glob("sem-*/*-p[0-9].jsonl")):
        run_id, before = f"{log.parent.name}/{log.stem}", len(list(log.parent.glob(f"{log.stem}.failed-*.jsonl")))
        if counted.count(run_id) < before + 1:
            sys.exit(f"stopping: {run_id} was interrupted and is not in the ledger; add its line by hand at ${run.PER_RUN} first")
        if log.with_suffix(".json").exists():
            continue
        log.rename(log.with_name(f"{log.stem}.failed-{before + 1}.jsonl"))
        if before + 1 >= 3:
            sys.exit(f"stopping: {run_id} failed three times")


def ask_all(argv):
    ap = argparse.ArgumentParser(prog="noname.py all")
    for name in ("--runs-dir", "--cap", "--config", "--claude"):
        ap.add_argument(name, required=True)
    ap.add_argument("--url", default="http://127.0.0.1:48080")
    a = ap.parse_args(argv)
    settle(pathlib.Path(a.runs_dir))
    for p, b, arm in order():
        if all((pathlib.Path(a.runs_dir) / f"sem-{arm}" / f"{q}-p{p}.json").exists() for q in BLOCKS[b]):
            continue
        if shutil.disk_usage(HERE).free < FLOOR_KB * 1024:
            sys.exit("stopping: under 11 GiB of free disk")
        if arm == B:   # run.py gives a block's sessions the same users as the block before it
            subprocess.run(["docker", "exec", "agent-baseline-go", "bash", "-c", "rm -rf /tmp/2[0-9]*"], check=True)
        print(f"== pass {p}, block {b + 1}, {arm}", flush=True)
        rc = subprocess.run([sys.executable, __file__, "run", "--corpus", "sem", "--arm", arm, "--pass", str(p), "--questions", ",".join(BLOCKS[b]), "--jobs", "2",
                             "--runs-dir", a.runs_dir, "--cap", a.cap, "--config", a.config, "--claude", a.claude, "--url", a.url]).returncode
        if rc:
            sys.exit(rc)


def main_of(module, argv):
    """module.main() under these arguments, and what it printed."""
    out, before = io.StringIO(), sys.argv
    sys.argv = [module.__file__, *argv]
    try:
        with contextlib.redirect_stdout(out):
            module.main()
    finally:
        sys.argv = before
    return out.getvalue()


def merged(outside, runs, root):
    """grade.py's outside items, each with every reason given for it. grade.py keeps the reason, line
    and doubt of the last session that listed an item, so one arm's words would speak for both. Here
    the reasons stand side by side, sorted by their text and with tool names masked. A line that the
    sessions do not agree on is left out, so the corpus is shown where the item's name stands."""
    said = {}
    for r in runs:
        for item in (r.get("answer") or {}).get("items", []):
            it, lacks = grade.resolve(item, root, SET["pins"])
            said.setdefault(grade.item_key(r["id"], it), []).append((TOOLS.sub("[tool]", " ".join((item.get("why") or "").split())), it.get("line"), lacks))
    out = {}
    for key, o in outside.items():
        whys, lines, lacks = (set(x) for x in zip(*said[key]))
        item = {k: v for k, v in o["item"].items() if k != "line"}
        if len(lines) == 1 and None not in lines:
            item["line"] = lines.pop()
        out[key] = {**o, "item": item, "why": " | ".join(sorted(whys)), "not_in_corpus": None if None in lacks else ", ".join(sorted(lacks))}
    return out


RULE = ("Accept accurate, relevant supporting evidence, including also_true and equivalent unlisted evidence. Scope exclusions remove requirements. "
        "Do not penalize an accurate answer to the visible question for a hidden exclusion. Count unrelated or incorrect items as false.\n\n"
        "Judge the cited item, not the prose. Where several reasons are given, separated by |, they are for the same item: it is false only if the item itself is.")


def judge_page(argv):
    a = argparse.ArgumentParser(prog="noname.py judge")
    a.add_argument("runs", type=pathlib.Path)
    a.add_argument("--corpora", type=pathlib.Path, required=True)
    a = a.parse_args(argv)
    found, page = a.runs / "outside.json", a.runs / "to-judge.md"
    runs = [json.loads(p.read_text()) for p in sorted(a.runs.glob("*/*.json"))]
    found.write_text(json.dumps(merged(json.loads(found.read_text()), runs, a.corpora.resolve() / "sem"), indent=1, ensure_ascii=False) + "\n")
    print(main_of(judge, argv), end="")
    text = page.read_text()
    head = [f"# What is false\n\n{RULE}\n\n# What counts, by question\n"]
    for q in SET["questions"]:
        head.append(f"## {q['id']}\n\nAsked: {q['question']}\n\nScope: {q['scope']}\n")
        head += [f"- also true: {e['repo']} {e.get('path') or e['sha']} {e.get('symbol') or e.get('symbols') or e.get('sections') or e.get('name') or ''}: {e['what']}" for e in q["also_true"]]
        head.append("")
    page.write_text("\n".join(head) + "\n# The items\n\n" + text)


def verdict(rows):
    """The issue's marks over the 72 graded sessions. For each measure, arm and question the
    median of the three passes, then the sum over the 12 questions. No rounding before a mark."""
    have = sorted((g["id"], g["arm"], g["pass"]) for g in rows)
    want = sorted((q, arm, p) for q in IDS for arm in (A, B) for p in PASSES)
    unjudged = sum(g["unjudged"] for g in rows)
    if have != want or unjudged:
        return {"verdict": "none: the run is incomplete", "missing": [x for x in want if x not in have], "unjudged": unjudged}
    measures = {"found": lambda g: len(g["found"]), "false": lambda g: len(g["false_items"]), "bytes": lambda g: g["bytes"], "price": lambda g: decimal.Decimal(str(g["cost_usd"]))}
    s = {arm: {m: sum(statistics.median([f(g) for g in rows if (g["id"], g["arm"]) == (q, arm)]) for q in IDS) for m, f in measures.items()} for arm in (A, B)}
    passes = {arm: {m: [sum(f(g) for g in rows if (g["arm"], g["pass"]) == (arm, p)) for p in PASSES] for m, f in measures.items()} for arm in (A, B)}
    a, b = s[A], s[B]
    passed = {"found at least 95%": 100 * a["found"] >= 95 * b["found"], "no more false items": a["false"] <= b["false"],
              "bytes at most 0.7": 10 * a["bytes"] <= 7 * b["bytes"], "price at most 0.7": 10 * a["price"] <= 7 * b["price"]}
    stops = {"price at least B's": a["price"] >= b["price"], "found under 90%": 100 * a["found"] < 90 * b["found"], "over 1.5 times the false items": 2 * a["false"] > 3 * b["false"]}
    return {"verdict": "stop" if any(stops.values()) else "pass" if all(passed.values()) else "between", "pass_marks": passed, "stop_marks": stops,
            "sums_of_medians": s, "pass_totals": passes}


def leads(q, root):
    """The question's words and word pairs that few files hold, a key file among them."""
    words = re.findall(r"[a-z][a-z'-]+", q["question"].lower())
    out = []
    for term in sorted({w for w in words if len(w) > 3} | {f"{x} {y}" for x, y in zip(words, words[1:]) if len(x + y) > 7}):
        files = [f"{repo}/{f}" for repo in SET["pins"] for f in subprocess.run(["git", "-C", str(root / repo), "grep", "-ilwF", "-e", term], capture_output=True, text=True).stdout.splitlines()]
        hits = {f"{e['repo']}/{e['path']}" for e in q["entries"] if "path" in e} & set(files)
        if hits and len(files) <= 10:
            out.append(f"{term!r}: {len(files)} files, {len(hits)} in the key")
    return out


def check(argv):
    """Every entry stands in the pinned files, and the unchanged grader credits it to an agent
    that names it and to one that gives only its line."""
    ap = argparse.ArgumentParser(prog="noname.py check")
    ap.add_argument("--corpora", type=pathlib.Path, required=True)
    ap.add_argument("--leads", action="store_true", help="also list each question's words that few files hold (minutes)")
    a = ap.parse_args(argv)
    root, bad = a.corpora.resolve() / "sem", []
    for repo, pin in SET["pins"].items():
        if subprocess.run(["git", "-C", str(root / repo), "rev-parse", "HEAD"], capture_output=True, text=True).stdout.strip() != pin:
            bad.append(f"{repo} is not at its pin")
    for q in questions():
        es = q["entries"]
        if len({e["repo"] for e in es}) < 2 or len({e["kind"] for e in es}) < 2 or len({e["id"] for e in es}) != len(es):
            bad.append(f"{q['id']}: under two repositories or kinds, or an id twice")
        for e in es:
            base = {"kind": e["kind"], "repository": e["repo"], "why": ""}
            if e["kind"] == "commit":
                items = [{**base, "commit": e["sha"][:12]}]
            elif e["kind"] == "config":
                items = [{**base, "path": e["path"], "name": e["name"], "version": e["version"]}]
            else:
                names = [("symbol", s) for s in e.get("symbols") or [e["symbol"]]] if e["kind"] == "code" else [("section", s) for s in e["sections"]]
                items = [{**base, "path": e["path"], k: n} for k, n in names] + [{**base, "path": e["path"], "line": n} for r in e["lines"] for n in r]
                for k, n in names if e["kind"] == "code" else ():
                    text = "\n".join(t for r in e["lines"] for t in grade.lines_of(root / e["repo"] / e["path"])[r[0] - 1:r[1]])
                    if not re.search(rf"(?<!\w){re.escape(n)}(?!\w)", text):
                        bad.append(f"{q['id']} {e['id']}: {n} is not in its lines")
            for item in items:
                _, lacks, ids = grade.earned(item, q, root)
                if lacks or e["id"] not in ids:
                    bad.append(f"{q['id']} {e['id']}: not earned by {({k: v for k, v in item.items() if k not in base})}{' (' + lacks + ')' if lacks else ''}")
                elif len(ids) > 1:
                    print(f"note: {q['id']} {({k: v for k, v in item.items() if k not in base})} earns {ids}")
        print(f"{q['id']}: {len(es)} entries, {len({e['repo'] for e in es})} repositories, {' '.join(sorted({e['kind'] for e in es}))}" + (f"; leads: {'; '.join(leads(q, root)) or 'none'}" if a.leads else ""), flush=True)
    print("\n".join(bad) or f"{len(IDS)} questions, {sum(len(q['entries']) for q in questions())} entries: all stand")
    sys.exit(bool(bad))


def main():
    cmd, argv = (sys.argv[1] if len(sys.argv) > 1 else ""), sys.argv[2:]
    if cmd == "run":
        sys.argv = [run.__file__, *argv]
        run.main()
    elif cmd == "grade":
        print(main_of(grade, argv), end="")
    elif cmd == "verdict":
        print(json.dumps(verdict(json.loads(main_of(grade, [*argv, "--json"]))["questions"]), indent=1, default=str))
    elif cmd in ("all", "judge", "check"):
        {"all": ask_all, "judge": judge_page, "check": check}[cmd](argv)
    else:
        sys.exit(__doc__)


if __name__ == "__main__":
    main()
