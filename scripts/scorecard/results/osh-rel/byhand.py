#!/usr/bin/env python3
"""Regrade the OSH inventories without the steps that were handed a name (#680).

    byhand.py <result.json>...      (from the repository root)

Some fixed steps ask about a symbol that neither the question nor an earlier
output names: the author knew it from the key. An agent would have to find it
first. This drops those steps, for both ways, and grades the rest.
"""
import json, subprocess, sys

SC = "scripts/scorecard/"
# step text -> the name a caller must know to ask it (the Java server's steps
# give a position, so the name is the symbol declared there)
NAMES = {'code_impact {"query":"FullTextIndex"}': "FullTextIndex", "FullTextIndex.java:48:14": "FullTextIndex",
         'code_impact {"query":"isReplayRequest"}': "isReplayRequest", "SOSProviderUtils.java:67:27": "isReplayRequest",
         'code_impact {"query":"getReplaySpeed"}': "getReplaySpeed", "SOSProviderUtils.java:73:26": "getReplaySpeed",
         'code_impact {"query":"startReplayStream"}': "startReplayStream", "ObsHandler.java:369:20": "startReplayStream"}

for path in sys.argv[1:]:
    for q in json.load(open(path))["questions"]:
        keep, dropped, seen = [], [], {"grep-gopls": q["question"], "semsource": q["question"]}
        for s in q["steps"]:
            name = next((n for t, n in NAMES.items() if t in s["command"]), "")
            if name in seen[s["way"]]:
                keep.append(s)
                seen[s["way"]] += s["output"]
            else:
                dropped.append(f"{s['way']}: {name}")
        if not dropped:
            continue
        out = subprocess.run(["jq", "-n", "--slurpfile", "s", "/dev/stdin", "--slurpfile", "key", SC + q["key"],
                              "$s[0] as $steps | " + open(SC + "inventory-grade.jq").read()],
                             input=json.dumps(keep), capture_output=True, text=True, check=True).stdout
        print(q["id"], "without", "; ".join(dropped))
        for w in json.loads(out)["ways"]:
            print(f"  {w['way']}: {w['found']}/{w['of']}, missed {' '.join(w['missed']) or 'none'}")
