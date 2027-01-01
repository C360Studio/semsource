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

List the `manifest`, `gomod`, `package` and `project` config entities with the existing pager (`graph/prefixlist`), as the
dependency rows do, in one request timeout. No index is involved, so index lag cannot hide one. Compare without case:

- the full ID, the whole title, or the title's part after the last `/` or `:` (ignoring `/v2`), so `semsource` finds
  `github.com/c360studio/semsource`;
- a manifest's relative path, so `common.gradle` answers with what that script declares.

Stale entities and Maven `<module>` entries are left out. No partial match is used as an answer; on a miss, up to 5
projects whose name contains the text are suggested. Alternative: the name index, which matches whole titles only.

### D3. The rows

For a project, follow its `requires` and `depends` edges; for a manifest with no project, `declares` to dependencies and
images. Read the targets in batches with `graph.query.batch`. Rows are in name order: `name`, `version`, `scope` (Maven scope, Gradle
configuration, or `dev` for npm), and `classifier` or `type` when stored. Several values join with ` | `, as today.
`declared_in` is written once per project, since all its edges come from one file.

### D4. Saying what is missing

- `total` counts direct dependencies; `indirect` counts Go's indirect ones, which are not listed. `shown` is below `total` when cut.
- At most 10 projects and 100 rows per reply, filled in repository and path order. `projects_matched` is the true count.
- One sentence per manifest kind in the reply, once, naming what its reader does not record. Go's list needs none.
- A dependency that could not be read is counted in `unread`. A failed listing or batch is a tool error, never a list.
- A miss is `projects: []` with a note that no indexed project has that name, and that this is final only once
  `source_status` says the phase is ready.
- A project with none has `total: 0` and a note: for Go "declares none", for Gradle "none recorded", with the kind's sentence.

## Risks / Trade-offs

- **The listing grows with the number of manifests.** At most 5,000 of each type are read, as for dependency rows; the note
  says when that cut it. Not measured on a large npm monorepo.
- **Short names collide** (`core`, `ui`). Every match is listed with repository and path; the full ID picks one.
- **A removed dependency** disappears once its manifest is read again, as in the dependency rows.

## Migration Plan

None. No data changes; rollback is the previous image.

## Open Questions

None beyond the proposal's decisions, each with its recommended option.
