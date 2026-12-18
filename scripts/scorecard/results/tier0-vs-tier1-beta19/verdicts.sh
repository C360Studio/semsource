#!/usr/bin/env bash
# What changes between two results of one question set (#678): a scorecard
# question's verdict, or an inventory entry found and the wrong assertions on it.
#   verdicts.sh <tier0.json> <tier1.json>
set -euo pipefail
jq -rn --slurpfile a "$1" --slurpfile b "$2" '
	def rows: if has("results")
		then [.results[] | {k:.id, v:.verdict, why:.reason}]
		else [.questions[] | .id as $q | .ways[] | .way as $w
			| (.entries[] | {k:"\($q)/\($w)/\(.id)", v:(if .found then "found" else "missed" end), why:""}),
			  {k:"\($q)/\($w)/wrong", v:(.wrong_assertions | length | tostring), why:""}] end;
	($a[0] | rows) as $x | ($b[0] | rows) as $y
	| if ($x | map(.k)) != ($y | map(.k)) then error("different questions") else . end
	| [range($x | length) | {x:$x[.], y:$y[.]} | select(.x.v != .y.v)] as $d
	| "\($d | length) of \($x | length) rows change",
	  ($d[] | "\(.x.k): \(.x.v) -> \(.y.v)  \(if .x.why + .y.why == "" then "" else "[\(.x.why)] -> [\(.y.why)]" end)")'
