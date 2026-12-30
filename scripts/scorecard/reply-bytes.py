#!/usr/bin/env python3
"""Where an inventory result's reply bytes go, and what each change to the replies would save (#923).

    reply-bytes.py [--sizes sizes.json] <inventory-result.json>...
    reply-bytes.py --agent <agent-run-directory>

Reads committed results only: no stack, no network, nothing written. Every
SemSource reply is split into parts that add up to the bytes it was charged.
Each option rewrites the saved replies, and inventory-grade.jq grades the
rewritten reply against the same key, so a lost entry shows. Grouping is graded
before it is applied, because the grader reads one record per node: it moves
fields and drops none.

An option is a model of a reply shape, not a shape the server returns. `limit`
and page options keep the first rows of the saved reply.

--sizes maps "<repository>/<path>" to a file's bytes at the corpus pins, and
adds the tables that charge files read. --agent applies the options that keep
every row to the replies an agent got to its own queries (#818), ungraded: the
agent might have asked differently. Python 3 and jq.
"""
import argparse, collections, copy, gzip, json, pathlib, re, subprocess, sys

HERE = pathlib.Path(__file__).resolve().parent
PARTS = ["IDs", "bodies", "notes", "names and headings", "paths", "repository", "class", "paging", "other values", "JSON keys and marks"]
TOOLS = ["doc_context", "code_impact", "code_context", "code_search", "graph_search"]


def enc(o):
    return json.dumps(o, ensure_ascii=False, separators=(",", ":"))


def size(o):
    return len((o if isinstance(o, str) else enc(o)).encode()) + 1  # the harness counts the newline


def part_of(path):
    leaf = path[-1]
    if leaf in ("handle", "id"): return "IDs"
    if leaf == "body": return "bodies"
    if leaf == "note": return "notes"
    if leaf in ("name", "fragment", "label"): return "names and headings"
    if leaf == "path": return "paths"
    if leaf in ("repository", "class"): return leaf
    if leaf in ("total", "offset", "next_offset", "complete", "truncated", "total_matches"): return "paging"
    return "other values"


def split(reply):
    """Bytes per part. Quotes, braces, commas and field names are the JSON part."""
    c = collections.Counter()
    def walk(o, path):
        if isinstance(o, dict):
            for k, v in o.items():
                if path == ("dependents",): c["IDs"] += len(k.encode())  # keyed by the seed's handle
                walk(v, path + (k,))
        elif isinstance(o, list):
            for v in o: walk(v, path)
        else:
            c[part_of(path)] += len(enc(o).encode()) - (2 if isinstance(o, str) else 0)
    walk(reply, ())
    c["JSON keys and marks"] = size(reply) - sum(c.values())
    return c


# --- options: each takes (tool, reply) and returns the reply it would be ------
def nodes(r): return r.get("nodes") or []
def blocks(r): return list((r.get("dependents") or {}).values())


def drop_class(t, r):
    for n in nodes(r): n.pop("class", None)
    return r

def note_once(t, r):
    seen = []
    for b in blocks(r):
        if b.get("note"):
            if b["note"] not in seen: seen.append(b["note"])
            b["note"] = seen.index(b["note"])
    if seen: r["notes"] = seen
    return r

def note_short(t, r):
    for b in blocks(r):
        if b.get("note"): b["note"] = "Some uses may be missing; the tool description says which."
    return r

def impact_no_body(t, r):
    if t == "code_impact":
        for n in nodes(r): n.pop("body", None)
    return r

def no_fragment(t, r):
    if t == "doc_context":
        for n in nodes(r): n.pop("fragment", None)
    return r

def short_ids(t, r):
    """Leave out what repository and path beside the ID already say."""
    def short(n):
        h = n.get("handle")
        if not h: return
        tail = h.split(".", 3)[3]
        m = re.fullmatch(r"web\.chunk\..*_23(\d+)", tail)
        n["handle"] = "#" + str(int(m[1])) if m else tail
    for n in nodes(r): short(n)
    for b in blocks(r):
        for e in b.get("entries") or []: short(e)
    if r.get("dependents"):
        keys = {k: k.split(".", 3)[3] for k in r["dependents"]}
        if len(set(keys.values())) == len(keys): r["dependents"] = {keys[k]: v for k, v in r["dependents"].items()}
    return r

def no_dependent_ids(t, r):
    for b in blocks(r):
        for e in b.get("entries") or []: e.pop("handle", None)
    return r

def group(t, r):
    """One heading per repository and file. Rank order across files is kept as n."""
    def by_file(rows, titled):
        out = {}
        for i, e in enumerate(rows, 1):
            e = dict(e); repo, path = e.pop("repository", ""), e.pop("path", "")
            f = out.setdefault(repo, {}).setdefault(path, {"rows": []})
            if titled and " § " in (e.get("name") or ""):
                title, rest = e["name"].split(" § ", 1)
                if f.setdefault("title", title) == title: e["name"] = rest
            f["rows"].append({"n": i, **e} if titled else e)
        return {repo: {p: (f if "title" in f else f["rows"]) for p, f in files.items()} for repo, files in out.items()}
    if r.get("nodes") and t in ("doc_context", "code_search"): r["nodes"] = by_file(r["nodes"], True)
    for b in blocks(r):
        if b.get("entries"): b["entries"] = by_file(b["entries"], False)
    return r

def lines(t, r):
    """The same facts as text lines instead of JSON, the way grep prints."""
    r = group(t, r)
    out = []
    def files(groups):
        for repo, fs in groups.items():
            out.append(repo)
            for path, f in fs.items():
                rows = f["rows"] if isinstance(f, dict) else f
                out.append(" " + path + (" | " + f["title"] if isinstance(f, dict) else ""))
                for e in rows: out.append("  " + " ".join(str(v if not isinstance(v, list) else "-".join(map(str, v)))
                    for k, v in e.items() if v is not False and v != "passage"))
    grouped = isinstance(r.get("nodes"), dict)
    if grouped: files(r.pop("nodes"))
    for k, b in (r.get("dependents") or {}).items():
        e = b.pop("entries", None) or {}
        out.append(k + " " + enc(b)); files(e)
    r.pop("dependents", None)
    return "\n".join(out + [enc(r)])

def doc_limit(k):
    def f(t, r):
        if t == "doc_context": r["nodes"] = nodes(r)[:k]
        return r
    return f

def page(k):
    def f(t, r):
        for b in blocks(r):
            es = b.get("entries") or []
            if len(es) > k: b["entries"] = es[:k]; b["next_offset"] = b.get("offset", 0) + k
        return r
    return f

def no_tests(t, r):
    for b in blocks(r):
        es = b.get("entries") or []
        kept = [e for e in es if not e.get("test")]
        if len(kept) < len(es): b["entries"] = kept; b["tests_left_out"] = len(es) - len(kept)
    return r

SMALL = [drop_class, note_once, impact_no_body, no_fragment]
# (label, rewrites that are graded, final layout that is not)
OPTIONS = [
    ("1 leave out `class`", [drop_class], None),
    ("2 say each coverage note once per reply", [note_once], None),
    ("2b one-sentence note", [note_short], None),
    ("3 `code_impact` leaves out the symbol's body", [impact_no_body], None),
    ("4 `doc_context` leaves out `fragment`", [no_fragment], None),
    ("5 short IDs", [short_ids], None),
    ("5b no ID on a `code_impact` dependent", [no_dependent_ids], None),
    ("6 group rows by repository and file", [], group),
    ("7 `doc_context` returns 20, not 40", [doc_limit(20)], None),
    ("7b `doc_context` returns 10", [doc_limit(10)], None),
    ("8 `code_impact` pages of 10, not 25", [page(10)], None),
    ("9 `code_impact` counts tests, does not list them", [no_tests], None),
    ("A = 1 + 2 + 3 + 4", SMALL, None),
    ("B = A + 5", SMALL + [short_ids], None),
    ("C = B + 6", SMALL + [short_ids], group),
    ("D = C as text lines, not JSON", SMALL + [short_ids], lines),
    ("E = C + 7", SMALL + [short_ids, doc_limit(20)], group),
    ("F = D + 7 + 8 + 9", SMALL + [short_ids, doc_limit(20), no_tests, page(10)], lines),
]


def grade(steps, key):
    p = subprocess.run(["jq", "-n", "--slurpfile", "s", "/dev/stdin", "--slurpfile", "key", str(HERE / key),
                        "$s[0] as $steps | " + (HERE / "inventory-grade.jq").read_text()],
                       input=json.dumps(steps), capture_output=True, text=True)
    if p.returncode: sys.exit(p.stderr)
    return {w["way"]: w for w in json.loads(p.stdout)["ways"]}


def table(head, rows):
    print("| " + " | ".join(head) + " |\n|" + " --- |" + " ---: |" * (len(head) - 1))
    for r in rows: print("| " + " | ".join(f"{c:,}" if isinstance(c, int) else c for c in r) + " |")
    print()


def files_named(step, sizes):
    """Files a step's output names. A relation in another repository carries no
    repository (its reference has none), so it is looked up by its path."""
    if step["way"] == "grep-gopls":
        return {m[0] + "/" + m[1] for m in re.findall(r"^(github-com-[a-z0-9-]+)/([^:\n]+):\d+", step["output"], re.M)}
    out, r = set(), json.loads(step["output"])
    for n in nodes(r):
        rows = [n] + [x for v in (n.get("relations") or {}).values() for x in v if isinstance(x, dict)]
        for x in rows:
            if not x.get("path"): continue
            here = n["repository"] + "/" + x["path"]
            out |= {here} if here in sizes else {f for f in sizes if f.split("/", 1)[1] == x["path"]}
    for b in blocks(r): out |= {e["repository"] + "/" + e["path"] for e in b.get("entries") or []}
    return out


def report(path, sizes):
    qs = json.loads(pathlib.Path(path).read_text())["questions"]
    print(f"## {pathlib.Path(path).stem}\n")
    mine = [(q["id"], s["command"].split()[0], json.loads(s["output"]), s["bytes"]) for q in qs for s in q["steps"] if s["way"] == "semsource"]
    for i, t, r, b in mine:
        if size(r) != b: sys.exit(f"{path} {i} {t}: {size(r)} bytes re-encoded, {b} charged")
    base = {q["id"]: sum(s["bytes"] for s in q["steps"] if s["way"] == "grep-gopls") for q in qs}
    base_all, mine_all = sum(base.values()), sum(b for *_, b in mine)
    tools = [t for t in TOOLS if any(m[1] == t for m in mine)]

    print("### Bytes per question and tool\n")
    rows = []
    for q in list(base) + [None]:
        sel = [m for m in mine if q in (None, m[0])]
        g = base_all if q is None else base[q]
        s = sum(m[3] for m in sel)
        rows.append([q or "**All**"] + [sum(m[3] for m in sel if m[1] == t) for t in tools] + [s, g, f"{s / g:.1f}"])
    table(["Question"] + [f"`{t}`" for t in tools] + ["SemSource", "Baseline", "Ratio"], rows)

    for title, keys, pick in (("### What the bytes are, per tool", tools, 1), ("### What the bytes are, per question", list(base), 0)):
        print(title + "\n")
        rows = []
        for k in keys + [None]:
            c = collections.Counter()
            for m in mine:
                if k in (None, m[pick]): c.update(split(m[2]))
            rows.append([(f"`{k}`" if pick else k) if k else "**All**"] + [c[p] for p in PARTS] + [sum(c.values())])
        table(["Tool" if pick else "Question"] + PARTS + ["Total"], rows)
    print("### What the bytes are, per question and tool\n")
    rows = []
    for q in base:
        for t in tools:
            c = collections.Counter()
            for m in mine:
                if (m[0], m[1]) == (q, t): c.update(split(m[2]))
            if c: rows.append([f"{q} `{t}`"] + [c[p] for p in PARTS] + [sum(c.values())])
    table(["Reply"] + PARTS + ["Total"], rows)

    print("### Options\n")
    before = {q["id"]: grade(q["steps"], q["key"])["semsource"] for q in qs}
    found_all = sum(w["found"] for w in before.values())
    rows = [["as measured", mine_all, 0, f"{mine_all / base_all:.2f}", str(found_all), "–", "–"]]
    for label, rewrites, layout in OPTIONS:
        total, found, lost, wrong = 0, 0, [], 0
        for q in qs:
            steps = []
            for s in q["steps"]:
                if s["way"] != "semsource": continue
                t, r = s["command"].split()[0], json.loads(s["output"])
                # IDs are shortened after grading: the grader joins a list to its symbol by ID.
                for f in rewrites:
                    if f is not short_ids: r = f(t, r)
                steps.append({**s, "output": enc(r)})
                r = copy.deepcopy(r)
                if short_ids in rewrites: r = short_ids(t, r)
                if layout: r = layout(t, r)
                total += size(r)
            w = grade(steps, q["key"])["semsource"]
            found += w["found"]; wrong += len(w["wrong_assertions"])
            lost += [f"{q['id']} {e}" for e in w["missed"] if e not in before[q["id"]]["missed"]]
        rows.append([label, total, mine_all - total, f"{total / base_all:.2f}", str(found), ", ".join(lost) or "none", str(wrong)])
    table(["Option", "Bytes", "Saved", "Ratio", "Found", "Entries lost", "Wrong"], rows)

    if not sizes: return
    print("### Charging files read\n")
    ways, charge = ("grep-gopls", "semsource"), collections.defaultdict(collections.Counter)
    for q in qs:
        graded = grade(q["steps"], q["key"])
        key = {e["id"]: e for e in json.loads((HERE / q["key"]).read_text())["entries"]}
        for w in ways:
            found = {f"{key[e['id']]['repo']}/{key[e['id']]['path']}" for e in graded[w]["entries"] if e["found"] and key[e["id"]].get("path")}
            named = set().union(*(files_named(s, sizes) for s in q["steps"] if s["way"] == w))
            for k, fs in (("found", found), ("named", named)):
                charge[k][w] += sum(sizes[f] for f in fs); charge[k + " files"][w] += len(fs)
    g, s = base_all, mine_all
    rows = [["replies only, as measured", g, s, f"{s / g:.2f}"]]
    for k, text in (("found", "whole files holding the entries it found"), ("named", "every file its replies name")):
        a, b = charge[k][ways[0]], charge[k][ways[1]]
        n, m = charge[k + " files"][ways[0]], charge[k + " files"][ways[1]]
        rows += [[f"both ways + {text} ({n} and {m} files)", g + a, s + b, f"{(s + b) / (g + a):.2f}"],
                 [f"baseline only + {text}", g + a, s, f"{s / (g + a):.2f}"]]
    table(["Charge", "Baseline", "SemSource", "Ratio"], rows)


def agent_report(root):
    """The sem* inventory sessions of an agent run: baseline, then each tier."""
    root = pathlib.Path(root)
    def replies(arm):
        for f in sorted((root / arm).glob("I*.transcript.jsonl.gz")):
            names = {}
            for line in gzip.open(f, "rt"):
                for b in json.loads(line).get("content") or []:
                    if b.get("type") == "tool_use": names[b["id"]] = b["name"].split("__")[-1]
                    if b.get("type") == "tool_result" and names[b["tool_use_id"]] != "StructuredOutput":
                        c = b.get("content")
                        yield names[b["tool_use_id"]], c if isinstance(c, str) else "".join(x.get("text", "") for x in c or [])
    def published(arm):
        return sum(json.loads(f.read_text())["bytes"] for f in (root / arm).glob("I*-p1.json"))
    print(f"## {root.name}: an agent writing its own queries, sem* inventory\n")
    base = sum(len(x.encode()) for _, x in replies("sem-base"))
    def check(arm, got):
        """Committed transcripts are scrubbed of local names, so a few bytes may differ."""
        want = published(arm)
        if abs(got - want) > want / 1000: sys.exit(f"{arm}: {got} bytes read, {want} published")
    check("sem-base", base)
    kinds, rows = [], [["baseline", base, 0, "1.00"]]
    for arm in ("sem-t0", "sem-t1"):
        got = list(replies(arm))
        total = sum(len(x.encode()) for _, x in got)
        check(arm, total)
        rows.append([f"{arm}, as measured", total, 0, f"{total / base:.2f}"])
        parsed, other, c = [], 0, collections.Counter()
        for t, x in got:
            try: r = json.loads(x)
            except ValueError: r = None
            if isinstance(r, dict):
                parsed.append((t, r)); c.update(split(r)); c["JSON keys and marks"] -= 1
                other += len(x.encode()) - (size(r) - 1)  # \u003c for "<" and the like, kept in every option
            else: other += len(x.encode())
        kinds.append([arm] + [c[p] for p in PARTS] + [other, sum(c.values()) + other])
        for label, rewrites, layout in OPTIONS:
            if label[0] not in "ABCD": continue
            n = other
            for t, r in parsed:
                r = copy.deepcopy(r)
                for f in rewrites: r = f(t, r)
                if layout: r = layout(t, r)
                n += size(r) - 1
            rows.append([f"{arm}, {label}", n, total - n, f"{n / base:.2f}"])
    table(["Replies", "Bytes", "Saved", "Ratio"], rows)
    table(["Arm"] + PARTS + ["escapes, not JSON", "Total"], kinds)


ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
ap.add_argument("--sizes")
ap.add_argument("--agent")
ap.add_argument("results", nargs="*")
a = ap.parse_args()
if not a.agent and not a.results: ap.error("name a result file or --agent")
if a.agent: agent_report(a.agent)
sizes = json.loads(pathlib.Path(a.sizes).read_text()) if a.sizes else None
for p in a.results: report(p, sizes)
