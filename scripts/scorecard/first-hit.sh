#!/usr/bin/env bash
# scripts/scorecard/first-hit.sh <questions.json> <results.json>
#
# First-hit rank: per question, the 1-based rank of the first node whose content
# (name, body, related names; plus relation file stems for opted-in questions),
# or the first graph_search match whose label or property values do,
# holds an expected literal (expect_all and expect_any). Prints MRR and hits@1/@5/@20.
# Since #534, code_impact (contract v2) names a seed's direct dependents in a
# dependents block keyed by the seed's handle, not in relations (#618). Those
# names, and for opted-in questions their file stems, count at the rank of the
# node whose handle owns the block; the handle key itself is never content.
q="$1"; r="$2"
jq -n --slurpfile q "$q" --slurpfile r "$r" '
	($q[0].questions | map({key: .id, value: .}) | from_entries) as $Q
	| [ $r[0].results[] | . as $res | $Q[$res.id] as $qq
	    | (([$qq.expect_all // [], $qq.expect_any // []] | add) | map(ascii_downcase)) as $want
	    | select($want | length > 0)
	    | ($res.answer | fromjson) as $a
	    | ([ ($a.nodes // [])[] | (($a.dependents // {})[.handle // ""].entries // []) as $deps
	        | [(.name // ""), (.body // ""),
	          ((.relations // {}) | to_entries[] | .value[]? | (.name // "")),
	          ($deps[] | (.name // "")),
	          (if $qq.grade_relation_files then (((.relations // {}) | to_entries[] | .value[]?), $deps[]) | (.path // "") | select(type == "string" and . != "") | split("/") | last | sub("\\.[^.]*$"; "") else empty end)]
	        | join("\n") | ascii_downcase ]
	    + [ ($a.matches // [])[] | [(.label // ""), ((.properties // {}) | .[] | tostring)] | join("\n") | ascii_downcase ])
	    as $nodes
	    | ([range(0; $nodes | length) as $i | select(any($want[]; . as $w | $nodes[$i] | contains($w))) | $i + 1] | first // null) as $rank
	    | {id: $res.id, rank: $rank} ]
	| {n: length,
	   mrr: (([.[] | if .rank then 1 / .rank else 0 end] | add) / length * 1000 | round / 1000),
	   at1: ([.[] | select(.rank == 1)] | length), at5: ([.[] | select(.rank != null and .rank <= 5)] | length),
	   at20: ([.[] | select(.rank != null and .rank <= 20)] | length),
	   ranks: (map("\(.id)=\(.rank // "-")") | join(" "))}'
