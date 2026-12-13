# A type's dependents include functions that take, return or receive it

Approved-by:
Judged-by: codex (gpt-6.3-astra, medium) sha256:dbf977e4f103

Track: design (adds a `fusion-gateway` Requirement and changes the impact closure for every language whose parser
records parameter, return and receiver types).

## Why

#655 part 1 (owner decision 2026-12-10, on #655: scope narrowed to signatures and receivers; done when the
inventory finds K1 and impact counts for other languages are checked). `code_impact` on a Go type lists only
type declarations and package-level variables that name it. The parsers already record which functions take,
return or receive a type, but the code lens never walks those edges, so the inventory's K1 (`marshalManifest`
returns `ManifestPayload`) is missing and Go methods are never dependents of their type
(`scripts/scorecard/results/SUMMARY-beta17-regrade.md`, `rel-v1/inventory-key.json`).

## What Changes

- The code lens walks the parameter, return and receiver edges for impact, relations and paths. A function that
  takes the seed is listed under `parameter_of`, one that returns it under `returned_by`, and a method of the
  seed under `receiver_of`.
- The Go type note stops saying signatures and methods are omitted; it still names uses inside bodies, map,
  channel, function, generic and variadic uses, and references from another module (#671). #670's
  `complete: false` for Go types is kept, since that note still applies.
- The Go interface note is unchanged: it still says references in function signatures and bodies can be omitted,
  since variadic and map parameters still give no edge; a plain parameter of the interface is now listed.
- No parser change and no reseed: the edges are already stored.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **The new edges count for every language, not Go alone.** Java, Python and TypeScript functions that take or
  return a class become its dependents too, and a Java or Python class gains every one of its methods as a
  dependent, so their impact counts and `code_impact` answers grow. Go alone would need a framework change.
  Before review, the PR records how much each language's counts move.
- **Methods count as dependents of their type.** Asking what depends on a type then lists its methods and, in the
  closure, whatever calls them. The alternative leaves methods out of impact and keeps saying so in the note.
- **The new roles are named `parameter_of`, `returned_by` and `receiver_of`.** Agents see these names in
  dependents and relations; changing them later breaks anyone matching on them.
- **This change follows #670.** Both edit the Go type requirement; this one is written on top of #670's and
  merges after it.
- **This PR reruns the inventory against its own build.** Before #655 closes, the existing ManifestPayload
  inventory runs at the inventory pin against a build containing this change, and its actual replies are graded
  unchanged by the existing inventory grader; the build, command and result showing K1 found by SemSource go in
  the PR. The run waits for this machine's stack slot. #674 stays the full release regrade.

## Non-goals

- Uses inside bodies, map/channel/function types, generic and variadic signatures, cross-module references (#671).
- Any grader or question-set change; the full release regrade (#674).

## Consumers

SemTeams and SemDragon agents through `code_impact` and `code_context` (MCP), and the scorecard's impact answers.
