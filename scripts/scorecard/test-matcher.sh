#!/usr/bin/env bash
# Regression test for the scorecard grader's matcher.
#
# This exists because of a defect no product test could have caught: the grader
# called `grep -qF "$w"` with no `--`, so a literal beginning with `-` (X02's
# `-p 8083:8083`) was parsed as options. grep exited 2, the loop read any
# non-zero exit as "not found", and the question graded `miss` on every system
# forever while retrieval was in fact correct.
#
# Needs no stack: it tests the matcher and the source, not retrieval.
#
#   scripts/scorecard/test-matcher.sh
set -uo pipefail
here="$(cd "$(dirname "$0")" && pwd)"
fails=0

ok()   { printf '  ok   %s\n' "$1"; }
fail() { printf '  FAIL %s\n' "$1"; fails=$((fails + 1)); }

echo "1. a literal beginning with '-' is matched as content, not parsed as options"
if printf 'docker run -d -p 8083:8083 img\n' | grep -qF -- "-p 8083:8083"; then
	ok "leading-dash literal matches when present"
else
	fail "leading-dash literal did not match when present"
fi
if printf 'docker run -d -p 8081:8081 img\n' | grep -qF -- "-p 8083:8083"; then
	fail "leading-dash literal matched when absent"
else
	ok "leading-dash literal does not match when absent"
fi

echo "2. the grader's own invocations all terminate option parsing"
# Guards the source directly: a future edit that drops `--` reintroduces a bug
# whose only symptom is a permanently wrong verdict. The grader lives in
# grade.sh (shared by every arm); run.sh stays covered for any matcher use
# outside the shared function.
for src in grade.sh run.sh arm-a-grep.sh; do
	[ -f "$here/$src" ] || continue
	if grep -nE 'grep -qF "\$' "$here/$src" >/dev/null 2>&1; then
		fail "$src has a 'grep -qF \"\$...\"' without '--':"
		grep -nE 'grep -qF "\$' "$here/$src" | sed 's/^/       /'
	else
		ok "no un-terminated 'grep -qF \"\$...\"' in $src"
	fi
done

echo "3. the evaluability gate catches the bug it exists for"
corpus="$(mktemp -d)"
printf 'placeholder\n' > "$corpus/README.md"
python3 "$here/check-discrimination.py" "$corpus" >/dev/null 2>&1
[ $? -eq 0 ] && ok "gate passes with the current matcher" || fail "gate rejected the current matcher"
python3 "$here/check-discrimination.py" "$corpus" --simulate-unterminated >/dev/null 2>&1
[ $? -eq 1 ] && ok "gate fails under the pre-v3 matcher" || fail "gate did NOT fail under the pre-v3 matcher"
rm -rf "$corpus"

echo "4. the composition gate fires on co-location and stays quiet past the window"
# The gate's whole value is refusing questions whose facts one passage can
# carry. Prove both directions against synthetic corpora: --simulate plants a
# one-window doc (must FAIL), real separation must pass, and the doc-window /
# whole-code-file asymmetry must hold — two facts far apart in one .go file
# still FAIL because a single body could span them.
corpus="$(mktemp -d)"
printf 'placeholder\n' > "$corpus/README.md"
# The real question set's facts are absent from this placeholder corpus, so the
# gate must refuse it — an absent fact is unanswerable, not "clean" (#269).
python3 "$here/check-composition.py" "$corpus" >/dev/null 2>&1
[ $? -eq 1 ] && ok "composition gate refuses a corpus missing the questions' facts" || fail "composition gate passed a corpus missing every fact"
python3 "$here/check-composition.py" "$corpus" --simulate >/dev/null 2>&1
[ $? -eq 1 ] && ok "composition gate fires under --simulate" || fail "composition gate did NOT fire under --simulate"

qfile="$corpus/questions-synth.json"
cat > "$qfile" <<'JSON'
{"version": 0, "questions": [{"id": "S1", "band": "composition",
  "expect_all": ["synthetic-fact-alpha", "synthetic-fact-beta"]}]}
JSON
# Both facts inside one doc window -> FAIL.
printf 'synthetic-fact-alpha and synthetic-fact-beta together\n' > "$corpus/close.md"
python3 "$here/check-composition.py" "$corpus" "$qfile" >/dev/null 2>&1
[ $? -eq 1 ] && ok "co-located doc facts FAIL" || fail "co-located doc facts passed"
# Facts pushed past the 3500 B doc window -> pass.
{ printf 'synthetic-fact-alpha\n'; head -c 4000 /dev/zero | tr '\0' 'x'; printf '\nsynthetic-fact-beta\n'; } > "$corpus/close.md"
python3 "$here/check-composition.py" "$corpus" "$qfile" >/dev/null 2>&1
[ $? -eq 0 ] && ok "doc facts past the window pass" || fail "doc facts past the window failed"
# Same separation in a CODE file -> still FAIL (whole-file window).
mv "$corpus/close.md" "$corpus/close.go"
python3 "$here/check-composition.py" "$corpus" "$qfile" >/dev/null 2>&1
[ $? -eq 1 ] && ok "code-file facts FAIL regardless of distance" || fail "code-file facts passed on distance"
# A single-fact composition question is not compositional -> FAIL.
rm -f "$corpus/close.go"
cat > "$qfile" <<'JSON'
{"version": 0, "questions": [{"id": "S2", "band": "composition",
  "expect_all": ["only-one-fact"]}]}
JSON
python3 "$here/check-composition.py" "$corpus" "$qfile" >/dev/null 2>&1
[ $? -eq 1 ] && ok "single-fact composition question FAILS" || fail "single-fact composition question passed"
rm -rf "$corpus"

echo "5. the grader matches answer content, never keys, paths, or envelope blocks (#269)"
. "$here/grade.sh"
grade() { # $1 = question JSON, $2 = answer JSON; prints the verdict
	q="$1"; answer="$2"; grade_answer; printf '%s' "$verdict"
}
# L05: "ast" only inside the key "last_synced".
v=$(grade '{"expect_all":["ast"]}' '{"index":{"last_synced":"t"},"nodes":[{"name":"Docker Compose","body":"C360_PORT=3000"}]}')
[ "$v" = "miss" ] && ok "a fact present only in a key does not pass (L05)" || fail "key-only 'ast' graded $v"
# D09: "index" only in the envelope's index block.
v=$(grade '{"expect_any":["index"]}' '{"index":{"ready":true},"nodes":[{"name":"x","body":"unrelated"}]}')
[ "$v" = "miss" ] && ok "a fact present only in the envelope block does not pass (D09)" || fail "envelope-only 'index' graded $v"
# I02: "doc" only in the anchor's own path.
v=$(grade '{"expect_any":["doc"]}' '{"nodes":[{"name":"splitPassages","path":"handler/doc/splitter.go","handle":"a.b.doc.c"}]}')
[ "$v" = "miss" ] && ok "a fact present only in a path or handle does not pass (I02)" || fail "path-only 'doc' graded $v"
# Content still passes: body, node name, related symbol name, graph match.
v=$(grade '{"expect_all":["ast"]}' '{"nodes":[{"name":"Source Types","body":"ast, docs, config"}]}')
[ "$v" = "correct" ] && ok "a fact in a node body passes" || fail "body fact graded $v"
v=$(grade '{"expect_any":["ingestFileEntityStates"]}' '{"nodes":[{"name":"splitPassages","relations":{"caller":[{"name":"ingestFileEntityStates","path":"handler/doc/entities.go"}]}}]}')
[ "$v" = "correct" ] && ok "a related symbol name passes" || fail "relation name graded $v"
v=$(grade '{"expect_all":["32.1.3-jre"]}' '{"matches":[{"id":"a.b.c.d.dependency.x","label":"guava","properties":{"source.config.dependency.version":"32.1.3-jre"}}]}')
[ "$v" = "correct" ] && ok "a graph match property value passes" || fail "graph match property graded $v"

# P02 is answerable from what code_impact returns: the seed's body plus its
# direct callers' names, never a caller's body (the shape of the audit frames).
p02=$(jq -c '.questions[] | select(.id == "P02")' "$here/questions.json")
seed=$(jq -nc --arg q "$(jq -r '.args.query' <<<"$p02")" '{name: $q, path: "graph/lifecycle.go",
	body: "func LifecycleOwner(instance, root string) string {\n\tsum := sha256.Sum256([]byte(root))\n\treturn instance + \"/\" + hex.EncodeToString(sum[:6])\n}"}')
v=$(grade "$p02" "$(jq -c '{nodes: [. + {relations: {caller: [{name: "initializeWatchers"}, {name: "ownerFor"}, {name: "owner"}]}}]}' <<<"$seed")")
[ "$v" = "correct" ] && ok "P02 passes on the seed body plus direct caller names" || fail "P02 on a correct code_impact shape graded $v"
v=$(grade "$p02" "$(jq -c '{nodes: [.]}' <<<"$seed")")
[ "$v" = "miss" ] && ok "P02 misses on the seed body alone" || fail "P02 on the seed alone graded $v"

# Since #534, code_impact (contract v2) names direct dependents in a paged
# dependents block keyed by the seed's handle, not in relations (#598). The
# shape is the beta.15 dogfood P02 answer's, trimmed.
v2='{"contract_version":"2","nodes":[NODE],"dependents":{"acme.p.s.golang.function.LifecycleOwner":{"entries":[{"role":"caller","name":"initializeWatchers","path":"processor/ast-source/fswatch_setup.go"},{"role":"caller","name":"ownerFor","path":"handler/doc/owner.go"}],"total":2,"complete":true,"offset":0}}}'
v=$(grade "$p02" "${v2/NODE/$seed}")
[ "$v" = "correct" ] && ok "P02 passes on a v2 answer naming the callers in dependents" || fail "P02 on a v2 dependents answer graded $v"
v=$(grade '{"expect_any":["LifecycleOwner"]}' '{"nodes":[{"name":"x"}],"dependents":{"acme.p.s.golang.function.LifecycleOwner":{"entries":[],"total":0,"complete":true}}}')
[ "$v" = "miss" ] && ok "the dependents block's seed-handle key is not content" || fail "dependents key graded $v"
v=$(grade '{"expect_any":["fswatch_setup"],"grade_relation_files":true}' "${v2/NODE/$seed}")
[ "$v" = "correct" ] && ok "an opted-in question matches a dependent's file stem" || fail "opted-in dependent file graded $v"
v=$(grade '{"expect_any":["fswatch_setup"]}' "${v2/NODE/$seed}")
[ "$v" = "miss" ] && ok "dependent file stems are not content without the opt-in" || fail "dependent file without opt-in graded $v"
v=$(grade '{"expect_any":["needle"],"grade_relation_files":true}' '{"nodes":[{"name":"x","relations":{"caller":[{"name":"hay"}]}}],"dependents":{"h":{"entries":[{"name":"hay","path":""},{"name":"hay","path":"x/needle.java"}]}}}')
[ "$v" = "correct" ] && ok "pathless relation and dependent entries do not drop a sibling's file stem" || fail "a sibling file stem beside pathless entries graded $v"

# L07 is earned by the exclusion set handler/excludes.go declares, never by the
# bare word "exclude" (#794). The kept beta.19 answers are the reported case.
l07=$(jq -c '.questions[] | select(.id == "L07")' "$here/questions.json")
for f in beta19-dogfood-t0-B beta19-dogfood-t1-B; do
	v=$(grade "$l07" "$(jq -r '.results[] | select(.id == "L07") | .answer' "$here/results/$f.json")")
	[ "$v" = "miss" ] && ok "L07 misses on $f, which never returns the exclusion set" || fail "L07 on $f graded $v"
done
v=$(grade "$l07" '{"nodes":[{"name":"skip","body":"// exclude node_modules from the listing"}]}')
[ "$v" = "miss" ] && ok "L07 misses on the bare words exclude and node_modules" || fail "L07 on the bare words graded $v"
v=$(grade "$l07" '{"nodes":[{"name":"defaultExcludedDirs","body":"var defaultExcludedDirs = map[string]bool{"}]}')
[ "$v" = "correct" ] && ok "L07 passes on the exclusion set" || fail "L07 on the exclusion set graded $v"
v=$(grade "$l07" '{"nodes":[{"name":"walk","body":"if handler.IsDefaultExcludedDir(info.Name()) { return filepath.SkipDir }"}]}')
[ "$v" = "correct" ] && ok "L07 passes on a walker that names the exclusion check" || fail "L07 on a walker graded $v"
for n in $(jq -r '.expect_any[]' <<<"$l07"); do
	grep -qwF -- "$n" "$here/../../handler/excludes.go" && ok "handler/excludes.go still declares $n" || fail "L07 accepts $n, which handler/excludes.go no longer has"
done
# run-legs.sh asks a copy of the set with D10 pinned to its corpus. Nothing else may differ.
unpinned='del(.questions[] | select(.id == "D10") | .expect_any, .why)'
[ "$(jq -cS "$unpinned" "$here/questions.json")" = "$(jq -cS "$unpinned" "$here/results/questions-v9-d10-86626c0.json")" ] &&
	ok "the pinned set differs from questions.json only in D10" || fail "the pinned set differs from questions.json beyond D10"

# Relation file stems count only for a question that opts in (OSH I01/P02:
# in Java the class is the file), and never the answer's own node path.
rel='{"nodes":[{"name":"checkDataStreamKey","path":"lib/DataStoreUtils.java","relations":{"caller":[{"name":"checkKey","path":"impl/InMemoryDataStreamStore.java"}]}}]}'
v=$(grade '{"expect_any":["InMemoryDataStreamStore"],"grade_relation_files":true}' "$rel")
[ "$v" = "correct" ] && ok "an opted-in question matches a related symbol's file stem" || fail "opted-in relation file graded $v"
v=$(grade '{"expect_any":["InMemoryDataStreamStore"]}' "$rel")
[ "$v" = "miss" ] && ok "relation file stems are not content without the opt-in" || fail "relation file without opt-in graded $v"
v=$(grade '{"expect_any":["DataStoreUtils"],"grade_relation_files":true}' "$rel")
[ "$v" = "miss" ] && ok "the opt-in never reads the answer's own node path" || fail "own node path graded $v"
v=$(grade '{"expect_any":["impl"],"grade_relation_files":true}' "$rel")
[ "$v" = "miss" ] && ok "the opt-in reads the file stem, not the directory" || fail "relation directory graded $v"

# A hit at the start of a large answer must pass under pipefail (this file
# runs with pipefail, like every arm).
# The hit sits on the first line of 2 MB of later lines, so grep -q stops
# reading long before its writer finishes.
big=$({ printf 'needle-at-start\n'; head -c 2000000 /dev/zero | tr '\0' 'x' | fold -w 100; } \
	| jq -Rsc '{nodes:[{name:"n",body:.}]}')
v=$(grade '{"expect_all":["needle-at-start"]}' "$big")
[ "$v" = "correct" ] && ok "an early hit in a large answer passes under pipefail" || fail "early hit in a large answer graded $v"

echo "6. gateway, transport, and non-JSON failures grade error, never miss or correct (#269)"
v=$(grade '{"expect_any":["sources"]}' '{"isError":true,"error":"fusion query failed: semantic is not enabled"}')
[ "$v" = "error" ] && ok "a gateway refusal grades error" || fail "gateway refusal graded $v"
# N02 passed on a refusal: a negative-band question must not read an error as "nothing found".
v=$(grade '{"expect_none":["quantum entanglement subsystem is"]}' '{"isError":true,"error":"refused"}')
[ "$v" = "error" ] && ok "a refusal on a negative question grades error, not correct" || fail "negative refusal graded $v"
v=$(grade '{"expect_any":["x"]}' 'fusion query failed: plain text')
[ "$v" = "error" ] && ok "a non-JSON answer grades error" || fail "non-JSON answer graded $v"
v=$(grade '{"expect_none":["anything"]}' '{"nodes":[]}')
[ "$v" = "correct" ] && ok "an honest empty answer still passes a negative question" || fail "empty negative graded $v"

echo "7. the composition gate fails on a fact the corpus does not contain (#269)"
corpus="$(mktemp -d)"
qfile="$corpus/questions-synth.json"
cat > "$qfile" <<'JSON'
{"version": 0, "questions": [{"id": "S3", "band": "composition",
  "expect_all": ["synthetic-fact-alpha", "synthetic-fact-gone"]}]}
JSON
printf 'synthetic-fact-alpha\n' > "$corpus/a.md"
python3 "$here/check-composition.py" "$corpus" "$qfile" >/dev/null 2>&1
[ $? -eq 1 ] && ok "an absent fact FAILS the gate" || fail "an absent fact passed the gate"
rm -rf "$corpus"

echo "8. the R1 rank diff ranks valid evidence and refuses the rest"
rd="$(mktemp -d)"
res() { # $1 = file, rest = "id|answer-json" pairs
	f="$1"; shift
	printf '%s\n' "$@" | jq -Rn '{results: [inputs | split("|") | {id: .[0], answer: .[1]}]}' > "$f"
}
n1='{"nodes":[{"handle":"a"},{"handle":"b"}]}'
n2='{"nodes":[{"handle":"b"},{"handle":"a"}]}'
res "$rd/ok.json" "Q1|$n1" 'Q2|{"matches":[{"id":"m1"}]}' 'Q3|{"nodes":[]}' 'Q4|{"misses":[{"query":"x"}]}'
res "$rd/swap.json" "Q1|$n2" 'Q2|{"matches":[{"id":"m1"}]}' 'Q3|{"nodes":[]}' 'Q4|{"misses":[{"query":"x"}]}'
rdiff() { "$here/rank-diff.sh" "$1" "$2" >/dev/null 2>&1; echo $?; }
[ "$(rdiff "$rd/ok.json" "$rd/ok.json")" = 0 ] && ok "identical rankings, including no-hit answers, are RANK-STABLE" || fail "identical rankings did not pass"
[ "$(rdiff "$rd/ok.json" "$rd/swap.json")" = 1 ] && ok "a reordering is RANK-UNSTABLE" || fail "a reordering passed"
res "$rd/err.json" 'Q1|{"isError":true,"error":"down"}'
[ "$(rdiff "$rd/err.json" "$rd/err.json")" = 2 ] && ok "an error answer is refused" || fail "an error answer was ranked"
res "$rd/bad.json" 'Q1|not JSON'
[ "$(rdiff "$rd/bad.json" "$rd/bad.json")" = 2 ] && ok "a non-JSON answer is refused" || fail "a non-JSON answer was ranked"
res "$rd/shape.json" 'Q1|{"index":{}}'
[ "$(rdiff "$rd/shape.json" "$rd/shape.json")" = 2 ] && ok "an answer with neither nodes nor matches is refused" || fail "a shapeless answer was ranked"
echo '{"results":[]}' > "$rd/empty.json"
[ "$(rdiff "$rd/empty.json" "$rd/empty.json")" = 2 ] && ok "an empty result set is refused" || fail "an empty result set passed"
res "$rd/dup.json" "Q1|$n1" "Q1|$n1"
[ "$(rdiff "$rd/dup.json" "$rd/dup.json")" = 2 ] && ok "duplicate question ids are refused" || fail "duplicate question ids passed"
res "$rd/less.json" "Q1|$n1" 'Q2|{"matches":[{"id":"m1"}]}' 'Q3|{"nodes":[]}'
[ "$(rdiff "$rd/less.json" "$rd/ok.json")" = 2 ] && ok "a question only in the second file is refused" || fail "an added question passed"
[ "$(rdiff "$rd/ok.json" "$rd/less.json")" = 2 ] && ok "a question missing from the second file is refused" || fail "a removed question passed"
res "$rd/ids.json" 'Q1|{"nodes":[{"id":"x","body":"1"},{"id":"y","body":"2"}]}'
res "$rd/ids-rev.json" 'Q1|{"nodes":[{"id":"y","body":"2"},{"id":"x","body":"1"}]}'
[ "$(rdiff "$rd/ids.json" "$rd/ids-rev.json")" = 1 ] && ok "an id-only (arm C) reordering is RANK-UNSTABLE" || fail "an id-only reordering passed"
res "$rd/anon.json" 'Q1|{"nodes":[{"body":"1"},{"body":"2"}]}'
[ "$(rdiff "$rd/anon.json" "$rd/anon.json")" = 2 ] && ok "anonymous nodes are refused" || fail "anonymous nodes were ranked"
res "$rd/anonm.json" 'Q1|{"matches":[{"label":"x"}]}'
[ "$(rdiff "$rd/anonm.json" "$rd/anonm.json")" = 2 ] && ok "matches without an id are refused" || fail "anonymous matches were ranked"
rm -rf "$rd"

echo "9. first-hit counts hits@20 only within rank 20"
fh="$(mktemp -d)"
echo '{"questions":[{"id":"R20","expect_any":["needle"]},{"id":"R21","expect_any":["needle"]},{"id":"NONE","expect_any":["needle"]}]}' > "$fh/q.json"
pad() { jq -cn --argjson k "$1" '{nodes: ([range($k) | {name: "hay"}] + [{name: "needle"}])}'; }
res "$fh/r.json" "R20|$(pad 19)" "R21|$(pad 20)" 'NONE|{"nodes":[{"name":"hay"}]}'
got="$("$here/first-hit.sh" "$fh/q.json" "$fh/r.json" | jq -c '{at20, ranks}')"
[ "$got" = '{"at20":1,"ranks":"R20=20 R21=21 NONE=-"}' ] && ok "rank 20 counts, rank 21 and no match do not" || fail "first-hit hits@20: $got"
# code_impact v2 names dependents in a block keyed by the seed's handle (#618):
# a hit there ranks at the seed owning the block, here the second seed.
echo '{"questions":[{"id":"DEP","expect_any":["needle"]},{"id":"FILE","expect_any":["needle"],"grade_relation_files":true},{"id":"NOFILE","expect_any":["needle"]},{"id":"KEY","expect_any":["needle"]},{"id":"ORPHAN","expect_any":["needle"]}]}' > "$fh/q.json"
two='"nodes":[{"name":"hay","handle":"h.a"},{"name":"hay","handle":"h.b"}]'
res "$fh/r.json" \
	"DEP|{$two,\"dependents\":{\"h.b\":{\"entries\":[{\"name\":\"needle\",\"path\":\"x/hay.go\"}]}}}" \
	"FILE|{$two,\"dependents\":{\"h.b\":{\"entries\":[{\"name\":\"hay\",\"path\":\"x/needle.java\"}]}}}" \
	"NOFILE|{$two,\"dependents\":{\"h.b\":{\"entries\":[{\"name\":\"hay\",\"path\":\"x/needle.java\"}]}}}" \
	'KEY|{"nodes":[{"name":"hay","handle":"h.needle"}],"dependents":{"h.needle":{"entries":[{"name":"hay"}]}}}' \
	"ORPHAN|{$two,\"dependents\":{\"h.c\":{\"entries\":[{\"name\":\"needle\"}]}}}"
got="$("$here/first-hit.sh" "$fh/q.json" "$fh/r.json" | jq -r '.ranks')"
[ "$got" = 'DEP=2 FILE=2 NOFILE=- KEY=- ORPHAN=-' ] && ok "dependents rank at their owning seed; file stems only opted in; keys and unowned blocks never" || fail "first-hit dependents ranks: $got"
# An opted-in question still ranks a matching name whose entry has an empty or
# omitted path; a pathless entry once aborted the whole scorecard in jq.
echo '{"questions":[{"id":"EMPTY","expect_any":["needle"],"grade_relation_files":true},{"id":"OMIT","expect_any":["needle"],"grade_relation_files":true}]}' > "$fh/q.json"
res "$fh/r.json" \
	"EMPTY|{$two,\"dependents\":{\"h.b\":{\"entries\":[{\"name\":\"needle\",\"path\":\"\"}]}}}" \
	'OMIT|{"nodes":[{"name":"hay","handle":"h.a"},{"name":"hay","handle":"h.b","relations":{"caller":[{"name":"needle"}]}}]}'
out="$("$here/first-hit.sh" "$fh/q.json" "$fh/r.json" 2>&1)"; st=$?
got="$(jq -r '.ranks' <<<"$out" 2>/dev/null)"
[ "$st" = 0 ] && [ "$got" = 'EMPTY=2 OMIT=2' ] && ok "a pathless dependent or relation still ranks under an opted-in question" || fail "first-hit pathless entries: exit $st, $got"
rm -rf "$fh"

echo "10. compare.sh keeps the OSH and dogfood corpora apart (#598)"
# compare.sh's only identity check is questions_version, so the two sets must
# never share a number: OSH versions are 1000 and up, dogfood below 1000.
dv=$(jq '.version' "$here/questions.json"); ov=$(jq '.version' "$here/questions-osh.json")
[ "$dv" -lt 1000 ] && ok "dogfood set version $dv is below 1000" || fail "dogfood set version $dv is not below 1000"
[ "$ov" -ge 1000 ] && ok "OSH set version $ov is 1000 or above" || fail "OSH set version $ov is below 1000"
cmp_d="$(mktemp -d)"
cp "$here/results/beta15-tier0-osh-B.json" "$here/results/beta10-tier0-osh-B.json" "$cmp_d/"
for f in "$cmp_d"/*.json; do "$here/regrade.sh" "$f" "$here/questions-osh.json" >/dev/null 2>&1 || fail "regrade of $(basename "$f") failed"; done
"$here/compare.sh" "$cmp_d/beta15-tier0-osh-B.json" "$here/results/v4-dogfood-B.json" >/dev/null 2>&1
[ $? -eq 1 ] && ok "a regraded OSH result is refused beside the retained dogfood v4 result" || fail "compare.sh accepted an OSH/dogfood pair"
"$here/compare.sh" "$cmp_d/beta15-tier0-osh-B.json" "$cmp_d/beta10-tier0-osh-B.json" >/dev/null 2>&1
[ $? -eq 0 ] && ok "two OSH results regraded with the current set still compare" || fail "compare.sh refused two OSH results on one set"
rm -rf "$cmp_d"

echo "11. the relationship set keeps its own range, and R03 needs every kind of evidence (#610)"
rv=$(jq '.version' "$here/questions-rel.json")
[ "$rv" -ge 2000 ] && [ "$rv" -lt 3000 ] && ok "relationship set version $rv is in the 2000s" || fail "relationship set version $rv is outside 2000-2999"
r03=$(jq -c '.questions[] | select(.id == "R03")' "$here/questions-rel.json")
r03_grade() { # $@ = relation names in the answer; prints the verdict
	local names; names=$(printf '%s\n' "$@" | jq -R . | jq -cs 'map({name: .})')
	grade "$r03" "{\"nodes\":[{\"name\":\"ManifestPayload\",\"relations\":{\"related\":$names}}]}"
}
dep_ss=marshalManifest; dep_st=TestProductionPayloadRegistryDecodesProductPayloads
adr="ADR-0003: Programmatic Source-Add API § Consequences § What is out of scope for v1"
spec="advertised-surface-coverage Specification § Requirements § Requirement: Published envelopes decode through the bootstrap registry"
agents="SemSource § Architecture § Component pattern"
v=$(r03_grade "$dep_ss" "$dep_st" "$adr" "$spec")
[ "$v" = correct ] && ok "R03 with both dependents, the governing ADR and the governing spec is correct" || fail "R03 complete answer graded $v"
v=$(r03_grade "$dep_ss" "$dep_st")
[ "$v" = miss ] && ok "R03 without any governing doc misses" || fail "R03 code-only graded $v"
v=$(r03_grade "$dep_ss" "$dep_st" "$spec")
[ "$v" = miss ] && ok "R03 without the governing ADR misses" || fail "R03 without the ADR graded $v"
v=$(r03_grade "$dep_ss" "$dep_st" "$adr")
[ "$v" = miss ] && ok "R03 without the governing spec misses" || fail "R03 without the spec graded $v"
v=$(r03_grade "$dep_ss" "$dep_st" "$agents")
[ "$v" = miss ] && ok "R03 with AGENTS.md as its only doc misses" || fail "R03 AGENTS-only graded $v"
v=$(r03_grade "$dep_st" "$adr" "$spec")
[ "$v" = miss ] && ok "R03 without the semsource dependent misses" || fail "R03 without semsource graded $v"
v=$(r03_grade "$dep_ss" "$adr" "$spec")
[ "$v" = miss ] && ok "R03 without the semteams dependent misses" || fail "R03 without semteams graded $v"

echo "12. the inventory grader credits an entry only from its own repository and file (#610)"
key="$here/results/rel-v1/inventory-key.json"
igrade() { # $1 = steps JSON; prints "<way>:<found ids> wrong=<n>" per way, or GRADER-FAILED
	jq -n --argjson steps "$1" --slurpfile key "$key" -f "$here/inventory-grade.jq" 2>/dev/null \
		| jq -r '.ways[] | "\(.way):\([.entries[] | select(.found) | .id] | join(",")) wrong=\(.wrong_assertions | length)"' 2>/dev/null \
		| grep . || echo "GRADER-FAILED"
}
gstep() { jq -cn --arg o "$1" '{way: "grep-gopls", output: $o, bytes: 0, latency_ms: 0}'; }
mstep() { jq -cn --arg o "$1" '{way: "semsource", output: $o, bytes: 0, latency_ms: 0}'; }
ss=github-com-c360studio-semsource
got=$(igrade "[$(gstep "$ss/AGENTS.md:112:References: \`graph/event_payload.go\`, \`processor/source-manifest/payload_registry.go\`")]" | grep '^grep-gopls')
case "$got" in *K3*|GRADER-FAILED|"") fail "a Markdown line naming the registry file earned K3 ($got)" ;; *) ok "a Markdown line naming the registry file does not earn K3" ;; esac
got=$(igrade "[$(gstep "$ss/README.md:18:the source manifest")]" | grep '^grep-gopls')
case "$got" in *K3*|GRADER-FAILED|"") fail "another file's line inside K3's span earned K3 ($got)" ;; *) ok "a line in another file of the same repository does not earn an entry" ;; esac
got=$(igrade "[$(gstep "$ss/processor/source-manifest/payload_registry.go:18:38-53")]" | grep '^grep-gopls')
case "$got" in *K3*) ok "a gopls location inside RegisterPayloads earns K3" ;; *) fail "a gopls location inside RegisterPayloads did not earn K3 ($got)" ;; esac
got=$(igrade "[$(gstep "github-com-c360studio-semteams/cmd/semteams/semsource/payload.go:30:	_ message.Payload = (*ManifestPayload)(nil)")]" | grep '^grep-gopls')
case "$got" in *K5*|GRADER-FAILED|"") fail "a line outside the copy's RegisterPayloads earned K5 ($got)" ;; *) ok "a line outside an entry's span does not earn it" ;; esac
got=$(igrade "[$(gstep "github-com-c360studio-semengine/AGENTS.md:94:manifest/status/predicate broadcasts")]" | grep '^grep-gopls')
case "$got" in *D4*|GRADER-FAILED|"") fail "another repository's AGENTS.md earned D4 ($got)" ;; *) ok "another repository's AGENTS.md does not earn D4 (grep)" ;; esac
got=$(igrade "[$(mstep '{"nodes":[{"kind":"passage","repository":"github-com-c360studio-semteams","path":"AGENTS.md","name":"SemSource § Architecture"}]}')]" | grep '^semsource')
case "$got" in *D4*|GRADER-FAILED|"") fail "another repository's AGENTS.md passage earned D4 ($got)" ;; *) ok "another repository's AGENTS.md does not earn D4 (SemSource)" ;; esac
got=$(igrade "[$(mstep '{"nodes":[{"kind":"passage","repository":"github-com-c360studio-semsource","path":"docs/adr/0003-programmatic-source-add-api.md","name":"ADR-0003: Programmatic Source-Add API § References"}]}')]" | grep '^semsource')
case "$got" in *D6*|GRADER-FAILED|"") fail "an unrelated section of ADR-0003 earned D6 ($got)" ;; *) ok "an unrelated section of the right ADR does not earn D6" ;; esac
got=$(igrade "[$(mstep '{"nodes":[{"kind":"passage","repository":"github-com-c360studio-semsource","path":"docs/adr/0003-programmatic-source-add-api.md","name":"ADR-0003: Programmatic Source-Add API § Consequences § What is out of scope for v1"}]}')]" | grep '^semsource')
case "$got" in *D6*) ok "the governing section of ADR-0003 earns D6" ;; *) fail "the governing section of ADR-0003 did not earn D6 ($got)" ;; esac
# D2's lines 51-55 sit in ADR-0001's "Consequences" passage: the splitter keeps
# its two short subsections in it, so no passage is named after them (#672).
adr1="ADR-0001: WebSocket Output Exports ENTITY_STATES via KV Watch (Amended from Raw GRAPH Stream)"
got=$(igrade "[$(mstep "$(jq -cn --arg n "$adr1 § Consequences" '{nodes:[{kind:"passage",repository:"github-com-c360studio-semsource",path:"docs/adr/0001-websocket-exports-raw-entities.md",name:$n}]}')")]" | grep '^semsource')
case "$got" in *D2*) ok "the passage holding ADR-0001's consumer impact earns D2" ;; *) fail "ADR-0001's Consequences passage did not earn D2 ($got)" ;; esac
got=$(igrade "[$(mstep "$(jq -cn --arg n "$adr1 § Related Files" '{nodes:[{kind:"passage",repository:"github-com-c360studio-semsource",path:"docs/adr/0001-websocket-exports-raw-entities.md",name:$n}]}')")]" | grep '^semsource')
case "$got" in *D2*|GRADER-FAILED|"") fail "an unrelated section of ADR-0001 earned D2 ($got)" ;; *) ok "an unrelated section of ADR-0001 does not earn D2" ;; esac
seed="c360.p.$ss.golang.struct.processor-source-manifest-payloads-go-ManifestPayload"
node=$(jq -cn --arg h "$seed" --arg r "$ss" '{handle: $h, name: "ManifestPayload", repository: $r, path: "processor/source-manifest/payloads.go", lines: [15, 19]}')
answer=$(jq -cn --argjson n "$node" --arg s "$seed" '{nodes: [$n], dependents: {($s): {entries: [], total: 0, complete: true}}}')
got=$(igrade "[$(mstep "$answer")]" | grep '^semsource')
case "$got" in *wrong=1) ok "an empty dependents list claiming complete is one wrong assertion" ;; *) fail "empty complete dependents not counted as wrong ($got)" ;; esac
answer=$(jq -cn --argjson n "$node" --arg s "$seed" '{nodes: [$n], dependents: {($s): {entries: [], total: 0, complete: false}}}')
got=$(igrade "[$(mstep "$answer")]" | grep '^semsource')
case "$got" in *wrong=0) ok "an empty dependents list that admits it is incomplete asserts nothing" ;; *) fail "incomplete dependents counted as wrong ($got)" ;; esac
# A healthy first page of a two-entry list: K1 here, K3 on the next page.
k1='{"name":"marshalManifest","path":"processor/source-manifest/component.go","line":221,"repository":"github-com-c360studio-semsource"}'
answer=$(jq -cn --argjson n "$node" --arg s "$seed" --argjson e "$k1" '{nodes: [$n], dependents: {($s): {entries: [$e], total: 2, offset: 0, next_offset: 1, complete: true}}}')
got=$(igrade "[$(mstep "$answer")]" | grep '^semsource')
case "$got" in *K1*wrong=0) ok "a page with a successor asserts nothing about the next page" ;; *) fail "a nonfinal page counted as a wrong assertion or lost K1 ($got)" ;; esac
answer=$(jq -cn --argjson n "$node" --arg s "$seed" --argjson e "$k1" '{nodes: [$n], dependents: {($s): {entries: [$e], total: 2, offset: 1, complete: true}}}')
got=$(igrade "[$(mstep "$answer")]" | grep '^semsource')
case "$got" in *wrong=0) ok "a page starting past offset 0 asserts nothing about earlier entries" ;; *) fail "a later page counted as a wrong assertion ($got)" ;; esac
answer=$(jq -cn --argjson n "$node" --arg s "$seed" --argjson e "$k1" '{nodes: [$n], dependents: {($s): {entries: [$e], total: 2, complete: true}}}')
got=$(igrade "[$(mstep "$answer")]" | grep '^semsource')
case "$got" in *wrong=0) ok "a page holding fewer entries than its total asserts nothing about the rest" ;; *) fail "a short page counted as a wrong assertion ($got)" ;; esac
# The real reply for the containing file: a bodyless file node spanning both methods, naming neither.
filenode='{"nodes":[{"kind":"file","name":"component.go","path":"processor/source-manifest/component.go","lines":[1,1034],"repository":"github-com-c360studio-semsource","relations":{}}]}'
got=$(igrade "[$(mstep "$filenode")]" | grep '^semsource')
case "$got" in *K1*|*K2*|GRADER-FAILED|"") fail "a containing file node earned K1 or K2 ($got)" ;; *) ok "a containing file node that names neither method earns neither" ;; esac
answer=$(jq -cn --argjson e "$k1" '{nodes: [], dependents: {x: {entries: [$e], total: 1, complete: true}}}')
got=$(igrade "[$(mstep "$answer")]" | grep '^semsource')
case "$got" in *K1*) ok "a dependent named as the symbol in its file earns the entry" ;; *) fail "a named dependent did not earn K1 ($got)" ;; esac
got=$(igrade "[$(mstep '{"nodes":[{"kind":"passage","repository":"github-com-c360studio-semengine","path":"docs/adr/066-honest-graph-index-readiness.md","name":"ADR-066 § Open questions"}]}')]" | grep '^semsource')
case "$got" in *wrong=0) ok "an unrelated search hit is not a wrong assertion" ;; *) fail "an unrelated hit counted as wrong ($got)" ;; esac
# A seed binds by repository, path and name (#669): two same-named constants
# in one repository, and a seed whose dependents live in other repositories.
key="$here/results/rel-v1/inventory-key-I04.json"
st=github-com-c360studio-semteams
blk() { # $1 handle, $2 path, $3 seed name, $4 seed repo, $5 entries JSON
	jq -cn --arg h "$1" --arg p "$2" --arg n "$3" --arg r "$4" --argjson e "$5" \
		'{nodes: [{handle: $h, name: $n, repository: $r, path: $p}], dependents: {($h): {entries: $e, total: ($e | length), complete: true}}}'
}
c=$(blk chain cmd/semteams/chain/entity_reader.go DefaultGraphQueryEntitySubject $st \
	"[{\"name\":\"NewNATSEntityReader\",\"path\":\"cmd/semteams/chain/entity_reader.go\",\"repository\":\"$st\"}]")
p=$(blk pause cmd/semteams/chainpause/decision_handler.go DefaultGraphQueryEntitySubject $st \
	"[{\"name\":\"NewNATSPauseDataReader\",\"path\":\"cmd/semteams/chainpause/decision_handler.go\",\"repository\":\"$st\"}]")
got=$(igrade "[$(mstep "$c"),$(mstep "$p")]" | grep '^semsource')
case "$got" in *E8*E11*wrong=0) ok "each of two same-named constants' whole lists, holding its own reader, asserts nothing wrong" ;; *) fail "same-named seeds charged each other's dependents ($got)" ;; esac
key="$here/results/rel-v1/inventory-key-I05.json"
w=$(blk nbm message/base_message.go NewBaseMessage github-com-c360studio-semengine \
	'[{"name":"write","path":"storage/objectstore/write.go","repository":"github-com-c360studio-semengine"}]')
got=$(igrade "[$(mstep "$w")]" | grep '^semsource')
case "$got" in *wrong=1) ok "a whole list missing the seed's dependents in another repository is one wrong assertion" ;; *) fail "cross-repository dependents not checked ($got)" ;; esac
key="$here/results/rel-v1/inventory-key.json"

echo "13. an inventory measurement scores only a whole, ready, undeferred reply (#610)"
. "$here/inventory-lib.sh"
td=$(mktemp -d)
frame() { # $1 = the tool's text result (a JSON string): one SSE data frame
	jq -cn --arg t "$1" '{jsonrpc: "2.0", id: 9, result: {content: [{type: "text", text: $t}]}}' | sed 's/^/data: /'
}
classify() { # $1 = raw body, $2 = curl exit; prints the verdict
	printf '%s\n' "$1" >"$td/raw"; classify_reply "$td/raw" "$2" "$td/out"
}
v=$(classify "$(frame '{"nodes":[],"contract_version":"2","truncated":false}')" 0)
[ "$v" = ok ] && ok "a genuine empty answer is a measurement" || fail "a genuine empty answer classified '$v'"
v=$(classify "$(frame '{"nodes":[],"contract_version":"2","deferred":true,"defer_reason":"index_not_ready"}')" 0)
[ "$v" = "deferred: index_not_ready" ] && ok "a deferred reply is not a measurement" || fail "a deferred reply classified '$v'"
v=$(classify "$(frame '{"nodes":[{"name":"x"}]}')"$'\n''data: {"jsonrpc":"2.0","id":9,"result":' 0)
case "$v" in ok) fail "a valid frame followed by a malformed one classified ok" ;; *) ok "a valid frame followed by a malformed one is not a measurement ($v)" ;; esac
v=$(classify 'data: {"jsonrpc":"2.0","id":9,"result":' 0)
[ "$v" = "malformed MCP data frame" ] && ok "a lone malformed frame is not a measurement" || fail "a malformed frame classified '$v'"
v=$(classify 'data: {"jsonrpc":"2.0","id":9,"result":{"isError":true,"content":[{"type":"text","text":"bad query"}]}}' 0)
case "$v" in "tool error: bad query") ok "a tool error is not a measurement" ;; *) fail "a tool error classified '$v'" ;; esac
v=$(classify 'data: {"jsonrpc":"2.0","id":9,"error":{"code":-32602,"message":"invalid params"}}' 0)
case "$v" in "json-rpc error: invalid params") ok "a JSON-RPC error is not a measurement" ;; *) fail "a JSON-RPC error classified '$v'" ;; esac
v=$(classify 'event: ping' 0)
[ "$v" = "expected one MCP data frame, got 0" ] && ok "a reply with no data frame is not a measurement" || fail "no frame classified '$v'"
v=$(classify "$(frame '{"nodes":[]}')" 28)
[ "$v" = "transport failure: curl exit 28" ] && ok "a transport failure is not a measurement, whatever arrived" || fail "curl exit 28 classified '$v'"
v=$(stack_ready '{"phase":"ready","index":{"ready":true},"embedding":{"ready":false,"state":"catching_up"}}')
[ "$v" = false ] && ok "a catching-up semantic index is not ready" || fail "a catching-up embedding read as ready"
v=$(stack_ready '{"phase":"ready","index":{"ready":true},"embedding":{"ready":false,"state":"disabled"}}')
[ "$v" = true ] && ok "a disabled semantic index is settled" || fail "a disabled embedding read as not ready"
v=$(stack_ready '{"phase":"ready","index":{"ready":false},"embedding":{"ready":true}}')
[ "$v" = false ] && ok "a building name index is not ready" || fail "a building index read as ready"
v=$(stack_ready '{"phase":"ready","index":{"ready":true},"embedding":{"ready":true},"doc_links":{"available":true,"state":"pending"}}')
[ "$v" = false ] && ok "doc links still pending are not ready" || fail "pending doc links read as ready"
v=$(stack_ready '{"phase":"ready","index":{"ready":true},"embedding":{"ready":true},"doc_links":{"available":true,"state":"gave_up"}}')
[ "$v" = false ] && ok "doc links that gave up are not ready" || fail "gave_up doc links read as ready"
v=$(stack_ready '{"phase":"ready","index":{"ready":true},"embedding":{"ready":true},"doc_links":{"available":false,"reason":"x"}}')
[ "$v" = false ] && ok "an unanswered doc_links is not ready" || fail "unavailable doc links read as ready"
v=$(stack_ready '{"phase":"ready","index":{"ready":true},"embedding":{"ready":true},"doc_links":{"available":true,"state":"reconciled"}}')
[ "$v" = true ] && ok "reconciled doc links are settled" || fail "reconciled doc links read as not ready"
v=$(stack_ready '{"phase":"ready","index":{"ready":true},"embedding":{"ready":true},"doc_links":{"available":true,"state":"none_requested"}}')
[ "$v" = true ] && ok "none_requested doc links are settled" || fail "none_requested doc links read as not ready"
gate='[(.phase == "ready"), (.index.ready == true), (.embedding.ready == true or .embedding.state == "disabled"), (.doc_links == null or .doc_links.state == "reconciled" or .doc_links.state == "none_requested")] | all'
grep -qF -- "$gate" "$here/run.sh" && grep -qF -- "$gate" "$here/inventory-lib.sh" \
	&& ok "inventory.sh's readiness gate is run.sh's" || fail "the readiness gates of run.sh and inventory-lib.sh differ"
rm -rf "$td"

echo "14. the inventory reads a question set, and the total is scored only whole (#668)"
# Needs no stack: refusals happen before any network call (the port is closed),
# and the beta.17 reproduction regrades that result's committed outputs.
set14="$here/inventory-rel.json"
b17="$here/results/rel-v1-beta17-inventory.json"
td=$(mktemp -d)
pins=$(validate_set "$set14" "$here")
[ "$(jq -c 'keys' <<<"$pins" 2>/dev/null)" = '["github-com-c360studio-semengine","github-com-c360studio-semsource","github-com-c360studio-semteams"]' ] \
	&& ok "the committed set is measurable and names the three corpus pins" || fail "the committed set did not validate: $pins"
jq '.questions += [.questions[0]]' "$set14" >"$td/dup.json"
why=$(validate_set "$td/dup.json" "$here"); [ "$why" = "duplicate question ids: I01" ] \
	&& ok "a duplicate question id refuses" || fail "a duplicate id gave: $why"
jq '.questions[0].key = "results/rel-v1/no-such-key.json"' "$set14" >"$td/nokey.json"
why=$(validate_set "$td/nokey.json" "$here"); [ "$why" = "key results/rel-v1/no-such-key.json does not exist" ] \
	&& ok "a missing key refuses" || fail "a missing key gave: $why"
# A way with nothing to run would score a miss it never measured; a blank step
# or tool measures nothing either. Each must refuse.
for c in 'grep_gopls = []|no grep_gopls step' 'semsource = []|no semsource call' 'grep_gopls[0].cmd = "  "|non-blank cmd' \
	'grep_gopls[0].allow = []|non-empty allow list' 'grep_gopls[0].allow = [1.5]|non-empty allow list' \
	'semsource[0].tool = ""|tool name' 'semsource[0].tool = "a\"b"|tool name' 'semsource[0].args = "q"|args object' \
	'id = " "|has no id' 'key = ""|names no key'; do
	jq ".questions[0].${c%%|*}" "$set14" >"$td/bad.json"
	why=$(validate_set "$td/bad.json" "$here")
	case "$?:$why" in 1:*"${c#*|}"*) ok "a set with .${c%%|*} refuses ($why)" ;; *) fail "a set with .${c%%|*} gave: $why" ;; esac
done
# Malformed pins shared by every key (so the mixed-pins check cannot see them)
# must refuse too: otherwise both head checks loop zero times.
mkdir -p "$td/results"
k1="$here/results/rel-v1/inventory-key.json"
for c in 'empty file|:' 'two documents|cat "$k1" "$k1"' 'pins []|jq ".pins = []" "$k1"' 'pins {}|jq ".pins = {}" "$k1"' \
	'pins "x"|jq ".pins = \"x\"" "$k1"' 'no pins|jq "del(.pins)" "$k1"' 'blank repository|jq ".pins |= with_entries(if .key == \"github-com-c360studio-semteams\" then .key = \"\" else . end)" "$k1"' \
	'escaping repository|jq ".pins |= with_entries(if .key == \"github-com-c360studio-semteams\" then .key = \"..\" else . end)" "$k1"' 'short commit|jq ".pins |= map_values(.[0:7])" "$k1"' \
	'numeric commit|jq ".pins |= map_values(1)" "$k1"'; do
	eval "${c#*|}" >"$td/results/k.json"
	jq '.questions[0].key = "results/k.json"' "$set14" >"$td/kset.json"
	why=$(validate_set "$td/kset.json" "$td")
	case "$?:$why" in 1:*"pins map repository directory names to full commits"*) ok "a key with ${c%%|*} refuses" ;; *) fail "a key with ${c%%|*} gave: $why" ;; esac
done
jq '.pins["github-com-c360studio-semteams"] = "0000000000000000000000000000000000000000"' "$here/results/rel-v1/inventory-key.json" >"$td/results/other-pins.json"
cp "$here/results/rel-v1/inventory-key.json" "$td/results/key.json"
jq '.questions = [.questions[0] | .key = "results/key.json"] | .questions += [.questions[0] | .id = "I99" | .key = "results/other-pins.json"]' "$set14" >"$td/pins.json"
why=$(validate_set "$td/pins.json" "$td"); [ "$why" = "key results/other-pins.json is written against other pins than the set's first key" ] \
	&& ok "keys written against different pins refuse" || fail "mixed pins gave: $why"
# End-to-end refusals run a private copy of the runner, so nothing in the real
# results directory is read, written or removed. The port is closed: a refusal
# that names the set or the pins happened before the status request, which
# would refuse with "no status" instead. A sentinel already at the output path
# must survive unchanged, and a refused run must write no result.
sc="$td/sc"; mkdir -p "$sc/results/rel-v1"
cp "$here/inventory.sh" "$here/inventory-lib.sh" "$here/inventory-grade.jq" "$here/timing.sh" "$here/inventory-rel.json" "$sc/"
cp "$here"/results/rel-v1/inventory-key*.json "$sc/results/rel-v1/"
echo sentinel >"$sc/results/kept.json"; kept=$(shasum -a 256 <"$sc/results/kept.json")
inv() { SEMSOURCE_HOST=127.0.0.1 SEMSOURCE_HTTP_PORT=1 "$sc/inventory.sh" "$@" >"$td/stdout" 2>"$td/stderr"; }
written() { # $1 = label; ok when the refused run left no result and the sentinel intact
	[ ! -e "$sc/results/$1.json" ] && [ "$(shasum -a 256 <"$sc/results/kept.json")" = "$kept" ]
}
inv "$td" kept "$td/dup.json"; st=$?
[ "$st" = 2 ] && grep -qF "duplicate question ids" "$td/stderr" && ok "inventory.sh refuses a malformed set (exit 2)" || fail "malformed set: exit $st, $(cat "$td/stderr")"
[ "$(shasum -a 256 <"$sc/results/kept.json")" = "$kept" ] && ok "a refused run leaves an existing result at its path unchanged" || fail "a refused run changed an existing result"
jq '.questions[0].semsource = []' "$set14" >"$td/noway.json"
inv "$td" t14-noway "$td/noway.json"; st=$?
[ "$st" = 2 ] && grep -qF "no semsource call" "$td/stderr" && written t14-noway && ok "inventory.sh refuses a question missing a way (exit 2), writing nothing" || fail "missing way: exit $st, $(cat "$td/stderr")"
jq '.questions[0].key = "results/k.json"' "$set14" >"$td/kset.json"
jq '.pins = []' "$k1" >"$sc/results/k.json"
inv "$td" t14-pins "$td/kset.json"; st=$?
[ "$st" = 2 ] && grep -qF "full commits" "$td/stderr" && written t14-pins && ok "inventory.sh refuses array pins (exit 2) before the stack, writing nothing" || fail "array pins: exit $st, $(cat "$td/stderr")"
# A corpus whose checkouts are real git repositories, but not at the keys' pins.
for r in github-com-c360studio-semengine github-com-c360studio-semsource github-com-c360studio-semteams; do
	git init -q "$td/corpus/$r" && git -C "$td/corpus/$r" -c user.name=t -c user.email=t@t commit -q --allow-empty -m t
done
inv "$td/corpus" t14-unpinned; st=$?
[ "$st" = 2 ] && grep -qF "the keys are written against" "$td/stderr" && written t14-unpinned \
	&& ok "inventory.sh refuses a corpus not at the keys' pins (exit 2), writing nothing" || fail "unpinned corpus: exit $st, $(cat "$td/stderr")"
# The existing question, moved into the set, is the one beta.17 measured, apart
# from set 2003's doc step asking for 40 headings (#713), which beta.17 did not,
# and set 2005's three calls appended after beta.17's (#724): ManifestType's
# code_impact and code_context, and a second doc question. The expectation adds
# that limit to beta.17's doc_context call alone and appends exactly those three
# calls, so any other changed, dropped or reordered call still fails.
got=$(jq -r '.questions[0] | (.grep_gopls[].cmd), (.semsource[] | "\(.tool) \(.args | tojson)")' "$set14" | while IFS= read -r c; do render_cmd "$c"; echo; done)
want=$(jq -r '.steps[].command | if startswith("doc_context ") then "doc_context " + (.[12:] | fromjson | .limit = 40 | tojson) else . end' "$b17"; cat <<'W'
code_impact {"query":"ManifestType"}
code_context {"query":"ManifestType"}
doc_context {"query":"which ADRs decide when the semsource source manifest is published","limit":40}
W
)
[ "$got" = "$want" ] && ok "I01's commands and calls, as recorded, are beta.17's plus the doc step's limit 40 and set 2005's three calls" || fail "I01's steps differ from beta.17's plus set 2005's"
# Every doc step of I01-I03 asks for 40 headings (#713, design D6 A); I01 has two.
jq -e '[.questions[] | select(.id == "I01" or .id == "I02" or .id == "I03") | .semsource[] | select(.tool == "doc_context") | .args.limit] == [40, 40, 40, 40]' "$set14" >/dev/null \
	&& ok "I01-I03's doc steps each ask for limit 40" || fail "I01-I03's doc steps do not each ask for limit 40"
q1=$(jq -c '.questions[0] | del(.grep_gopls, .semsource)' "$set14")
steps17=$(jq -c '.steps' "$b17")
grade_question "$q1" "$steps17" "$here/$(jq -r .key <<<"$q1")" "$here/inventory-grade.jq" >"$td/q.jsonl"
total=$(total_of <"$td/q.jsonl")
[ "$(headline_of "$total")" = '[{"way":"grep-gopls","found":11,"of":11,"wrong_assertions":0},{"way":"semsource","found":2,"of":11,"wrong_assertions":2}]' ] \
	&& ok "beta.17's outputs regraded through the set: grep-gopls 11/11, 0 wrong; semsource 2/11, 2 wrong" || fail "beta.17 regrade headline: $(headline_of "$total")"
[ "$(jq -c '[.ways[] | {way, missed, wrong: (.wrong_assertions | map(.missing))}]' "$td/q.jsonl")" = "$(jq -c '[.ways[] | {way, missed, wrong: (.wrong_assertions | map(.missing))}]' "$b17")" ] \
	&& ok "the regrade misses and asserts wrongly on beta.17's exact entries" || fail "the regrade's entries differ from beta.17's"
# A failed step makes its question unscorable, and the total with it, while
# another question in the run is still graded.
bad=$(jq -c '.[0].ok = false | .[0].error = "exit 2: gopls failed"' <<<"$steps17")
grade_question "$(jq -c '.id = "I02"' <<<"$q1")" "$bad" "$here/$(jq -r .key <<<"$q1")" "$here/inventory-grade.jq" >>"$td/q.jsonl"
[ "$(jq -sc '[.[] | {id, status, graded: (.ways != null)}]' "$td/q.jsonl")" = '[{"id":"I01","status":"scored","graded":true},{"id":"I02","status":"unscorable","graded":false}]' ] \
	&& ok "a question with a failed step is unscorable and ungraded; its neighbour is still graded" || fail "per-question status: $(jq -sc '[.[] | {id, status}]' "$td/q.jsonl")"
total=$(total_of <"$td/q.jsonl")
[ "$(jq -c '{status, unscorable, ways}' <<<"$total")" = '{"status":"unscorable","unscorable":["I02"],"ways":null}' ] && [ "$(headline_of "$total")" = null ] \
	&& ok "one unscorable question makes the total and the headline unscorable" || fail "partial total: $total"
# Two scored questions sum, with wrong assertions counted.
head -1 "$td/q.jsonl" >"$td/q2.jsonl"; head -1 "$td/q.jsonl" | jq -c '.id = "I02"' >>"$td/q2.jsonl"
[ "$(headline_of "$(total_of <"$td/q2.jsonl")")" = '[{"way":"grep-gopls","found":22,"of":22,"wrong_assertions":0},{"way":"semsource","found":4,"of":22,"wrong_assertions":4}]' ] \
	&& ok "scored questions sum into the total" || fail "two-question total: $(headline_of "$(total_of <"$td/q2.jsonl")")"
rm -rf "$td"

echo "15. compare.sh fails on a materially slower question, and the inventory times three passes (#734)"
td=$(mktemp -d)
r17="$here/results/rel-v1-beta17-B.json"; r18="$here/results/rel-v1-beta18-B.json"
# cmp <want-exit> <description> <args...>: output goes to $td/out.
cmp() {
	local want="$1" what="$2" st; shift 2
	"$here/compare.sh" "$@" >"$td/out" 2>&1; st=$?
	[ "$st" = "$want" ] && ok "$what (exit $want)" || fail "$what: exit $st, want $want: $(tail -5 "$td/out")"
}
has() { grep -qF -- "$1" "$td/out" && ok "  prints: $1" || fail "  does not print: $1"; }
slow_rows() { sed -n 's/^    SLOW \([^ :]*\).*/\1/p' "$td/out" | tr '\n' ' '; }
cmp 3 "beta.17 to beta.18 relationship fails" "$r17" "$r18"
[ "$(slow_rows)" = "R01 R02 " ] && ok "  names exactly R01 and R02" || fail "  named: $(slow_rows)"
has "SLOW R01 code_impact: 2633 -> 4950 ms"
has "SLOW R02 code_impact: 1186 -> 7057 ms"
has "session-fixed schema overhead"
cmp 0 "beta.17 to beta.18 dogfood passes" "$here/results/beta17-tier0-dogfood-B.json" "$here/results/beta18-tier0-dogfood-B.json"
has "36 judged, 0 materially slower"
# res <file> <id=samples>...: a minimal result on the Intel mini.
res() {
	local f="$1" a; shift
	for a in "$@"; do jq -nc --arg id "${a%%=*}" --argjson s "${a#*=}" \
		'{id: $id, band: "b", tool: "t", verdict: "correct", context_bytes: 1, latency_ms: $s[0], latency_samples: $s}'; done \
		| jq -s --arg l "$(basename "$f" .json)" '{label: $l, arm: "B", questions_version: 1, host: {arch: "x86_64", os: "Darwin"},
			score: length, total: length, results: .}' >"$f"
}
# The boundaries by hand: 1000 ms fails at 1500 (1.5 times, and 500 more) and
# not at 1499. 2000 ms needs 3000 (1.5 times) although 2500 is 500 more; 100 ms
# needs 600 (500 more) although 150 is 1.5 times.
res "$td/a.json" 'X=[1000,1000,1000]' 'Y=[2000,2000,2000]' 'Z=[100,100,100]'
res "$td/b.json" 'X=[1499,1499,1499]' 'Y=[2999,2999,2999]' 'Z=[599,599,599]'
cmp 0 "just under each threshold passes" "$td/a.json" "$td/b.json"
res "$td/b.json" 'X=[1500,1500,1500]' 'Y=[3000,3000,3000]' 'Z=[600,600,600]'
cmp 3 "at each threshold fails" "$td/a.json" "$td/b.json"
[ "$(slow_rows)" = "X Y Z " ] && ok "  names all three" || fail "  named: $(slow_rows)"
res "$td/c.json" 'X=[9000,1000,1000]' 'Y=[2000,2000,2000]' 'Z=[100,100,100]'
cmp 0 "one slow first sample passes" "$td/a.json" "$td/c.json"
cmp 3 "every later file is judged against the first" "$td/a.json" "$td/c.json" "$td/b.json"
cmp 0 "a faster run passes" "$td/b.json" "$td/a.json"
# Acceptance names one question and a reason, and never covers another.
cmp 3 "accepting one slow question leaves the other failing" --accept-latency 'R01=#730, known' "$r17" "$r18"
has "accepted R01 code_impact: 2633 -> 4950 ms — #730, known"
[ "$(slow_rows)" = "R02 " ] && ok "  only R02 still fails" || fail "  still failing: $(slow_rows)"
cmp 0 "accepting both passes" --accept-latency 'R01=a=b' --accept-latency 'R02=why' "$r17" "$r18"
has "— a=b"
for bad in 'R01=' 'R01=  ' 'R01' '=why' '=a=b' ' =a=b'; do cmp 1 "accepting '$bad' is refused" --accept-latency "$bad" "$r17" "$r18"; done
cmp 1 "accepting a question that is not slow is refused" --accept-latency 'R03=why' "$r17" "$r18"
cmp 1 "an empty question is refused even where nothing is slow" --accept-latency '=a=b' "$r17" "$r17"
cmp 1 "accepting a question twice is refused" --accept-latency 'R01=a' --accept-latency 'R01=b' "$r17" "$r18"
# What is not judged says why, and does not fail. b.json is slow on every row.
for c in '.host.arch = "arm64"|different machines (x86_64/Darwin and arm64/Darwin)' '.host.os = "Linux"|different machines (x86_64/Darwin and x86_64/Linux)' \
	'del(.host)|a machine is not recorded' '.arm = "A"|different arms (B and A)' \
	'.results |= map(.latency_samples |= .[:2])|fewer than three samples: X Y Z' \
	'.results |= map(del(.latency_samples))|fewer than three samples: X Y Z' \
	'.results |= map(.id = "N" + .id)|in one file only: X Y Z NX NY NZ'; do
	jq "${c%|*}" "$td/b.json" >"$td/n.json"
	cmp 0 "not judged: ${c##*|}" "$td/a.json" "$td/n.json"
	has "latency not judged"; has "${c##*|}"
done
# The inventory: matching ways, the same rule; the committed ones have one sample.
i17="$here/results/rel-v1-beta17-inventory-set2002.json"
cmp 0 "inventories with one sample are not judged" "$i17" "$here/results/rel-v1-beta17-inventory-set2002-settled.json"
has "latency not judged, fewer than three samples: I01/grep-gopls I01/semsource"
has "9/52  6 wrong"
cmp 0 "the inventories from before sets still compare" "$here/results/rel-v1-inventory.json" "$here/results/rel-v1-beta17-inventory.json"
has "fewer than three samples: I01/grep-gopls I01/semsource"
jq '.questions[].ways[] |= (.latency_samples = [1000, 1000, 1000])' "$i17" >"$td/i1.json"
jq '(.questions[] | select(.id == "I02") | .ways[] | select(.way == "semsource") | .latency_samples) = [1500, 100, 1500]' "$td/i1.json" >"$td/i2.json"
cmp 3 "a slow inventory way fails" "$td/i1.json" "$td/i2.json"
[ "$(slow_rows)" = "I02/semsource " ] && ok "  names only I02/semsource" || fail "  named: $(slow_rows)"
cmp 0 "a slow inventory way is accepted by question and way" --accept-latency 'I02/semsource=why' "$td/i1.json" "$td/i2.json"
cmp 1 "an inventory beside a band result on one version is refused" "$here/results/rel-v1-beta17-inventory.json" "$r17"
# A set is the workload it recorded, not its file name: rel-713 ran set 2002
# from a file of another name, and two external sets can share a name.
cmp 0 "one set run under two file names compares" "$here/results/rel-712-inventory-set2002.json" "$here/results/rel-713-inventory-set2002.json"
has "0 judged, 0 materially slower"; has "fewer than three samples: I01/grep-gopls I01/semsource"
for c in '.set_label = "other"' '.questions[0].question = "other"' '.questions[0].key = "other"' '.questions[0].id = "I99"' \
	'.questions[0].steps[0].command = "other"' '.questions |= .[1:]' '.local_heads["github-com-c360studio-semteams"] = "0"'; do
	jq "$c" "$td/i2.json" >"$td/i3.json"
	cmp 1 "an inventory with $c is another set, under one name and version" "$td/i1.json" "$td/i3.json"
done
jq '.questions_version = 2003' "$td/i1.json" >"$td/i3.json"
cmp 1 "another inventory version is refused" "$td/i1.json" "$td/i3.json"
# A question that failed in both files stays in the report.
jq '.questions[0] |= (.status = "unscorable" | .ways = null)' "$td/i1.json" >"$td/i4.json"
cmp 0 "a question unscorable in both inventories is reported" "$td/i4.json" "$td/i4.json"
has "10 judged, 0 materially slower"; has "fewer than three samples: I01/grep-gopls I01/semsource"

# inventory.sh end to end, on a private copy with a stub gopls and a stub MCP
# server. The stub's first answer names the key's symbol and later ones name
# nothing, so a graded or charged repeat would change found, calls and bytes.
sc="$td/sc"; repo="$td/corpus/github-com-t-r1"; mkdir -p "$sc/results" "$repo"
cp "$here/inventory.sh" "$here/inventory-lib.sh" "$here/inventory-grade.jq" "$here/timing.sh" "$sc/"
printf 'module example.com/r1\n\ngo 1.21\n' >"$repo/go.mod"
printf 'package r1\n\nfunc Sym() {}\n' >"$repo/a.go"
git init -q "$repo" && git -C "$repo" add . && git -C "$repo" -c user.name=t -c user.email=t@t commit -q -m t
pin=$(git -C "$repo" rev-parse HEAD)
jq -n --arg p "$pin" '{pins: {"github-com-t-r1": $p}, entries: [{id: "E1", kind: "code", repo: "github-com-t-r1", path: "a.go", symbol: "Sym", lines: [[3, 3]]}]}' >"$sc/results/key.json"
jq -n '{label: "t", version: 9001, questions: [{id: "Q1", question: "q", key: "results/key.json",
	grep_gopls: [{cmd: "grep -rn Sym github-com-t-r1", allow: [0, 1]}], semsource: [{tool: "code_search", args: {query: "Sym"}}]}]}' >"$sc/set.json"
printf '#!/bin/sh\necho stub-gopls\n' >"$td/gopls"; chmod +x "$td/gopls"
cat >"$td/stub.py" <<'PY'
import http.server, json, sys
pin, fail_from, portfile = sys.argv[1], int(sys.argv[2]), sys.argv[3]
calls = 0
class H(http.server.BaseHTTPRequestHandler):
    def log_message(self, *a): pass
    def send(self, body, kind):
        self.send_response(200)
        self.send_header("Content-Type", kind)
        self.send_header("Mcp-Session-Id", "s1")
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)
    def do_GET(self):
        self.send(json.dumps({"phase": "ready", "index": {"ready": True}, "embedding": {"state": "disabled"}, "total_entities": 1,
            "sources": [{"source_type": "git", "instance_name": "git-source-github-com-t-r1", "head_commit": pin}]}).encode(), "application/json")
    def do_POST(self):
        global calls
        req = json.loads(self.rfile.read(int(self.headers["Content-Length"])))
        res = {}
        if req["method"] == "tools/call":
            calls += 1
            nodes = [{"handle": "h", "name": "Sym", "repository": "github-com-t-r1", "path": "a.go"}] if calls == 1 else []
            res = {"isError": True, "content": [{"text": "boom"}]} if calls >= fail_from else {"content": [{"text": json.dumps({"nodes": nodes})}]}
        self.send(("data: " + json.dumps({"jsonrpc": "2.0", "id": 1, "result": res}) + "\n\n").encode(), "text/event-stream")
srv = http.server.HTTPServer(("127.0.0.1", 0), H)
open(portfile + ".tmp", "w").write(str(srv.server_port))
import os; os.rename(portfile + ".tmp", portfile)
srv.serve_forever()
PY
# e2e <label> <first failing call>: runs the inventory once; its exit status is returned.
e2e() {
	local label="$1" pid st i; rm -f "$td/port"
	python3 "$td/stub.py" "$pin" "$2" "$td/port" 2>"$td/stub.err" & pid=$!
	for ((i = 0; i < 100; i++)); do [ -f "$td/port" ] && break; kill -0 "$pid" 2>/dev/null || break; sleep 0.1; done
	GOPLS="$td/gopls" SEMSOURCE_HOST=127.0.0.1 SEMSOURCE_HTTP_PORT="$(cat "$td/port" 2>/dev/null)" \
		"$sc/inventory.sh" "$td/corpus" "$label" "$sc/set.json" >"$td/out" 2>&1; st=$?
	kill "$pid" 2>/dev/null; wait "$pid" 2>/dev/null
	return "$st"
}
shape='.questions[0] | {status, steps: (.steps | length), ways: [.ways[]? | {way, found, calls, samples: (.latency_samples | length), first: (.latency_samples[0] == .latency_ms)}]}'
e2e whole 99; st=$?
[ "$st" = 0 ] && [ "$(jq -c "$shape" "$sc/results/whole.json")" = '{"status":"scored","steps":2,"ways":[{"way":"grep-gopls","found":1,"calls":1,"samples":3,"first":true},{"way":"semsource","found":1,"calls":1,"samples":3,"first":true}]}' ] \
	&& ok "inventory.sh records three timings per way; grade, calls and latency_ms are the first pass's" || fail "inventory run: exit $st, $(jq -c "$shape" "$sc/results/whole.json" 2>&1) $(tail -3 "$td/out")"
e2e repeat-fails 3; st=$?
[ "$st" = 0 ] && [ "$(jq -c '[.questions[0].status, (.questions[0].ways[] | .found, (.latency_samples | length))]' "$sc/results/repeat-fails.json")" = '["scored",1,3,1,2]' ] \
	&& grep -qF "Q1 semsource: pass 3 failed" "$td/out" \
	&& ok "a failed repeat keeps the grade, drops that way's timing and says so" || fail "failed repeat: exit $st, $(tail -3 "$td/out")"
cmp 0 "a way short of three samples is not judged beside a whole one" "$sc/results/whole.json" "$sc/results/repeat-fails.json"
has "1 judged, 0 materially slower"; has "fewer than three samples: Q1/semsource"
e2e first-fails 1; st=$?
[ "$st" = 3 ] && [ "$(jq -c '[.status, .questions[0].ways]' "$sc/results/first-fails.json")" = '["unscorable",null]' ] \
	&& ok "a failed first pass is still unscorable (exit 3)" || fail "failed first pass: exit $st, $(tail -3 "$td/out")"
for other in first-fails whole; do
	cmp 0 "a failed question is reported as not judged beside $other" "$sc/results/first-fails.json" "$sc/results/$other.json"
	has "fewer than three samples: Q1/grep-gopls Q1/semsource"
done
rm -rf "$td"

echo "16. run-legs.sh scores a leg only on the config it names, and reports a failed LEG_HOOK"
# The real runner and configs, with Docker, the scoring scripts and the waits
# stubbed. The docker stub logs its calls and, on semsource's up, the languages of
# the config it would mount.
td=$(mktemp -d)
rl=scripts/scorecard/results
mkdir -p "$td/bin" "$td/w/configs" "$td/$rl/tier0-vs-tier1-beta19/evidence/rel-t0-x"
cp "$here/results/tier0-vs-tier1-beta19/run-legs.sh" "$td/$rl/tier0-vs-tier1-beta19/"
cp -R "$here/results/rel-v1" "$here/results/rel-set2006" "$td/$rl/"
cat >"$td/bin/docker" <<'EOF'
#!/bin/sh
echo "$*" >>"$STUB_LOG"
case "$*" in *"up -d nats semsource"*) jq -c '[.sources[].languages[]] | unique' "$TVT_CONFIGS/leg.json" >>"$STUB_LOG" ;; esac
EOF
printf '#!/bin/sh\necho "x ready — total_entities=1"\n' >"$td/scripts/scorecard/run.sh"
for s in bin/sleep bin/curl scripts/scorecard/inventory.sh; do printf '#!/bin/sh\nexit 0\n' >"$td/$s"; done
chmod +x "$td"/bin/* "$td"/scripts/scorecard/*.sh
leg_run() { # VAR=value... : one rel-t0-x leg over a stale config and earlier evidence
	cp "$here/results/rel-v1/rel.json" "$td/w/configs/leg.json"
	mkdir -p "$td/$rl/tier0-vs-tier1-beta19/evidence/rel-t0-x"
	: >"$td/$rl/tier0-vs-tier1-beta19/evidence/rel-t0-x/sentinel"
	: >"$td/log"
	(cd "$td" && env -u LEG_CONFIG -u LEG_HOOK PATH="$td/bin:$PATH" STUB_LOG="$td/log" "$@" \
		"$rl/tier0-vs-tier1-beta19/run-legs.sh" "$td/w" rel-t0-x) >"$td/out" 2>&1
}
leg_run LEG_CONFIG="$rl/rel-set2006/rel-go-onyl.json"; st=$?
[ "$st" != 0 ] && [ ! -s "$td/log" ] && [ -f "$td/$rl/tier0-vs-tier1-beta19/evidence/rel-t0-x/sentinel" ] \
	&& ok "a mistyped LEG_CONFIG fails before Docker is called, earlier evidence intact" || fail "mistyped LEG_CONFIG: exit $st, $(cat "$td/log")"
leg_run LEG_CONFIG="$rl/rel-set2006/rel-go-only.json"; st=$?
[ "$st" = 0 ] && grep -qxF -- '["go"]' "$td/log" && ok "a valid LEG_CONFIG replaces the stale config" || fail "valid LEG_CONFIG: exit $st, $(cat "$td/log" "$td/out")"
leg_run; st=$?
[ "$st" = 0 ] && grep -qF -- '"svelte"' "$td/log" && ok "without LEG_CONFIG a leg gets its own config" || fail "no LEG_CONFIG: exit $st, $(cat "$td/log" "$td/out")"
leg_run LEG_HOOK=false; st=$?
[ "$st" != 0 ] && tail -1 "$td/log" | grep -qF -- "down -v" && ok "a failed LEG_HOOK fails the leg, after its stack is removed" || fail "failed LEG_HOOK: exit $st, $(tail -2 "$td/log")"
rm -rf "$td"

echo "17. the OSH keys: commits, dependencies, alternative names, and replayed Java answers (#680)"
osh=github-com-opensensorhub-osh-core
ograde() { # <key id> <step>...: the ids found, per way
	local k="$here/results/osh-rel/key-$1.json"; shift
	jq -n --argjson steps "[$(IFS=,; echo "$*")]" --slurpfile key "$k" -f "$here/inventory-grade.jq" \
		| jq -r '[.ways[] | [.entries[] | select(.found) | .id] | join("+")] | join("|")' 2>/dev/null || echo GRADER-FAILED
}
is() { [ "$2" = "$3" ] && ok "$1" || fail "$1: got '$2', want '$3'"; }
sha=c49cd27d48f26ddcc8b71212cd0dc23edc33ce91
is "a git log line with the full id earns the commit" "$(ograde OR05 "$(gstep "$osh@$sha 2021-09-22 subject")")" "C1|"
is "another commit, or the id in another repository, does not" \
	"$(ograde OR05 "$(gstep "$osh@${sha%1}2 2021-09-22 subject
github-com-x@$sha 2021-09-22 subject")")" "|"
cm() { mstep "$(jq -cn --arg id "c360.p.$osh.git.$1.$sha" --arg t "$1" --arg r "$2" '{matches: [{id: $id, type: $t, repository: $r, label: "x"}]}')"; }
is "a graph_search commit match earns it" "$(ograde OR05 "$(cm commit "$osh")")" "|C1"
is "a match that is not a commit does not" "$(ograde OR05 "$(cm branch "$osh")")" "|"
dm() { mstep "$(jq -cn --arg r "$osh" --arg v "$1" --arg f "/workspace/$osh/$2" '{matches: [{id: "c360.p.r.config.dependency.x", type: "dependency", repository: $r,
	properties: {"source.config.dependency-name": "org.apache.lucene:lucene-analyzers-common", "source.config.dependency-version": $v, "source.config.file-path": $f}}]}')"; }
is "a dependency match with its version and manifest earns the config entry" "$(ograde OR04 "$(dm 8.11.2 sensorhub-datastore-h2/build.gradle)")" "|B1"
is "the same dependency at another version does not" "$(ograde OR04 "$(dm 8.11.3 sensorhub-datastore-h2/build.gradle)")" "|"
is "the same dependency in another manifest does not" "$(ograde OR04 "$(dm 8.11.2 sensorhub-core/build.gradle)")" "|"
nm() { mstep "$(jq -cn --arg r "$osh" --arg p "$1" --arg n "$2" '{nodes: [{repository: $r, path: $p, name: $n}]}')"; }
jf=sensorhub-core/src/main/java/org/sensorhub/impl/module/ModuleConfigJsonFile.java
is "either accepted name earns a code entry" "$(ograde OR06 "$(nm $jf nextString)")$(ograde OR06 "$(nm $jf JsonReaderWithVarExpansion)")" "|U1|U1"
is "part of an accepted name does not" "$(ograde OR06 "$(nm $jf next)")" "|"
sn=sensorhub-core/src/site/markdown/sensornet-api.md
is "a page's introduction earns the entry by its exact title" "$(ograde OR02 "$(nm $sn "sensornet-api § Sensor Network API")")" "|D1"
is "another section under that title does not" "$(ograde OR02 "$(nm $sn "sensornet-api § Sensor Network API § Network Output")")" "|"
td=$(mktemp -d)
echo '{"answers": {"references a:1:2": {"lines": ["a:3:4"]}, "references a:5:6": {"lines": []}}}' >"$td/a.json"
jr() { JDTLS_ANSWERS="$td/a.json" "$here/jdtls-replay.sh" "$@" 2>/dev/null; echo "rc=$?"; }
is "a recorded answer is replayed" "$(jr references a:1:2)" "a:3:4
rc=0"
is "a recorded empty answer is an answer" "$(jr references a:5:6)" "rc=0"
case "$(jr references a:9:9)" in rc=0) fail "an unrecorded question passed as an empty answer" ;; *) ok "an unrecorded question fails" ;; esac
printf '%s\n' '{}' >"$td/pins.json"
mkdir "$td/corpus"
JDTLS_ANSWERS="$td/pins.json" "$here/inventory.sh" "$td/corpus" x "$here/inventory-osh.json" >"$td/out" 2>&1; st=$?
[ "$st" = 2 ] && grep -q "was recorded at" "$td/out" && ok "answers recorded at another commit are refused" || fail "answers at another commit: exit $st, $(cat "$td/out")"
env -u JDTLS_ANSWERS "$here/inventory.sh" "$td/corpus" x "$here/inventory-osh.json" >"$td/out" 2>&1; st=$?
[ "$st" = 2 ] && grep -q "set JDTLS_ANSWERS" "$td/out" && ok "a set asking the Java server is refused without its answers" || fail "no answers file: exit $st, $(cat "$td/out")"
rm -rf "$td"

echo "18. names supplied by hand: one rule for both ways, over every step of the sets (#814)"
td=$(mktemp -d)
sn="$here/supplied-names.py"
# Each case is one way's steps, "command => answer"; the result says per step: y kept, n dropped.
cat >"$td/cases.py" <<'PY'
import importlib.util, json, sys
spec = importlib.util.spec_from_file_location("sn", sys.argv[1])
sn = importlib.util.module_from_spec(spec)
spec.loader.exec_module(sn)
case = json.loads(sys.argv[2])
if "sets" in case:
    for path in case["sets"]:
        for q in json.load(open(path))["questions"]:
            for s in q["grep_gopls"]:
                assert sn.of_step(s["cmd"])[0], s
            for s in q["semsource"]:
                names, words = sn.of_step(s["tool"] + " " + json.dumps(s["args"]))
                assert names or words, s
    print("all read")
elif "names" in case:
    print(" ".join(sn.of_step(case["names"])[0]))
else:
    steps = [dict(zip(("command", "output"), s)) for s in case["steps"]]
    rows = sn.check(case["q"], steps, case.get("given", ()), case.get("any_order", False))
    print("".join("y" if r["kept"] else "n" for r in rows))
PY
snc() { python3 "$td/cases.py" "$sn" "$1" 2>"$td/err" || echo "rc=$?"; }
is "a name in the question is given, in a lookup and in a sentence" \
	"$(snc '{"q":"who calls getFoo?","steps":[["code_impact {\"query\":\"getFoo\"}",""],["graph_search {\"query\":\"which commit added getFoo\"}",""]]}')" yy
is "a name nobody gave is supplied, in a lookup, a sentence, a grep and a git log" \
	"$(snc '{"q":"who reads it?","steps":[["code_impact {\"query\":\"getFoo\"}",""],["graph_search {\"query\":\"which commit added getFoo\"}",""],["grep -rnw getFoo r",""],["git -C r log -S'"'"'getFoo('"'"'",""]]}')" nnnn
is "an earlier kept answer gives a name; a dropped step and its own answer do not" \
	"$(snc '{"q":"who uses the route?","steps":[["grep -rn route r","r/a.go:1: handleRoute()"],["code_impact {\"query\":\"handleRoute\"}",""],["code_impact {\"query\":\"other\"}","other third"],["code_impact {\"query\":\"third\"}",""]]}')" yynn
is "a later answer gives it only under --any-order" \
	"$(snc '{"q":"the route","steps":[["code_impact {\"query\":\"handleRoute\"}",""],["grep -rn route r","handleRoute"]]}')$(snc '{"any_order":true,"q":"the route","steps":[["code_impact {\"query\":\"handleRoute\"}",""],["grep -rn route r","handleRoute"]]}')" nyyy
is "part of a word gives nothing, and case must match unless the name is lower case" \
	"$(snc '{"q":"which code expands Lucene in sourceRoots?","steps":[["code_impact {\"query\":\"expand\"}",""],["grep -rn lucene r",""],["code_impact {\"query\":\"SourceRoots\"}",""]]}')" nyn
is "a name after an escaped newline in a JSON answer is whole" \
	"$(snc '{"q":"x","steps":[["code_context {\"query\":\"x\"}","{\"body\":\"a\\nfoo()\"}"],["code_impact {\"query\":\"foo\"}",""]]}')" yy
is "a server position stands for its symbol" \
	"$(snc '{"q":"who implements SourceHandler?","steps":[["(cd r && \"gopls\" implementation handler/handler.go:62:6) | sed \"s|^<corpus>/||\"",""],["(cd r && \"gopls\" references config/config.go:135:2) | sed \"s|^<corpus>/||\"",""]]}')" yn
is "every alternative of a pattern needs its name" "$(snc '{"q":"alpha","steps":[["grep -rnE '"'"'alpha|beta'"'"' r",""]]}')" n
for bad in '(cd r && \"gopls\" references no/such.go:1:1) | sed \"s|^<corpus>/||\"' 'find . -name x' 'grep -e foo r' 'new_tool {\"query\":\"x\"}'; do
	is "a step it cannot read is refused: $bad" "$(snc "{\"q\":\"foo x\",\"steps\":[[\"$bad\",\"\"]]}")" "rc=2"
done
# An option's value must never pass for the search text: joined it is read, separated it is refused.
for pair in \
	"grep -rnw --include='*.go' source_inventory r|grep -rnw --include '*.go' source_inventory r|source_inventory" \
	"grep -rn --exclude='*.ts' getFoo r|grep -rn --exclude '*.ts' getFoo r|getFoo" \
	"git -C r log -i -S'A.expand(' -- '*.java'|git -C r log -i -S 'A.expand(' -- '*.java'|A expand" \
	"git -C r log --since=2020-01-01 --grep=replay|git -C r log --since=2020-01-01 --grep replay|replay" \
	"git -C r log --since=2020-01-01 --grep=replay|git -C r log --since 2020-01-01 --grep=replay|replay"; do
	IFS='|' read -r joined apart want <<<"$pair"
	is "joined: $joined" "$(snc "$(jq -cn --arg c "$joined" '{names: $c}')")" "$want"
	is "separated, refused: $apart" "$(snc "$(jq -cn --arg c "$apart" '{names: $c}')")" "rc=2"
done
for bad in 'grep -rn -C 2 getFoo r' 'grep -rnC2 getFoo r' 'grep -rn getFoo' 'grep -rn getFoo r -e bar' 'grep -rn foo r;grep bar r' \
	$'grep -rn foo r\ngrep bar r' 'grep -rn . r' 'git -C r log -S' 'git -C r log --oneline' 'git -C r log -Sfoo main' \
	'grep -rn getFoo r | "jdtls" references a:1:1' 'code_search {"query":""}'; do
	is "refused: $bad" "$(snc "$(jq -cn --arg c "$bad" '{names: $c}')")" "rc=2"
done
is "every step of the three sets is read" \
	"$(snc "{\"sets\":[\"$here/inventory-rel.json\",\"$here/inventory-osh.json\",\"$here/relationship-osh.json\"]}")" "all read"
# The saved beta.19 answers, per way: published found, then found without supplied names.
snr() { "$sn" "$here/results/beta19-$1.json" | sed -n 's/^| \*\*All\*\* | [^|]* | \([0-9/]*\);[^|]*| \([0-9/]*\); whole: \([0-9]*\).*/\1 \2 \3/p' | paste -sd, -; }
is "sem* inventory, Tier 0" "$(snr rel-t0-set2006-inventory)" "63/74 55/74 4,59/74 44/74 2"
is "sem* inventory, Tier 1" "$(snr rel-t1-set2006-inventory)" "63/74 55/74 4,58/74 43/74 2"
is "OSH inventory, both tiers" "$(snr osh-t0-history-inventory)+$(snr osh-t1-history-inventory)" "12/13 5/13 0,10/13 3/13 0+12/13 5/13 0,10/13 3/13 0"
is "OSH relationship, Tier 0" "$(snr osh-t0-history-relationship)" "24/24 20/24 5,17/24 8/24 2"
is "OSH relationship, Tier 1" "$(snr osh-t1-history-relationship)" "24/24 20/24 5,19/24 10/24 3"
jq '(.questions[0].ways[0].found) = 1' "$here/results/beta19-osh-t0-history-inventory.json" >"$td/r.json"
"$sn" "$td/r.json" >/dev/null 2>&1; is "a result whose answers no longer grade to its score is refused" "$?" 2
# The review's two spellings of real saved answers: refused before any score is printed.
for edit in 'rel-t0-set2006-inventory|--include=|--include ' "osh-t0-history-relationship|-S'ModuleUtils|-S 'ModuleUtils"; do
	IFS='|' read -r file from to <<<"$edit"
	jq --arg a "$from" --arg b "$to" '(.questions[].steps[].command) |= (split($a) | join($b))' "$here/results/beta19-$file.json" >"$td/r.json"
	grep -qF -- "$to" "$td/r.json" || fail "the edit of $file changed nothing"
	out=$("$sn" "$td/r.json" 2>/dev/null); is "saved answers with '$to' are refused, with no score" "$?:$(grep -c '^|' <<<"$out")" "2:0"
done
rm -rf "$td"

echo "19. the agent measurement: grading, limits, resuming and the cap (#818)"
if out=$(python3 "$here/agent/test.py" 2>&1); then ok "agent/test.py: $(tail -1 <<<"$out")"; else fail "agent/test.py"; printf '%s\n' "$out"; fi

echo "20. what the reply bytes are, and what an option saves (#923)"
td=$(mktemp -d)
# One doc_context reply, counted by hand. {"nodes":[{"handle":"...","path":"f"}]} is 61 bytes with its newline:
# 24 of ID, 1 of path, 36 of field names, quotes and brackets. "#2" for the ID saves 22.
rb() {
	jq -n --argjson b "$1" '{questions: [{id: "Q1", key: "results/rel-v1/inventory-key-I02.json", steps: [
		{way: "grep-gopls", command: "grep", bytes: 10, output: ""},
		{way: "semsource", command: "doc_context {}", bytes: $b, output: "{\"nodes\":[{\"handle\":\"o.p.s.web.chunk.f_230002\",\"path\":\"f\"}]}"}]}]}' >"$td/r.json"
	"$here/reply-bytes.py" "$td/r.json" 2>/dev/null
}
is "a reply is split into its parts" "$(rb 61 | grep -c '^| Q1 `doc_context` | 24 | 0 | 0 | 0 | 1 | 0 | 0 | 0 | 0 | 36 | 61 |$')" 1
is "short IDs save the repeated text" "$(rb 61 | sed -n 's/^| 5 short IDs | \([^|]*\) | \([^|]*\) |.*/\1 \2/p')" "39 22"
rb 62 >/dev/null; is "bytes that differ from those charged are refused" "$?" 1
# Cutting doc_context to 20 rows loses a scored entry, and the table says which.
is "a lost entry is named" "$("$here/reply-bytes.py" "$here/results/beta20-rel-t0-inventory.json" | sed -n 's/^| 7 .*| \([0-9]*\) | \(I[^|]*\) | \([0-9]*\) |$/\1 \2 \3/p')" "58 I01 D3 0"
rm -rf "$td"

echo
if [ "$fails" -eq 0 ]; then
	echo "matcher tests passed"
	exit 0
fi
echo "$fails matcher test(s) failed" >&2
exit 1
