#!/usr/bin/env python3
"""Grade OI01's saved replies as set 3002 and as set 3001 (#931).

    side-by-side.py <result.json>...      (from anywhere)

Set 3002 is set 3001 plus one step, ADDED, so 3001's grade is the same replies with
that step's reply left out. Both gradings use inventory-grade.jq. A result whose 3002
grade differs from its published score is an error.
"""
import json, pathlib, subprocess, sys

HERE = pathlib.Path(__file__).resolve().parents[2]
ADDED = 'code_context {"query":"getResults"}'


def grade(steps, key):
    out = subprocess.run(["jq", "-n", "--slurpfile", "key", str(HERE / key), "input as $steps | " + (HERE / "inventory-grade.jq").read_text(), "-"],
                         input=json.dumps(steps), text=True, capture_output=True, check=True).stdout
    return next(w for w in json.loads(out)["ways"] if w["way"] == "semsource")


for path in sys.argv[1:]:
    q = json.load(open(path))["questions"][0]
    old = [s for s in q["steps"] if s["command"] != ADDED]
    assert len(old) == len(q["steps"]) - 1, f"{path}: expected the added step exactly once"
    new, was = grade(q["steps"], q["key"]), grade(old, q["key"])
    published = next(w for w in q["ways"] if w["way"] == "semsource")
    assert (new["found"], new["missed"], new["bytes"]) == (published["found"], published["missed"], published["bytes"]), f"{path}: regrade differs"
    for name, w in (("3001", was), ("3002", new)):
        print(f"{pathlib.Path(path).stem} set {name}: {w['found']}/{w['of']}, missed {' '.join(w['missed'])}, "
              f"wrong {len(w['wrong_assertions'])}, {w['calls']} calls, {w['bytes']:,} B")
