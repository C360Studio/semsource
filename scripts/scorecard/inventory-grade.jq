# Grade the inventory question's two ways against the answer key (#610).
#
#   jq -n --argjson steps "$steps" --slurpfile key inventory-key.json -f inventory-grade.jq
#
# $steps is inventory.sh's step list: {way, output, ...} per command or call.
# Every output is reduced to EVIDENCE RECORDS, each naming a repository and a
# file, and an entry is found only by a record in its own repository and file:
#
#   grep/gopls lines  "<repo>/<path>:<line>..."         -> {repo, path, line}
#   SemSource nodes   {repository, path, lines, name}   -> {repo, path, lines, name}
#   SemSource dependents and relations                  -> {repo, path, line, name}
#
# A code entry matches a record inside its line span, or one named as its
# symbol; a doc entry matches a grep line inside one of its ranges, or a
# returned passage whose heading path contains one of its sections. Nothing is
# matched against flattened text, so a Markdown line that merely names a Go
# file, or another repository's AGENTS.md, earns nothing (test-matcher.sh).

def within($ranges): . as $n | any($ranges[]; $n >= .[0] and $n <= .[1]);
def overlaps($ranges): . as $l | any($ranges[]; $l[0] <= .[1] and $l[1] >= .[0]);

def grep_records:
	[splits("\n") | capture("^(?<repo>github-com-[a-z0-9-]+)/(?<path>[^:]+):(?<line>[0-9]+)")?
	 | {repo, path, line: (.line | tonumber)}];

def mcp_records:
	(try fromjson catch {}) as $a
	| [ ($a.nodes // [])[] as $n
	    | ({repo: $n.repository, path: $n.path, lines: $n.lines, name: $n.name},
	       (($n.relations // {}) | to_entries[] | .value[]?
	        | {repo: (.repository // $n.repository), path, line, name}))
	  ] + [ ($a.dependents // {}) | to_entries[] | .value.entries[]?
	        | {repo: .repository, path, line, name} ];

def records: if .way == "grep-gopls" then .output | grep_records else .output | mcp_records end;

def matches($e):
	select(.repo == $e.repo and .path == $e.path)
	| if $e.kind == "code" then
		select(.name == $e.symbol
		       or ((.line | type) == "number" and (.line | within($e.lines)))
		       or ((.lines | type) == "array" and (.lines | overlaps($e.lines))))
	  else
		select(((.line | type) == "number" and (.line | within($e.lines)))
		       or ((.name | type) == "string" and (.name as $n | any($e.sections[]; . as $s | $n | contains($s)))))
	  end;

# A wrong ASSERTION: a SemSource dependents block that says complete: true
# while a key entry depending on that seed (same repository, dependent_of the
# seed's name) is absent from it. An unrelated search hit is not an assertion.
def false_complete($entries):
	(try fromjson catch {}) as $a
	| ($a.nodes // []) as $nodes
	| [ ($a.dependents // {}) | to_entries[] as $b
	    | ($nodes | map(select(.handle == $b.key)) | first) as $seed
	    | select($seed != null and $b.value.complete == true)
	    | ($b.value.entries // [] | map({repo: .repository, path, line, name})) as $recs
	    | [ $entries[] | select(.kind == "code" and .dependent_of == $seed.name and .repo == $seed.repository)
	        | . as $e | select(([$recs[] | matches($e)] | length) == 0) | .id ] as $missing
	    | select($missing | length > 0)
	    | {seed: $seed.name, repository: $seed.repository, total: $b.value.total, missing: $missing} ];

$key[0] as $k
| def way($w):
	($steps | map(select(.way == $w))) as $s
	| ([$s[] | records[]]) as $recs
	| [ $k.entries[] as $e | {id: $e.id, kind: $e.kind, found: (([$recs[] | matches($e)] | length) > 0)} ] as $graded
	| ([$recs[] | {repo, path}] | unique) as $files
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
