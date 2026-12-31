# Design: smaller MCP replies and short IDs

## Context

- The gateway already rewrites fusion replies: `withoutBodies` and `withRepositories` (`processor/mcp-gateway/`
  `query_tools.go`, `repository.go`). Code-context answers HTTP, NATS and MCP with one reply shape.
- `codeImpact` asks for `["body","impact"]`; the engine loads a body only when asked (`engine_lens.go` `nodeFor`).
- `handleSeedClient` (`processor/code-context/handle_seed.go`) answers a full ID by one exact entity read.
- A passage ID is built from its path and number alone (`handler/doc/entities.go` `passageEntityID`), reversibly
  (`entityid.EncodeInstance`). Longer paths are hashed. All 1,203 passage rows checked in saved replies rebuild exactly.
- `graph.query.prefixIDs` lists the IDs matching a six-part pattern and reads no entity.

### Collisions, counted: `domain.type.instance` for code, `path#n` for a passage

| Source | IDs | Short form shared inside one repository | Shared across repositories |
| --- | --- | --- | --- |
| SemEngine trial store, one repository | 20,934 code | 0 | n/a |
| the same store | 4,398 passages | 0 as `path#n`; 4,372 as `#n` | n/a |
| sem\* saved replies, largest single store | 1,819 code | 0 | 4 |
| the same replies | 1,180 passages | 0 as `path#n`; 1,125 as `#n` | 15 |
| OSH saved replies | 313 code, 40 passages | 0 | n/a |

Saved replies hold only what was returned, so the cross-repository counts are a floor. In the three pinned sem\* trees, 109
of 499 document files and 24 of 3,074 code files share their path with another repository.

In #818's and #936's saved sessions, 133 calls to `code_context` and `doc_context` passed a full ID. None sent
`repository` with it, though hundreds of other calls did. Cost of each form, sem\* inventory, all five cuts:

| Passage form | Tier 0 | Tier 1 | Can be passed back as it stands |
| --- | --- | --- | --- |
| `#n` (#923's model) | 148,923 | 144,575 | no |
| **`path#n`** | **158,278** | **153,062** | yes, unless two repositories share it |
| `web.chunk.<encoded path>` | 163,169 | 157,670 | the same |
| repository in every ID | 177,384 | 171,572 | always |

## Goals / Non-Goals

The five cuts, no lost entry, no guessed ID. Non-goals are the proposal's.

## Decisions

### D1. The cuts live in the MCP gateway

**Recommended.** One package, and HTTP and NATS consumers see nothing. The other place, code-context, would reach the UI's
parser (`ui/src/lib/contracts/fusion.ts`) and the frozen fusion envelope.

### D2. The short form, and when it is used

`short(id)` applies to nodes, `dependents` keys and dependents' entries. It is used only when expanding it with the
row's own repository rebuilds the same full ID under this deployment's authority. Everything else keeps its full ID: another
authority's entity, a hashed path, a path with a space, documents, config entities, folders. In one `code_impact` reply, two symbols
with the same short form both keep full IDs, since the form is also the `dependents` key.

The repository form is safest but gives up a third of the saving. `#n` needs the agent to assemble an ID.

Recognising one: three dotted parts, a code language and a code entity type (so `java.util.List` stays a name); or a
document path with an ingested extension, then `#` and a number (so `semengine#932` and `#12` stay questions).

### D3. Following a short ID

| Tool | Accepts short | Full ID | Body |
| --- | --- | --- | --- |
| `code_context` | code | as today | always |
| `code_impact` | code | as today | never (cut 3) |
| `doc_context` | passage | as today | when an ID is the query, or `bodies` is true |
| `code_search` | no: `java.class.path` is a literal people search for | as today | with `bodies` |
| `graph_search`, `code_changes` | no | returns full IDs | `code_changes` returns before and after |

The gateway lists `{org}.{platform}.{repository or *}.{rest}` with `graph.query.prefixIDs`:

- **One ID:** the full ID is sent on, so the existing exact read answers it.
- **More than one:** a tool error naming the short ID, every repository that has it, and "pass `repository`".
- **None:** a tool error saying nothing has that ID, in the named repository if one was sent.
- **The lookup fails:** a tool error. It never falls back to a search.

`repository` is used up by the lookup and not sent on. Code-context refuses a repository that is no longer configured, yet
entities of a removed source stay in the graph and are returned; their IDs must work too.

**Recommended**, at one key listing per followed ID. Always requiring `repository` needs no lookup but costs a call each
time it is left out; resolving in code-context changes HTTP and NATS as well.

### D4. Notes and completeness

`complete`, `total` and `next_offset` stay on every block. The first block with a given note carries it whole. A later
block with a byte-equal note carries `"note": "Same as <ID>."`, that ID being a key of the same reply. #923's
model used a numbered list: 32 B smaller on the whole sem\* set, but `note` becomes a number the agent must look up.

### D5. `code_impact` asks for `impact` alone

No body is loaded, so nothing is dropped afterwards and `body_reason` no longer applies. Bodies no longer use up
the engine's 60,000 B budget, so a query with many large matches can return symbols it used to cut. That is more
complete, and can cost more bytes than the model says. The extra call for a body is not modelled either.

### Who reads a changed field

| Consumer | Effect |
| --- | --- |
| Workbench UI (`fusion.ts`, `graph/model.ts`) and the `QUICKSTART.md` example | none: they use `/code-context/*` over HTTP |
| `inventory-grade.jq`, `first-hit.sh`; `core-profile-smoke.sh` | none: they join `dependents` to a node by equal handle, which stays true; the smoke test's fields stay |
| `grade.sh` | reads `code_impact` bodies; all 10 beta.20 and #638 sem\* and OSH files keep every verdict. Dogfood keeps every verdict but D10, which misses without the cuts too: its answer follows the pin |
| `rank-diff.sh` | matches by handle, so a comparison across this change shows every row as moved. Noted in its header |
| `docs/integration/mcp-quickstart.md`, tool descriptions, `ROADMAP.md` | updated; release notes list the removed fields |
| SemTeams, SemDragon | not inspected; a program that parses these fields must read the release note |

**Adopter seam.** An agent copies the ID it sees and it works, or is told which repositories to choose from.

## Risks / Trade-offs

- **A short ID can find the other repository's entity** if its own has gone and exactly one namesake remains. Entities are
  marked, not deleted, so this needs a fresh store. The reply names its repository.
- **Tool-list budget:** 92 B are free. Descriptions are reworded to fit; the budget is not raised.

## Migration Plan

Upgrade the image; no reseed. After a rollback, short IDs an agent still holds miss.

## Open Questions

None beyond the proposal's decisions, each with its recommended option.
