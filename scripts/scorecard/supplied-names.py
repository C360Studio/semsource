#!/usr/bin/env python3
"""Regrade saved inventories without the steps that were handed a name (#814).

    supplied-names.py [--steps] [--any-order] [--given NAME]... <result.json>...

A set's steps are fixed by someone who has read the key, so a step can ask about
a symbol its caller had no way to know. THE RULE, the same for both ways:

    A name counts as supplied by hand unless the question gives it, or an
    earlier answer in the same question returned it.

A step that uses such a name is dropped, its answer teaches later steps nothing,
and what is left is graded by inventory-grade.jq against the same key. Each way
learns from its own answers only. The published results are read, never written.

What a name is, and when it is given:
  - Text without spaces is a lookup: every identifier in it is a name. In text
    with spaces, an identifier is a name when it has an underscore or a capital
    (the first word needs one inside it, and "I" is a word), or when a dot or
    slash joins it to another.
  - A gopls or Java server position stands for the symbol at that position.
  - A name is given when it appears as a whole word. Case must match, unless the
    name is all lower case ("lucene" is given by "Lucene").
  - Directories, file globs and the plain words of a sentence are not names.
    --steps lists the plain words the question lacks, for a reader to judge.

A command, tool or position this script does not know is an error (exit 2),
never a step kept unchecked. Python 3 and jq; no stack, no network.

A question is whole when every entry of its key is found.

  --steps      print the check for every step, as a Markdown table
  --any-order  a sensitivity: a kept step's answer also counts for steps listed
               before it, as if the caller had put the steps in the best order
  --given      a sensitivity: count NAME as given in every question
"""
import argparse, json, pathlib, re, shlex, subprocess, sys

HERE = pathlib.Path(__file__).resolve().parent
OSH = "github-com-opensensorhub-osh-core/"
# The symbol at each language-server position the sets use, read at the keys' pins.
POSITIONS = {
    "processor/source-manifest/payloads.go:15:6": "ManifestPayload",
    "processor/source-manifest/payloads.go:11:5": "ManifestType",
    "handler/handler.go:62:6": "SourceHandler",
    "config/config.go:135:2": "SourceRoots",
    "cmd/semteams/chain/entity_reader.go:42:7": "DefaultGraphQueryEntitySubject",
    "cmd/semteams/chainpause/decision_handler.go:369:7": "DefaultGraphQueryEntitySubject",
    "message/base_message.go:86:6": "NewBaseMessage",
    "service/graph_triples_http.go:124:19": "handleGraphTriples",
    "service/graph_triples_http.go:158:6": "serveGraphTriples",
    "cmd/semteams/approvalpause/pauser.go:18:2": "MarkerApprovalPending",
    OSH + "sensorhub-service-swe/src/main/java/org/sensorhub/impl/service/sos/SOSProviderUtils.java:67:27": "isReplayRequest",
    OSH + "sensorhub-service-swe/src/main/java/org/sensorhub/impl/service/sos/SOSProviderUtils.java:73:26": "getReplaySpeed",
    OSH + "sensorhub-service-consys/src/main/java/org/sensorhub/impl/service/consys/obs/ObsHandler.java:369:20": "startReplayStream",
    OSH + "sensorhub-core/src/main/java/org/sensorhub/impl/sensor/AbstractSensorModule.java:91:23": "AbstractSensorModule",
    OSH + "sensorhub-core/src/main/java/org/sensorhub/utils/ConfigCloner.java:21:25": "Cloner",
    OSH + "sensorhub-datastore-h2/src/main/java/org/sensorhub/impl/datastore/h2/index/FullTextIndex.java:48:14": "FullTextIndex",
    OSH + "sensorhub-core/src/main/java/org/sensorhub/utils/ConfigValidator.java:40:14": "ConfigValidator",
    OSH + "sensorhub-core/src/main/java/org/sensorhub/utils/ModuleUtils.java:253:26": "expand",
    OSH + "sensorhub-core/src/main/java/org/sensorhub/utils/ModuleUtils.java:293:26": "expand",
}
IDENT = re.compile(r"[A-Za-z_]\w*")


def refuse(why):
    print("refusing:", why, file=sys.stderr)
    sys.exit(2)


def names_in(text):
    """(names, plain words) of one search text."""
    text = text.strip()
    if not re.search(r"\s", text):
        return IDENT.findall(text), []
    names, words = [], []
    for i, tok in enumerate(re.findall(r"[A-Za-z_]\w*(?:[./]\w+)*", text)):
        code = re.search(r"[_./]", tok) or (re.search(r"[A-Z]", tok) and tok != "I" and (i > 0 or re.search(r"[a-z][A-Z]", tok)))
        (names if code else words).extend(IDENT.findall(tok))
    return names, words


def of_step(command):
    """(names, plain words) a step uses; refuses a step it cannot read."""
    pos = re.search(r'"(?:gopls|\$JDTLS|jdtls[^"]*)" (?:references|implementation) ([^\s)]+)', command)
    if pos:
        if pos[1] not in POSITIONS:
            refuse(f"no symbol recorded for position {pos[1]}")
        return [POSITIONS[pos[1]]], []
    tool, _, args = command.partition(" ")
    if tool in ("code_impact", "code_context", "code_search", "doc_context", "graph_search"):
        args = json.loads(args)
        if set(args) - {"query", "limit"}:
            refuse(f"unknown arguments: {command}")
        return names_in(args["query"])
    argv = shlex.split(command)
    if argv[0] == "grep" and not {"|", ";", "&&"} & set(argv):
        if any(re.match(r"-[a-zA-Z]*[ef]$|--(regexp|file)", a) for a in argv[1:]):
            refuse(f"unknown grep form: {command}")
        texts = [next(a for a in argv[1:] if not a.startswith("-"))]
    elif argv[0] == "git" and "log" in argv:
        texts = [a[2:] for a in argv if a.startswith("-S")] + [a[7:] for a in argv if a.startswith("--grep=")]
    else:
        texts = []
    if not texts:
        refuse(f"unknown command: {command}")
    names, words = [], []
    for text in texts:
        text = re.sub(r"\[(\w)(\w)\]", lambda m: m[2] if m[1].lower() == m[2] else m[0], text)  # [Rr] -> r
        for alternative in re.sub(r"\\b", "", text).replace("\\", "").split("|"):
            n, w = names_in(alternative)
            names, words = names + n, words + w
    return names, words


def strings(value):
    if isinstance(value, dict):
        for k, v in value.items():
            yield k
            yield from strings(v)
    elif isinstance(value, list):
        for v in value:
            yield from strings(v)
    elif isinstance(value, str):
        yield value


def readable(output):
    """An answer as text: a JSON answer's strings, unescaped, so \\n never joins a word."""
    try:
        return "\n".join(strings(json.loads(output)))
    except ValueError:
        return output


def given_by(name, text):
    """Where text gives name: the words around it, or None."""
    m = re.search(rf"(?<!\w){re.escape(name)}(?!\w)", text, re.I if name.islower() else 0)
    return m and " ".join(text[max(0, text.rfind("\n", 0, m.start()) + 1, m.start() - 50):m.end() + 30].split("\n")[0].split())


def check(question, steps, given=(), any_order=False):
    """One row per step of one way: names with where each was given (None: supplied), words, kept."""
    used, rows = [of_step(s["command"]) for s in steps], [None] * len(steps)
    known = [("the question", question)] + [("--given", g) for g in given]
    while True:
        before = len(known)
        for i, s in enumerate(steps):
            if rows[i] and rows[i]["kept"]:
                continue
            sources = {n: next(((w, e) for w, t in known if (e := given_by(n, t))), None) for n in dict.fromkeys(used[i][0])}
            words = [w for w in dict.fromkeys(used[i][1]) if not given_by(w.lower(), question)]
            rows[i] = {"names": sources, "words": words, "kept": all(sources.values())}
            if rows[i]["kept"]:
                known.append((f"step {i + 1}", readable(s["output"])))
        if not any_order or len(known) == before:
            return rows


def grade(steps, key):
    out = subprocess.run(["jq", "-n", "--slurpfile", "s", "/dev/stdin", "--slurpfile", "key", str(HERE / key),
                          "$s[0] as $steps | " + (HERE / "inventory-grade.jq").read_text()],
                         input=json.dumps(steps), capture_output=True, text=True, check=True).stdout
    return {w["way"]: w for w in json.loads(out)["ways"]}


def cell(text):
    return text.replace("|", "\\|")


def main():
    ap = argparse.ArgumentParser(usage=__doc__.split("\n")[2].strip())
    ap.add_argument("--steps", action="store_true")
    ap.add_argument("--any-order", action="store_true")
    ap.add_argument("--given", action="append", default=[])
    ap.add_argument("results", nargs="+")
    opt = ap.parse_args()
    for path in opt.results:
        result = json.load(open(path))
        if result.get("status") != "scored" or "questions" not in result:
            refuse(f"{path} is not a scored result of inventory.sh over a question set")
        print(f"## {result['label']}\n")
        rows, total = [], {}
        for q in result["questions"]:
            whole, kept, detail = grade(q["steps"], q["key"]), [], []
            for way in ("grep-gopls", "semsource"):
                steps = [s for s in q["steps"] if s["way"] == way]
                for i, (s, r) in enumerate(zip(steps, check(q["question"], steps, opt.given, opt.any_order)), 1):
                    if r["kept"]:
                        kept.append(s)
                    detail.append((way, i, s["command"], r))
            strict = grade(kept, q["key"])
            for way in ("grep-gopls", "semsource"):
                w, p, t = strict[way], whole[way], total.setdefault(way, [0] * 9)
                saved = next(x for x in q["ways"] if x["way"] == way)
                if (saved["found"], saved["missed"]) != (p["found"], p["missed"]):
                    refuse(f"{path} {q['id']} {way}: the saved answers no longer grade to the published score")
                gone, wrong = [m for m in w["missed"] if m not in p["missed"]], len(w["wrong_assertions"])
                for i, v in enumerate((p["found"], w["found"], w["of"], not p["missed"], not w["missed"], w["calls"], p["calls"], wrong, w["bytes"])):
                    t[i] += v
                rows.append(f"| {q['id']} | {way} | {p['found']}/{p['of']} | {w['found']}/{w['of']} | {' '.join(gone) or '–'} | {wrong} | {w['calls']} of {p['calls']} | {w['bytes']:,} |")
            if opt.steps:
                print(f"### {q['id']}\n\n> {q['question']}\n\n| Way | Step | Asks | Names, and where each was given | Kept | Other words not in the question |\n|---|---|---|---|---|---|")
                for way, i, command, r in detail:
                    where = "; ".join(f"`{n}`: " + (f"{s[0]}" + ("" if s[0] == "the question" else f", `{cell(s[1].replace('`', ''))}`") if s else "**supplied by hand**")
                                      for n, s in r["names"].items())
                    shown = command if len(command) <= 170 else command[:170] + "…"
                    print(f"| {way} | {i} | `{cell(shown)}` | {where} | {'yes' if r['kept'] else '**no**'} | {' '.join(r['words']) or '–'} |")
                print()
        print("| Question | Way | Published | Without supplied names | Entries lost | Wrong assertions | Steps kept | Bytes |\n|---|---|---|---|---|---|---|---|")
        print("\n".join(rows))
        n = len(result["questions"])
        for way, (p, s, of, pq, sq, k, c, wrong, size) in total.items():
            print(f"| **All** | {way} | {p}/{of}; whole: {pq} of {n} | {s}/{of}; whole: {sq} of {n} | {p - s} | {wrong} | {k} of {c} | {size:,} |")
        print()


if __name__ == "__main__":
    main()
