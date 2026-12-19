# Grade the inventory question's two ways against the answer key (#610).
#
#   jq -n --argjson steps "$steps" --slurpfile key inventory-key.json -f inventory-grade.jq
#
# $steps is inventory.sh's step list: {way, output, ...} per command or call.
# Every output is reduced to EVIDENCE RECORDS, each naming a repository and a
# file, and an entry is found only by a record in its own repository and file:
#
#   grep/gopls lines  "<repo>/<path>:<line>..."         -> {src: grep, repo, path, line}
#   SemSource nodes, relations and dependents          -> {src: mcp, repo, path, name}
#
# A code entry matches a grep/gopls location inside its line span, or a
# SemSource node, relation or dependent NAMED as its symbol: a SemSource
# record's lines only say where it sits, and a containing file node spans
# every symbol in it without naming any. A doc entry matches a grep line
# inside one of its ranges, or a returned passage whose heading path contains
# one of its sections, or equals one of its titles. Nothing is
# matched against flattened text, so a Markdown line that merely names a Go
# file, or another repository's AGENTS.md, earns nothing (test-matcher.sh).
#
# The OSH keys (#680) add two kinds. A commit entry is found by its full id: a
# "<repo>@<sha> ..." line, or a graph_search match of type commit. A config entry
# (one dependency in one manifest) is found by a grep line in its range, or a
# graph_search match that carries its name, version and manifest. A code entry
# with "symbols" accepts any of those names.

def within($ranges): . as $n | any($ranges[]; $n >= .[0] and $n <= .[1]);

def grep_records:
	[splits("\n") | capture("^(?<repo>github-com-[a-z0-9-]+)/(?<path>[^:]+):(?<line>[0-9]+)")?
	 | {src: "grep", repo, path, line: (.line | tonumber)}]
	+ [splits("\n") | capture("^(?<repo>github-com-[a-z0-9-]+)@(?<sha>[0-9a-f]{40}) ")? | {src: "grep", repo, sha}];

def mcp_records:
	(try fromjson catch {}) as $a
	| [ ($a.nodes // [])[] as $n
	    | ({src: "mcp", repo: $n.repository, path: $n.path, name: $n.name},
	       (($n.relations // {}) | to_entries[] | .value[]?
	        | {src: "mcp", repo: (.repository // $n.repository), path, name}))
	  ] + [ ($a.dependents // {}) | to_entries[] | .value.entries[]?
	        | {src: "mcp", repo: .repository, path, name} ]
	+ [ ($a.matches // [])[]
	    | if .type == "commit" then {src: "mcp", repo: .repository, sha: (.id | split(".") | last)}
	      elif .type == "dependency" then .repository as $repo | (.properties // {})
	        | {src: "mcp", repo: $repo, dependency: .["source.config.dependency-name"],
	           version: .["source.config.dependency-version"], manifest: .["source.config.file-path"]}
	      else empty end ];

def records: if .way == "grep-gopls" then .output | grep_records else .output | mcp_records end;

def matches($e):
	select(.repo == $e.repo)
	| if $e.kind == "commit" then select(.sha == $e.sha)
	  elif $e.kind == "config" and .src == "mcp" then
		select(.dependency == $e.name and .version == $e.version and ((.manifest // "") | endswith("/" + $e.path)))
	  elif .path != $e.path then empty
	  elif .src == "grep" then select(.line | within($e.lines))
	  elif $e.kind == "code" then select(.name as $n | ($e.symbols // [$e.symbol]) | index([$n]) != null)
	  else select((.name | type) == "string" and (.name as $n
		| any($e.sections[]; . as $s | $n | contains($s)) or any(($e.titles // [])[]; . == $n)))
	  end;

# A wrong ASSERTION: a SemSource dependents block that covers the WHOLE list
# (complete: true and as many entries as its total, which counts the whole
# list, so only a page holding all of it qualifies) while a key entry depending on that seed is absent from it.
# An entry's dependent_of names its seed either as {repo, path, name}, which
# must match the seed node exactly (a seed in another repository, or one of two
# same-named seeds in one repository), or as a bare name, which binds to a seed
# of that name in the entry's own repository (I01's key). A page of a longer list
# says nothing about what the next page holds: the producer sets total before
# slicing and keeps complete true on a healthy page that has a successor. An
# unrelated search hit is not an assertion either.
def bound_to($seed):
	.dependent_of as $d
	| if ($d | type) == "object" then $d.repo == $seed.repository and $d.path == $seed.path and $d.name == $seed.name
	  else $d == $seed.name and .repo == $seed.repository end;

def false_complete($entries):
	(try fromjson catch {}) as $a
	| ($a.nodes // []) as $nodes
	| [ ($a.dependents // {}) | to_entries[] as $b
	    | ($nodes | map(select(.handle == $b.key)) | first) as $seed
	    | select($seed != null and $b.value.complete == true
	             and (($b.value.entries // []) | length) == $b.value.total)
	    | ($b.value.entries // [] | map({src: "mcp", repo: .repository, path, name})) as $recs
	    | [ $entries[] | select(.kind == "code" and bound_to($seed))
	        | . as $e | select(([$recs[] | matches($e)] | length) == 0) | .id ] as $missing
	    | select($missing | length > 0)
	    | {seed: $seed.name, repository: $seed.repository, total: $b.value.total, missing: $missing} ];

$key[0] as $k
| def way($w):
	($steps | map(select(.way == $w))) as $s
	| ([$s[] | records[]]) as $recs
	| [ $k.entries[] as $e | {id: $e.id, kind: $e.kind, found: (([$recs[] | matches($e)] | length) > 0)} ] as $graded
	| ([$recs[] | select(.path) | {repo, path}] | unique) as $files
	| ([$files[] | . as $f | select(([$k.entries[] | select(.repo == $f.repo and .path == $f.path)] | length) == 0)]) as $outside
	| ($s | map(.bytes) | add // 0) as $bytes
	| {way: $w, calls: ($s | length), bytes: $bytes, tokens_estimate: ($bytes / 4 | floor),
	   latency_ms: ($s | map(.latency_ms) | add // 0),
	   found: ($graded | map(select(.found)) | length), of: ($graded | length),
	   missed: ($graded | map(select(.found | not) | .id)),
	   wrong_assertions: (if $w == "semsource" then [$s[] | .output | false_complete($k.entries)[]] else [] end),
	   files_outside_key: ($outside | length),
	   entries: $graded};
{ways: [way("grep-gopls"), way("semsource")]}
