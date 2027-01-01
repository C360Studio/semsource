# Design: a project's stored dependencies over MCP

## Context

Opened at `5f96e5a6`; SemEngine is v0.1.0-beta.3.

**How the edges are stored** (`handler/cfgfile/entities.go`). Each dependency is its own entity per manifest, so two
manifests never share one. It carries name, version(s) and the manifest's absolute path (`filePathTriple`, :57).

| Manifest | Project entity | Edge to each dependency | Not recorded by the reader |
| --- | --- | --- | --- |
| `go.mod` | `config.gomod` | `source.config.requires` (:111) | `replace`, `exclude` |
| `package.json` | `config.package` | `source.config.depends` (:224), another predicate | peer and optional dependencies |
| `pom.xml` | `config.project` | `source.config.requires` (:422) | parent and `dependencyManagement` entries |
| `build.gradle` | `config.project` | `source.config.requires` (:601) | `project(':x')`, `libs.x` (#952), applied scripts |
| another `*.gradle` | none (:841) | only `source.config.declares` from its manifest entity | as above |
| `Dockerfile` | none | only `source.config.declares`, to images | images named by a build argument |

- Every manifest file also has a `config.manifest` entity (:39): its title is the path relative to the source, and
  `source.config.declares` names everything that file produced, the project included.
- A Maven `<module>` is stored as `config.gomod` with no dependencies (:530). Read as a project it would answer "no
  dependencies" falsely. Its manifest is a `pom.xml`, which tells it from a Go module.

**Why each tool misses them**

| Tool | Cause |
| --- | --- |
| `graph_search`, a question | Rows show value facts only; edges are left out on purpose (`graph_matches.go:81`). The added dependency rows match dependency names, never a project's (`dependency_rows.go:124`) |
| `graph_search`, a path question | A walk starts from an ID or alias, not a title (SemEngine `graph-query/query.go:238`), and returns IDs without names |
| `code_context` | The lens has no config edge (`lens/code/code.go:101`), and a config ID is no code handle (:59, :65) |
| `code_impact` | The same lens edges, walked from dependent to symbol |
| `code_search`, `doc_context` | Search by meaning or words; `doc_context` covers config but its lens has no dependency edge (`lens/docs/docs.go`, `Edges`) |
| `code_changes`, `source_status` | Another question |

The tool list measures 11,182 of 11,264 bytes (`schema_budget_test.go`), so any addition raises that limit.

**When stored edges and markers disagree after an ordinary edit**

- A version bump keeps the dependency's ID (`entities.go:138`). A requirement removed from a watched manifest leaves both
  edge lists before the staleness pass marks it (`processor/cfgfile-source/component.go:391`, `:424`). Neither lasts.
- A requirement put back, for example by switching branches, has both edges again at once, and keeps its stale marker until
  a later pass clears it (`component.go:617`, `processor/supersession/declarations.go:68`). That pass waits for the source
  to settle and for other passes. A refused request for it is not sent again until the next edit or restart.
- A source with `watch: false`, whose manifest lost its last dependency while SemSource was down, keeps the project's old
  edge until a reseed. The new project publish has no edge, a predicate it omits is kept
  (SemEngine `graph-ingest/entity_writes.go:247`), and only watched sources reconcile a first publish (`component.go:426`).
  The manifest's list is right, because it still names the project and so is replaced. No pass marks it (`:523`).

## Goals / Non-Goals

One call from a project's name to its declared dependencies, in any indexed repository, honest about what is missing.
Non-goals: the proposal's.

## Decisions

### D1. Where the answer lives

| Option | Cost | Blast radius | Forecloses |
| --- | --- | --- | --- |
| **A. `graph_search` argument `dependencies_of` (recommended)** | one argument, one file in the gateway | MCP only | nothing |
| B. New tool `project_dependencies` | the same code, plus a tool, its docs, and the workbench's fixed list of six | tool list, two specs | removing a tool later |
| C. Read it out of a `graph_search` question | word rules on top of `dependencyTriggers` | every dependency question | none, but it is wrong for "what depends on X" |
| D. Dependency edges in the `doc_context` or `code_context` lens | two edge lines per lens | HTTP and NATS too | none |

D is the least code and cannot meet the goal. The engine keeps 12 relations per role (`pkg/fusion/engine_lens.go:32`), says
a list is cut but not by how much, and a relation has no version. A Go module path holds `/`, which `code_context` reads
as a file path (`lens/code/code.go:72`).

With `dependencies_of`, `query` is left out. Both, or neither, is a tool error naming the two. The reply has no ranked
matches and no `retrieval` block, because nothing was searched.

**Adopter seam.** An agent reads the argument in the tool list. One that never uses it sees no change, except that
`query` is no longer marked required in the schema; leaving it out still fails, with a message.

### D2. Finding the project

Use prefixlist.All for manifest, gomod, package and project under one deadline. Join each current go.mod, package.json, pom.xml or build.gradle manifest to its declared project by ID. Ignore Maven gomod placeholders, stale entities and files without a project. Match the exact full project ID or relative path, or the case-insensitive whole title or short name. Use the last slash component for Go and npm, stripping a Go major suffix first, and the artifact after the colon for Maven. Keep Gradle names whole. Return each project once. Offer no substring suggestions.

### D3. The rows

Follow requires for Go, Maven and Gradle and depends for npm. Batch-read the displayed projects' targets. List the dependencies that both the manifest and its project name. Each dependency the manifest declares needs the project's edge and must resolve once; otherwise return a tool error without a list. Leave out a project edge the manifest does not declare: it is a former declaration. Ignore a stale marker on a dependency both name: the pass that clears it has not run yet. Sort by name and keep stored versions, scopes (including Gradle configurations and npm dev), classifiers and types. Join distinct values with ` | ` as today.

### D4. Saying what is missing

Fail without a list on a failed listing or batch or a truncated input scan. Keep the 5,000 per-type read limit. Count all matched projects before showing up to 10 in repository and path order. Count all direct rows and Go indirects per displayed project before showing up to 100 direct rows overall. Report projects_matched, total, indirect and shown. Say “Indexed declarations only. Ingest may be incomplete.” On a miss say “No matching project found in this read.” For zero direct rows say “No direct dependencies recorded.” State limits once per returned kind. Go omits replace and exclude. npm reads dependencies and devDependencies. Maven omits parent and dependencyManagement entries. Gradle reads supported coordinates starting on their own lines in dependencies blocks, skipping constraints, project references, catalogs and applied scripts.

## Risks / Trade-offs

The input limit can refuse large repositories. Output limits can hide matches or rows, with counts showing the cut. A failed reparse can leave prior indexed declarations visible. Separate reads do not guarantee a snapshot.

## Migration Plan

None. No data changes; rollback is the previous image.

## Open Questions

None beyond the proposal's decisions, each with its recommended option.
