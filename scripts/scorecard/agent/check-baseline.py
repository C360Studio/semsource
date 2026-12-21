#!/usr/bin/env python3
"""Does the baseline container answer as the saved baseline did? (#818)

    check-baseline.py go|java

Replays every language-server step of the saved beta.19 results in the running container,
as a session's user, and compares the locations. Run it after baseline.sh up and before
any session: a server that loaded part of the code answers short without saying so.
"""
import json, pathlib, subprocess, sys

RES = pathlib.Path(__file__).resolve().parent.parent / "results"
kind = sys.argv[1]
if kind == "go":
    steps = {s["command"].replace("<corpus>", "/corpus"): s["output"].splitlines()
             for q in json.loads((RES / "beta19-rel-t0-set2006-inventory.json").read_text())["questions"] for s in q["steps"] if '"gopls"' in s["command"]}
else:
    steps = {"jdtls " + k: v["lines"] for k, v in json.loads((RES / "osh-rel/jdtls-answers.json").read_text())["answers"].items()}
bad = 0
for command, want in steps.items():
    p = subprocess.run(["docker", "exec", "-u", "20001", "-w", "/corpus", "-e", "HOME=/tmp/20001", f"agent-baseline-{kind}", "bash", "-c", "mkdir -p $HOME; " + command], capture_output=True, text=True)
    got = p.stdout.splitlines()
    same = sorted(got) == sorted(want)
    bad += not same
    print("same" if same else f"DIFFERENT: {len(got)} locations, {len(want)} saved", command[:150])
print(f"{len(steps)} answers, {bad} different")
sys.exit(bad > 0 or not steps)
