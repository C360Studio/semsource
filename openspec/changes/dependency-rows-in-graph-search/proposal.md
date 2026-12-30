# graph_search: a question about dependency versions also lists the dependencies it names

Approved-by: Coby Leuschke (2026-12-30) sha256:07c5d13f2f4c

Track: design (adds a Requirement to `graphrag-access` and modifies one). No new tool, parameter, setting, stored
fact or entity ID.

## Why

#638: `graph_search "which version of the sem framework module does each repository's go.mod require"` returns 25
matches and no dependency, at both tiers on beta.20. The relationship band is at 4 of 7 against a mark of 5, and
this is the shortest way to 5.

The ranking is not at fault. A dependency's searchable text is its module path alone, so none of the question's words
can match `github.com/c360studio/semengine`: words match whole, and "sem" is not "semengine". Naming the module often
fails too. In an offline copy of the word index, "which version of semengine does each repository use" and "what
version of svelte does the ui use" also show no dependency.

## What Changes

- When a question asks about versions or dependencies, `graph_search` also lists the graph's dependencies and adds
  those whose name has a word starting with one of the question's words. "sem" finds semengine and semstreams.
- Up to 12 such rows go after the ranked matches, with repository, version and manifest. No ranked row is removed or
  repeated. Every matching dependency is counted; those the question spells out come first, then the rest, each group
  in entity ID order. Asking for react and react-dom shows both.
- The reply says which words were used, how many dependencies matched and how many are shown, or that the list could
  not be read.
- Dependencies marked as removed from their manifest are left out.

Offline, over the band's pinned repositories (333 dependencies in the main manifests), the question above gets 4 rows:
semengine and semstreams with the right versions, plus semvocab and semver. `design.md` compares the options over a set
of questions, including one that still gets nothing.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Add rows after the ranked matches (recommended).** A question about versions or dependencies gets up to 12 more
  rows, so it costs more bytes, and it loses none of today's rows. Alternative: give dependencies searchable text.
  That was measured: it helps some questions, not this one, and adds noise to others.
- **The rows go in the same list as the other matches (recommended).** An agent reads one list. The scorecard also
  reads only that list, so this placement is what lets the question score; the grader and answer keys do not change.
  Alternative: a separate list, cleaner to describe but not credited without a grader change.
- **Match the start of a word in the dependency's name (recommended).** "sem" and "otel" work as people write them.
  Some extra rows appear, such as semver for "sem". Alternative: whole words only, which misses this question.
- **Dependencies the question spells out come first (recommended).** The 12-row limit needs one naming rule. In plain ID
  order it hides a repository's row for 11 of the corpus's 179 dependency names when asked by short name, svelte among
  them, and for 37 when asked by full path. With this rule it hides none. Alternative: plain ID order, which leaves
  "what version of svelte does the ui use" without semteams' answer.
- **A question that names no dependency gets no extra rows (recommended).** "Which dependency versions does semsource
  require" stays unanswered. Alternative: list every dependency, hundreds of rows on this corpus.
- **One short live run per tier before review (recommended).** It confirms 5 of 7 with 0 wrong claims. The owner allowed
  the stacks for #638 on 2026-12-29, one at a time; they run once this is approved. Alternative: merge on the offline
  evidence and let the next gate regrade confirm it.

## Not in this change

A full dependency listing per repository, dependencies in `code_search` or `doc_context`, Docker images, and the
languages' own versions ("what Go version").
