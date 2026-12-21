#!/usr/bin/env python3
"""Grade the agent runs of run.py (#818).

    grade.py <runs-dir> --corpora <dir> [--json]

<dir> holds the corpora agent/corpus.sh built, as sem/ and osh/. Each item of an
agent's list becomes the evidence records inventory-grade.jq already reads, and that
grader, unchanged, says which key entries the item earns. An item that earns none is
written to <runs-dir>/outside.json, once over all runs and without its arm, for a
person to judge; the verdicts go into <runs-dir>/verdicts.json:

    {"<key>": {"verdict": "true|false|unclear", "evidence": "..."}}

A wrong claim is an item judged false, or a list called complete that misses a key
entry. Python 3, jq and git; no stack, no network.
"""
import argparse, concurrent.futures, functools, json, pathlib, re, statistics, subprocess

HERE = pathlib.Path(__file__).resolve().parent
CARD = HERE.parent
# The v1 marks (ROADMAP, "The v1 Gate"; the OSH relationship mark is #818's), and the
# scores one more answer could move across a mark: fixed before any run.
MARKS = {("sem", "inventory"): 60, ("osh", "inventory"): 11, ("sem", "relationship"): 5, ("osh", "relationship"): 5}
REPEAT = {("sem", "inventory"): range(51, 69), ("osh", "inventory"): range(0, 14),
          ("sem", "relationship"): range(4, 6), ("osh", "relationship"): range(4, 6)}
ARMS = ("base", "t0", "t1")


def questions():
    """Every scored question: id, corpus, set, text, key, and the run that answers it."""
    out = []
    for corpus, band, name in (("sem", "inventory", "inventory-rel.json"), ("osh", "inventory", "inventory-osh.json"),
                               ("osh", "relationship", "relationship-osh.json")):
        for q in json.loads((CARD / name).read_text())["questions"]:
            key = json.loads((CARD / q["key"]).read_text())
            out.append({"id": q["id"], "corpus": corpus, "set": band, "question": q["question"], "run": q["id"],
                        "entries": key["entries"], "pins": key["pins"], "any": False})
    rel = json.loads((HERE / "relationship-rel.json").read_text())
    for q in rel["questions"]:
        out.append({"id": q["id"], "corpus": "sem", "set": "relationship", "question": q.get("question"), "run": q.get("same_run_as", q["id"]),
                    "entries": q["entries"], "pins": rel["pins"], "any": q.get("any", False)})
    return out


def repository(name, pins):
    slug = re.sub(r"[^a-z0-9]+", "-", re.sub(r"^\w+://", "", name.lower())).strip("-")
    slug = re.sub(r"-git$", "", slug)
    hits = [r for r in pins if r == slug or r.endswith("-" + slug)]
    return hits[0] if len(hits) == 1 else slug


@functools.lru_cache(None)
def lines_of(path):
    return tuple(path.read_text(errors="replace").splitlines())


def plain(s):
    return re.sub(r"\s+", " ", re.sub(r"[`*#]", "", s)).strip().lower()


@functools.lru_cache(None)
def headings(path):
    """(line, full heading path) of each Markdown heading, joined as SemSource names a passage."""
    out, stack, fence = [], [], None
    for n, text in enumerate(lines_of(path), 1):
        mark = re.match(r"\s*(```+|~~~+)", text)
        if mark:
            fence = None if fence and mark[1].startswith(fence) else fence or mark[1]
            continue
        h = re.match(r"(#{1,6})\s+(.*?)\s*#*$", text)
        if h and not fence:
            stack = [x for x in stack if x[0] < len(h[1])] + [(len(h[1]), h[2])]
            out.append((n, " § ".join(x[1] for x in stack)))
    return tuple(out)


def section_names(path, section, line):
    """The heading paths an item names: by its heading, or by the section its line is in."""
    heads = headings(path)
    if section:
        want = [plain(x) for x in re.split(r"\s*(?:§|>|›)\s*", section) if plain(x)]
        hits = [full for _, full in heads if want and plain(full.split(" § ")[-1]) == want[-1]
                and all(w in [plain(x) for x in full.split(" § ")] for w in want[:-1])]
        return [section] + (hits if len(hits) == 1 else [])
    inside = [full for n, full in heads if line and n <= line]
    return inside[-1:]


def within(repo, path):
    """The file path names inside repo, after every symlink and "..", or None: no read leaves
    the pinned repository."""
    if not path:
        return None
    top, f = repo.resolve(), (repo / path).resolve()
    return f if f.is_relative_to(top) and f.is_file() else None


def resolve(item, root, pins):
    """The item with its repository, path and commit as the corpus spells them, and what the corpus lacks."""
    it = {k: v for k, v in item.items() if v not in (None, "")}
    it["repository"] = repository(it.get("repository", ""), pins)
    repo, lacks = root / it["repository"], None
    if it["repository"] not in pins:
        return it, "repository"
    if it["kind"] == "commit":
        sha = re.sub(r"[^0-9a-f]", "", it.get("commit", "").lower().split("@")[-1])
        p = subprocess.run(["git", "-C", str(repo), "rev-parse", "--verify", "-q", sha + "^{commit}"], capture_output=True, text=True) if len(sha) >= 7 else None
        if not p or p.returncode:
            return it, "commit"
        it["commit"] = p.stdout.strip()
        return it, None
    path = it.get("path", "").lstrip("/")
    for prefix in ("corpus/", it["repository"] + "/"):
        path = path[len(prefix):] if path.startswith(prefix) else path
    if path and not within(repo, path):
        tail = [f for f in tracked(repo) if f.endswith("/" + path)]
        path = tail[0] if len(tail) == 1 else path
    it["path"] = path
    f = within(repo, path)
    if not f:
        return it, "file"
    text = "\n".join(lines_of(f))
    if it["kind"] == "code" and it.get("symbol"):
        it["symbol"] = symbol(it["symbol"])
        lacks = None if re.search(r"(?<!\w)" + re.escape(it["symbol"]) + r"(?!\w)", text) else "symbol"
    if it["kind"] == "config" and it.get("version", "") not in text:
        lacks = "version"
    if it.get("line", 0) > len(lines_of(f)):
        lacks = "line"
    return it, lacks


@functools.lru_cache(None)
def tracked(repo):
    return tuple(subprocess.run(["git", "-C", str(repo), "ls-files"], capture_output=True, text=True).stdout.splitlines())


def symbol(s):
    """The symbol's own name: "(*Engine).fuseSeeds(ctx)" and "Engine#fuseSeeds" are fuseSeeds."""
    s = re.sub(r"^\s*(func|class|interface|type|const|var|function|def)\s+", "", s)
    s = re.sub(r"^\([^)]*\)\s*\.?\s*", "", s)
    m = re.match(r"[\w$]+(?:(?:\.|#|::|/)[\w$]+)*", s)
    return re.split(r"\.|#|::|/", m[0])[-1] if m else s.strip()


def records(it, root):
    """The item as one grep/gopls output and one SemSource answer, the two forms the grader reads."""
    repo, path, line = it["repository"], it.get("path"), it.get("line")
    if it["kind"] == "commit":
        return f'{repo}@{it["commit"]} \n', {}
    if it["kind"] == "config":
        return f"{repo}/{path}:{line}:\n" if line else "", {"matches": [{"type": "dependency", "repository": repo, "properties": {
            "source.config.dependency-name": it.get("name"), "source.config.dependency-version": it.get("version"), "source.config.file-path": "/" + path}}]}
    names = [it.get("symbol")] if it["kind"] == "code" else section_names(root / repo / path, it.get("section"), line)
    return f"{repo}/{path}:{line}:\n" if line else "", {"nodes": [{"repository": repo, "path": path, "name": n} for n in names if n]}


def earned(item, q, root):
    """(resolved item, what the corpus lacks, ids of the key entries it earns)."""
    it, lacks = resolve(item, root, q["pins"])
    if lacks in ("repository", "file", "commit"):
        return it, lacks, []
    grep, mcp = records(it, root)
    # An item of one kind never earns an entry of another: a doc line is no code evidence.
    entries = [e for e in q["entries"] if e["kind"] == it["kind"] and (e["kind"] != "config" or e["version"] == it.get("version"))]
    steps = [{"way": "grep-gopls", "output": grep, "bytes": 0}, {"way": "semsource", "output": json.dumps(mcp), "bytes": 0}]
    p = subprocess.run(["jq", "-n", "--argjson", "steps", json.dumps(steps), "--argjson", "key", json.dumps([{"entries": entries}]),
                        "-f", str(CARD / "inventory-grade.jq")], capture_output=True, text=True, check=True)
    return it, lacks, sorted({e["id"] for w in json.loads(p.stdout)["ways"] for e in w["entries"] if e["found"]})


def item_key(run, it):
    parts = [run, it["kind"], it["repository"], it.get("path") or it.get("commit", ""), it.get("symbol") or it.get("section") or it.get("name") or "", it.get("version", "")]
    if not (it.get("symbol") or it.get("section") or it.get("name") or it.get("commit")):
        parts.append(str(it.get("line", "")))
    return "|".join(parts)


def grade(run, qs, root, verdicts):
    """One run's grade against each question it answers, and its items outside every key."""
    answer = run.get("answer") or {"complete": False, "items": []}
    got = {q["id"]: [earned(i, q, root) for i in answer["items"]] for q in qs}
    outside = {}
    for n, item in enumerate(answer["items"]):
        if not any(rows[n][2] for rows in got.values()):
            it, lacks, _ = next(iter(got.values()))[n]
            outside[item_key(run["id"], it)] = {"question": qs[0]["question"], "item": {k: v for k, v in it.items() if k != "why"}, "why": item.get("why"), "not_in_corpus": lacks}
    out = []
    for q in qs:
        ids = [e["id"] for e in q["entries"]]
        found = sorted({i for _, _, e in got[q["id"]] for i in e}, key=ids.index)
        whole = bool(found) if q["any"] else len(found) == len(ids)
        false = [k for k in outside if verdicts.get(k, {}).get("verdict") == "false"]
        out.append({"id": q["id"], "run": run["id"], "corpus": q["corpus"], "set": q["set"], "arm": run["arm"], "pass": run["pass"], "status": run["status"],
                    "found": found, "missed": [] if whole else [i for i in ids if i not in found], "of": len(ids), "whole": whole,
                    "false_complete": bool(answer["complete"]) and not whole, "false_items": false,
                    "unjudged": sum(k not in verdicts for k in outside), "bytes": run["bytes"], "calls": run["calls"], "cost_usd": run["cost_usd"]})
    return out, outside


def decide(corpus, band, scores, wrong):
    """What the set needs next by the repeat rule: repeat or stop. The owner kept repeats for the
    version they would call v1 (2026-12-20), so on beta.19 this only says which scores are close."""
    met = [s >= MARKS[corpus, band] for s in scores]
    if wrong:
        return "stop: a wrong claim has already failed the mark"
    if len(scores) == 1:
        return "repeat: one more answer could flip the mark" if scores[0] in REPEAT[corpus, band] else "stop: not near the mark"
    if len(scores) == 2 and met[0] != met[1]:
        return "repeat: the two passes disagree"
    return "stop: the passes agree" if len(scores) == 2 else "stop: the third pass decides"


def flips(band, rows, mark):
    """Score alone: could one question's answer move the set across its mark? Wrong claims aside."""
    score = sum(len(g["found"]) if band == "inventory" else g["whole"] for g in rows)
    if score >= mark:
        return any(score - (len(g["found"]) if band == "inventory" else g["whole"]) < mark for g in rows)
    return any(score + ((g["of"] - len(g["found"])) if band == "inventory" else (not g["whole"])) >= mark for g in rows)


def sessions(grades):
    """Per corpus, arm and pass: each session counted once, though one session can answer two questions (I01 and R03)."""
    out = {}
    for g in grades:
        row = out.setdefault((g["corpus"], g["arm"], g["pass"]), {"corpus": g["corpus"], "arm": g["arm"], "pass": g["pass"], "runs": {}})
        row["runs"][g["run"]] = (g["bytes"], g["calls"], g["cost_usd"])
    return [{**{k: v for k, v in r.items() if k != "runs"}, "sessions": len(r["runs"]), "bytes": sum(b for b, _, _ in r["runs"].values()),
             "calls": sum(c for _, c, _ in r["runs"].values()), "cost_usd": round(sum(u for _, _, u in r["runs"].values()), 4)} for r in out.values()]


def total(grades, qs):
    """Per corpus, set, arm and pass: the score, wrong claims and cost; then each mark."""
    sets, marks = [], []
    for (corpus, band), mark in MARKS.items():
        need = {q["id"] for q in qs if q["corpus"] == corpus and q["set"] == band}
        for arm in ARMS:
            mine = [g for g in grades if (g["corpus"], g["set"], g["arm"]) == (corpus, band, arm)]
            scored = []
            for n in sorted({g["pass"] for g in mine}):
                rows = [g for g in mine if g["pass"] == n]
                row = {"corpus": corpus, "set": band, "arm": arm, "pass": n, "whole_set": {g["id"] for g in rows} == need,
                       "score": sum(len(g["found"]) if band == "inventory" else g["whole"] for g in rows),
                       "of": sum(g["of"] for g in rows) if band == "inventory" else len(rows),
                       "false_complete": sum(g["false_complete"] for g in rows), "false_items": sum(len(g["false_items"]) for g in rows),
                       "unjudged": sum(g["unjudged"] for g in rows), "bytes": sum(g["bytes"] for g in rows), "calls": sum(g["calls"] for g in rows)}
                sets.append(row)
                row["one_answer_flips_score"] = flips(band, rows, mark) if row["whole_set"] else None
                scored += [row] if row["whole_set"] else []
            if scored and arm != "base":
                wrong = sum(r["false_complete"] + r["false_items"] for r in scored)
                scores = [r["score"] for r in scored]
                met = statistics.median_low([s >= mark for s in scores])
                marks.append({"corpus": corpus, "set": band, "arm": arm, "mark": mark, "scores": scores, "score_met": bool(met), "wrong_claims": wrong,
                              "unjudged": sum(r["unjudged"] for r in scored), "next": decide(corpus, band, scores, wrong)})
    return sets, marks


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("runs", type=pathlib.Path)
    ap.add_argument("--corpora", type=pathlib.Path, required=True)
    ap.add_argument("--json", action="store_true")
    a = ap.parse_args()
    qs = questions()
    vf = a.runs / "verdicts.json"
    verdicts = json.loads(vf.read_text()) if vf.exists() else {}
    runs = [json.loads(p.read_text()) for p in sorted(a.runs.glob("*/*.json"))]
    with concurrent.futures.ThreadPoolExecutor(4) as pool:
        done = list(pool.map(lambda r: grade(r, [q for q in qs if q["run"] == r["id"]], a.corpora.resolve() / r["corpus"], verdicts), runs))
    grades = [g for d, _ in done for g in d]
    outside = {k: v for _, o in done for k, v in o.items()}
    (a.runs / "outside.json").write_text(json.dumps(dict(sorted(outside.items())), indent=1, ensure_ascii=False) + "\n")
    sets, marks = total(grades, qs)
    if a.json:
        print(json.dumps({"questions": grades, "sets": sets, "marks": marks, "sessions": sessions(grades)}, indent=1))
        return
    for g in grades:
        print(f'{g["id"]:5} {g["arm"]:4} pass {g["pass"]}: {len(g["found"])}/{g["of"]}{" whole" if g["whole"] else ""}, {g["calls"]} calls, {g["bytes"]} bytes'
              + (", WRONG: called complete" if g["false_complete"] else "") + (f', WRONG: {len(g["false_items"])} false' if g["false_items"] else "")
              + (f', {g["unjudged"]} to judge' if g["unjudged"] else "") + (f'; missed {" ".join(g["missed"])}' if g["missed"] else ""))
    for m in marks:
        close = [r["one_answer_flips_score"] for r in sets if (r["corpus"], r["set"], r["arm"]) == (m["corpus"], m["set"], m["arm"]) and r["whole_set"]]
        print(f'{m["corpus"]} {m["set"]} {m["arm"]}: {m["scores"]} against {m["mark"]}, {m["wrong_claims"]} wrong, {m["unjudged"]} to judge; '
              f'score alone: {"one answer could flip it" if close[-1] else "no one answer flips it"}; repeat rule, not applied on beta.19: {m["next"]}')
    for t in sessions(grades):
        print(f'{t["corpus"]} {t["arm"]} pass {t["pass"]}: {t["sessions"]} sessions, {t["bytes"]} bytes, {t["calls"]} calls, ${t["cost_usd"]}, each session once')


if __name__ == "__main__":
    main()
