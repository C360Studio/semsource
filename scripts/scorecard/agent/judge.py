#!/usr/bin/env python3
"""Help a person judge the items outside every key (#818).

    judge.py <runs-dir> --corpora <dir>        after grade.py, which writes outside.json

Two things, neither of which knows which arm listed an item:
  - "What calls X?" questions can be checked by script. An item is recorded as true in
    verdicts.json when the Go function it names calls X and its file is in, or imports, X's
    own package. Nothing is ever recorded as false here: a miss is left to a person.
  - Every other unjudged item goes to <runs-dir>/to-judge.md with what the corpus holds at
    that place, so the verdict can be written from the evidence.
An existing verdict is never changed. No model, stack or network.
"""
import argparse, json, pathlib, re, subprocess

import grade

# question id: (the function asked about, its package's import path, the repository directory that holds it)
CALLS = {"I05": ("NewBaseMessage", "github.com/c360studio/semengine/message", "github-com-c360studio-semengine/message"),
         "R01": ("NewBodyResolver", "github.com/c360studio/semengine/pkg/fusion", "github-com-c360studio-semengine/pkg/fusion"),
         "R02": ("SeedIDs", "github.com/c360studio/semengine/pkg/fusion", "github-com-c360studio-semengine/pkg/fusion")}


def go_function(lines, name, near=0):
    """(first line, text) of the Go function of that name, the one around line near when several share it."""
    spans = []
    for n, text in enumerate(lines, 1):
        if re.match(r"func (\([^)]*\) )?" + re.escape(name) + r"\b", text):
            end = next((m for m in range(n, len(lines) + 1) if lines[m - 1].startswith("}")), n) if not text.rstrip().endswith("}") else n
            spans.append((n, end))
    if not spans:
        return None
    a, b = next((s for s in spans if s[0] <= near <= s[1]), spans[0])
    return a, "\n".join(lines[a - 1:b])


def calls(target, item, root):
    """What shows that the item calls the target, or None."""
    name, package, home = target
    path = grade.within(root / item["repository"], item.get("path"))
    if not path or path.suffix != ".go" or not item.get("symbol"):
        return None
    lines = grade.lines_of(path)
    inside = path.parent == (root / home).resolve()
    body = go_function(lines, item["symbol"], item.get("line", 0))
    imported = re.search(r'^\s*(?:import\s+)?(?:(\w+)\s+)?"' + re.escape(package) + '"', "\n".join(lines), re.M)
    local = (imported[1] or package.split("/")[-1]) if imported else None
    if not body or not (imported or inside):
        return None
    for k, text in enumerate(body[1].splitlines()):
        code = text.split("//")[0]
        if k and (local and re.search(rf"\b{local}\.{name}\(", code) or inside and re.search(rf"(?<![\w.]){name}\(", code)):
            return f"line {body[0] + k}: {text.strip()}"
    return None


def excerpt(item, root, words, room=40):
    """What the corpus holds where the item points."""
    repo = root / item["repository"]
    if item["kind"] == "commit":
        # Only a full commit ID that grade.py resolved in this repository reaches git.
        if not re.fullmatch(r"[0-9a-f]{40}", item.get("commit", "")):
            return "no such commit"
        p = subprocess.run(["git", "-C", str(repo), "show", "--stat=100", "--format=%h %ad%n%B", "--date=short", item["commit"]], capture_output=True, text=True)
        return "\n".join(p.stdout.splitlines()[:room]) or "no such commit"
    path = grade.within(repo, item.get("path"))
    if not path:
        return "no such file"
    lines = grade.lines_of(path)
    if item["kind"] == "doc" and item.get("section") and not item.get("line"):
        names = grade.section_names(path, item["section"], None)[1:]
        start = next((n for n, full in grade.headings(path) if full in names), 1)
    elif item.get("line"):
        start = max(1, item["line"] - 8)
    else:
        start = next((n for n, t in enumerate(lines, 1) if re.search(r"(?<!\w)" + re.escape(item.get("symbol") or item.get("name") or "") + r"(?!\w)", t)), 1)
    near = range(start, min(len(lines), start + room) + 1)
    far = [n for n, t in enumerate(lines, 1) if n not in near and any(w in t for w in words)][:8]
    return "\n".join(f"{n}: {lines[n - 1][:200]}" for n in list(near) + far)


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("runs", type=pathlib.Path)
    ap.add_argument("--corpora", type=pathlib.Path, required=True)
    a = ap.parse_args()
    outside = json.loads((a.runs / "outside.json").read_text())
    vf = a.runs / "verdicts.json"
    verdicts = json.loads(vf.read_text()) if vf.exists() else {}
    corpus = {q["run"]: q["corpus"] for q in grade.questions()}
    pins = {q["run"]: q["pins"] for q in grade.questions()}
    page, left, checked = [], 0, 0
    for key, o in outside.items():
        if key in verdicts:
            continue
        run = key.split("|")[0]
        root = a.corpora.resolve() / corpus[run]
        if o["item"].get("repository") not in pins[run]:
            o = dict(o, item=dict(o["item"], repository="", path="", commit=""))   # nothing outside the pinned repositories is read
        shown = calls(CALLS[run], o["item"], root) if run in CALLS else None
        if shown:
            verdicts[key] = {"verdict": "true", "evidence": "checked by judge.py, " + shown}
            checked += 1
            continue
        left += 1
        words = set(re.findall(r"\w*[a-z][A-Z]\w*|\w+[_.]\w[\w.]*", o["question"]))
        fence = "`" * 5
        page.append(f"## {key}\n\nAsked: {o['question']}\n\nSaid: {o['why']}\n\n" + (f"NOT IN THE CORPUS: {o['not_in_corpus']}\n\n" if o["not_in_corpus"] else "")
                    + f"{fence}\n{excerpt(o['item'], root, words)}\n{fence}\n")
    vf.write_text(json.dumps(verdicts, indent=1, ensure_ascii=False) + "\n")
    (a.runs / "to-judge.md").write_text("\n".join(page))
    print(f"{checked} checked by script, {left} for a person in {a.runs / 'to-judge.md'}")


if __name__ == "__main__":
    main()
