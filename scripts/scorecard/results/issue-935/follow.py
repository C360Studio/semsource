#!/usr/bin/env python3
"""Pass every ID a leg returned back to the tool that takes it (#935).

    follow.py <evidence-dir> <result.json>...      (FOLLOW_ALSO="<result.json>..." adds another leg's IDs)

An ID is a node's or a dependents entry's `handle` with the `repository` beside
it. Each distinct ID is passed once without `repository`. It must answer the row's
own entity, or be refused with an error that names the row's repository; a refused
one is passed again with `repository` and must then answer its own entity. "Own
entity" means: one node with the row's handle, repository, name and path, and, for
a short ID, the same reply as the full ID rebuilt from the row's repository.

Time: 40 short IDs, each against its full ID on the settled stack, one request at
a time, short first and full first in turn. Writes follow.jsonl (one line per ID)
and follow.json (the counts and medians). Exits 1 when an ID fails.

FOLLOW_ALSO names results of the same corpus from another leg. Its full IDs carry
that leg's authority, which is replaced by this one's.
"""
import collections, concurrent.futures, itertools, json, os, pathlib, re, statistics, sys, time, urllib.request

URL = os.environ.get("FOLLOW_URL", "http://127.0.0.1:48080/mcp-gateway/mcp")
HEADERS = {"Content-Type": "application/json", "Accept": "application/json, text/event-stream", "MCP-Protocol-Version": "2025-06-18"}
REQUEST_IDS = itertools.count(100)   # one per request: a session loses a reply when two in flight share an id


def post(message):
    req = urllib.request.Request(URL, json.dumps(message).encode(), HEADERS)
    with urllib.request.urlopen(req, timeout=60) as r:
        return r.headers.get("Mcp-Session-Id"), r.read().decode()


def call(tool, **args):
    """One tool call: (is an error, its text)."""
    frames = re.findall(r"^data: (.*)$", post({"jsonrpc": "2.0", "id": next(REQUEST_IDS), "method": "tools/call", "params": {"name": tool, "arguments": args}})[1], re.M)
    if len(frames) != 1:
        raise RuntimeError(f"{tool} {args}: {len(frames)} data frames")
    result = json.loads(frames[0])["result"]
    return bool(result.get("isError")), result["content"][0]["text"]


def rows(value):
    """Every object with a handle and a repository, in replies kept as text too."""
    if isinstance(value, str) and value[:1] in "{[":
        try:
            value = json.loads(value)
        except ValueError:
            return
    if isinstance(value, dict):
        if value.get("handle") and value.get("repository"):
            yield value["handle"], value["repository"], value.get("name", ""), value.get("path", "")
        value = value.values()
    elif not isinstance(value, list):
        return
    for v in value:
        yield from rows(v)


def authorities(value):
    """org.platform of every graph_search match, whose IDs are always full."""
    text = json.dumps(value)
    return collections.Counter(re.findall(r'\\*"id\\*": ?\\*"([\w-]+\.[\w-]+)\.[\w-]+\.[\w-]+\.[\w-]+\.', text))


def full_id(authority, repository, short):
    """The full ID, with a passage's path encoded as entityid.EncodeInstance does.

    >>> full_id("o.p", "r", "docs/guide.md#12")
    'o.p.r.web.chunk.docs_2fguide_2emd_230012'
    >>> full_id("o.p", "r", "01.md#0")
    'o.p.r.web.chunk.0_301_2emd_230000'
    >>> full_id("o.p", "r", "-intro.md#0")
    'o.p.r.web.chunk.0_2dintro_2emd_230000'
    """
    if "#" not in short:
        return f"{authority}.{repository}.{short}"
    path, n = short.rsplit("#", 1)
    raw = f"{path}#{int(n):04d}".encode()
    lead = re.match(rb"[1-9A-Za-z]", raw) is None   # escaped, behind a 0
    enc = re.sub(rb"[^A-Za-z0-9-]", lambda m: b"_%02x" % m[0][0], raw[lead:]).decode()
    return f"{authority}.{repository}.web.chunk.{'0_%02x' % raw[0] if lead else ''}{enc}"


def is_full(handle):
    return "#" not in handle and len(handle.split(".")) == 6


def tool_for(handle):
    domain = handle.split(".")[3] if is_full(handle) else ""
    return "doc_context" if domain == "web" or not is_full(handle) and "#" in handle else "code_context"


def own(row, text):
    handle, repository, name, path = row
    try:
        nodes = json.loads(text).get("nodes") or []
    except ValueError:
        return False
    return len(nodes) == 1 and (nodes[0].get("handle"), nodes[0].get("repository")) == (handle, repository) \
        and (not name or nodes[0].get("name") == name) and (not path or nodes[0].get("path") == path)


def follow(row, authority):
    handle, repository, name, path = row
    tool, out = tool_for(handle), {"id": handle, "repository": repository, "short": not is_full(handle)}
    refused, text = call(tool, query=handle)
    out["first"] = "refused" if refused else "answered"
    if refused and repository in text and "Pass repository" in text:
        refused, text = call(tool, query=handle, repository=repository)
    elif refused:
        return out | {"ok": False, "why": text[:300]}
    if refused or not own(row, text):
        return out | {"ok": False, "why": text[:300]}
    if out["short"] and call(tool, query=full_id(authority, repository, handle)) != (False, text):
        return out | {"ok": False, "why": "the full ID gets another reply"}
    return out | {"ok": True}


def followed(row, authority):
    """follow, with a call that got no usable reply recorded as a failure."""
    try:
        return follow(row, authority)
    except (OSError, RuntimeError, KeyError, ValueError) as e:
        return {"id": row[0], "repository": row[1], "short": not is_full(row[0]), "first": "no reply", "ok": False, "why": repr(e)[:300]}


def timed(tool, query):
    t = time.monotonic()
    refused, _ = call(tool, query=query)
    if refused:
        raise RuntimeError(f"{query} was refused")
    return (time.monotonic() - t) * 1000


def main():
    evidence, results = pathlib.Path(sys.argv[1]), [json.load(open(p)) for p in sys.argv[2:]]
    HEADERS["Mcp-Session-Id"] = post({"jsonrpc": "2.0", "id": 1, "method": "initialize", "params": {
        "protocolVersion": "2025-06-18", "capabilities": {}, "clientInfo": {"name": "follow", "version": "1"}}})[0]
    post({"jsonrpc": "2.0", "method": "notifications/initialized", "params": {}})
    # A set that never calls graph_search returns no full ID, so ask the stack for one.
    known = authorities(results) or authorities(call("graph_search", query="which files describe how to build this")[1])
    if len(known) != 1:
        sys.exit(f"cannot follow: authorities {dict(known)}")
    authority = next(iter(known))
    for p in os.environ.get("FOLLOW_ALSO", "").split():
        text = pathlib.Path(p).read_text()
        for other in authorities(json.loads(text)):
            text = text.replace(other + ".", authority + ".")
        results.append(json.loads(text))
    found = sorted({r for v in results for r in rows(v)})
    with concurrent.futures.ThreadPoolExecutor(4) as pool:
        done = list(pool.map(lambda r: followed(r, authority), found))
    (evidence / "follow.jsonl").write_text("".join(json.dumps(d) + "\n" for d in done))

    single = [r for r, d in zip(found, done) if d["ok"] and d["short"] and d["first"] == "answered"]
    pairs = []
    for i, r in enumerate(itertools.islice(single, 0, None, max(1, len(single) // 40))):
        both = {"short": r[0], "full": full_id(authority, r[1], r[0])}
        ms = {k: timed(tool_for(r[0]), both[k]) for k in (list(both) if i % 2 else list(both)[::-1])}
        pairs.append(ms)
    more = [p["short"] - p["full"] for p in pairs]
    med = lambda v: round(statistics.median(v), 1) if v else None
    summary = {"load_1m": round(os.getloadavg()[0], 2), "ids": len(done), "short": sum(d["short"] for d in done),
               "answered_first": sum(d["first"] == "answered" for d in done), "refused_first": sum(d["first"] == "refused" for d in done),
               "failed": [d for d in done if not d["ok"]],
               "time": {"pairs": len(pairs), "median_short_ms": med([p["short"] for p in pairs]), "median_full_ms": med([p["full"] for p in pairs]),
                        "median_added_ms": med(more), "most_added_ms": round(max(more), 1) if more else None}}
    (evidence / "follow.json").write_text(json.dumps(summary, indent=1) + "\n")
    print(json.dumps(summary | {"failed": len(summary["failed"])}))
    sys.exit(1 if summary["failed"] else 0)


if __name__ == "__main__":
    main()
