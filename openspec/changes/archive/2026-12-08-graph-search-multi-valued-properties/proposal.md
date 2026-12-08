# graph_search shows every value of a multi-valued fact

Approved-by:
Judged-by: codex (gpt-6.2-astra, high) sha256:03f6cb188262
Track: quick (modifies one Requirement in `graphrag-access`; adds no Requirement, no exported surface, no boot or
durability path).

## Why

#385. A `graph_search` match renders the first renderable value per allowlisted predicate
(`processor/mcp-gateway/graph_matches.go:270-293`). Since #375, cfgfile emits one triple per distinct value
(`handler/cfgfile/entities.go:851-864`) for a dependency's versions (`:147`, `:259`, `:466`, `:632`), Maven
scopes (`:467`), Gradle configurations (`:635`) and image references (`:325`). So `compile`+`test` shows as
`compile`, and a dependency pinned at two versions shows one. "Which repositories pin which version" (milestone K)
needs every value. The facts are in the graph; this is display only.

## What Changes

- For each allowlisted predicate, a match renders every distinct renderable value, sorted, joined by ` | ` in the
  same `properties` string. One value renders exactly as today; null and composite values are still skipped.
- The joined string is one property value: the per-value byte cap (160) and its visible `…` marker apply to it,
  and the per-match entry cap (8) is unchanged, so the response-size bound and tools/list are unchanged.
- `entityTitle` keeps first-renderable-wins (a title is single-valued).

## Capabilities

`graphrag-access`: MODIFIED `Matches carry bounded value properties when the substrate supplies triples` (one
sentence, one scenario).

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Every allowlisted predicate shows all its values, not only scope and configuration.** Recommended: versions and
  image names are multi-valued too, and the version question is the one milestone K asks. The alternative (scope
  and configuration only) keeps showing one version of a dependency pinned at two.
- **Values are joined with ` | ` in the existing string.** Recommended: the JSON shape does not change for any
  client, and a pipe does not occur in versions, scopes or paths, while a comma does (Maven ranges `[1.0,2.0)`).
  The alternative, a list for multi-valued facts, is unambiguous but changes the field's type for clients.
- **Values are sorted, so the output does not depend on triple order.** Recommended; cfgfile already sorts, so the
  rendered order matches what it wrote.
- **A long list is cut at the existing 160-byte cap with the `…` marker**, not given a larger budget. Recommended:
  a cut list is visibly cut, and the full facts stay in the graph for an entity query by ID.

## Non-goals

Changing which predicates are allowlisted, the caps, or any other tool's rendering; no ingestion, ID or graph
change; no reseed.

## Consumers

SemTeams and SemDragon agents through the `graph_search` MCP tool.
