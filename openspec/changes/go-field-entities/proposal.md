# Go struct fields become code entities whose uses the type checker supplies

Approved-by:
Judged-by: codex (gpt-6.3-astra, medium) sha256:c4437c655495

Track: design (adds a `code-call-graph` Requirement, modifies one there and one in `fusion-gateway`; a new code
entity kind). Row #705 of the #709 design's issue map under D2 B: "field entities (new IDs only) whose uses the
index supplies" (archived `relationship-model-design-read/design.md`), built on #712's checked Go index (7cb341d).

## Why

#705: `code_impact SourceRoots` returns `{nodes: []}`. `SourceRoots` is a field of `config.Config`
(`config/config.go:135`), and the Go parser makes no entity for a struct field: it only records the field's type as a
`references` edge of the struct (`source/ast/golang/parser.go:449-462`). The checker resolves every read of the field
but drops it, because a field is no indexed declaration (`source/ast/golang/typecheck.go:795`). So inventory question
I03 cannot reach C1 (the field), C2 `mcpGatewayComponentConfig` or C3 `ingestHandlerConfig`, which read it
(`cmd/semsource/run.go:739`, `:1144`): three of the seven entries between the design ladder's 32 and 35.

## What Changes

- The Go parser mints one `field` entity for each exported named field of a top-level struct type declaration:
  title the field's name, signature `Name Type`, its doc or line comment, its line, contained by its file. The ID is
  `<org>.<platform>.<system>.golang.field.<path>-<Struct>-<Field>`; the `field` type segment is new, so every
  existing ID is unchanged.
- In a type-checked package, a read or write of such a field (a selector, a promoted selector, a composite-literal
  key, a generic instance's field) gives the enclosing entity a `uses` edge to the field. The hand resolver links no
  field use, and a field of another indexed repository gets no edge.
- `code_impact` on a field lists those users as `used_by`, `complete: false`, with a field note naming what the
  index leaves out. A reseed mints the fields; a running stack gains them as files republish.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Only exported fields get a node.** A config key and any other field another package can read are covered; an
  unexported field still answers nothing. It adds about 14% to a repository's Go symbols (1,372 fields against 8,622
  declarations in semsource, 2,012 against 14,596 in semengine), where every field would add about 36%.
- **A field answers to its bare name.** `code_impact SourceRoots` finds it, as a method answers to its own name; a
  lookup of a common name such as `Name` or `Config` now also returns every exported field so named. No name the
  scorecard looks up collides with a field except `SourceRoots` itself.
- **Only the type checker links a field's uses.** A field in a package that does not type-check has a node and no
  dependents, and its note says so; there is no hand resolver for fields.
- **The struct keeps its edges.** The field's type stays a `references` edge of the struct, so no existing answer
  loses an edge; the field node gets no outgoing edge.
- **The JSON key is not searchable here.** Finding `source_roots` by its tag text is #706's (D5 A); this change
  leaves search text in `cmd/semsource/run.go` alone.
- **Measuring needs the stack slot.** The set-2002 inventory rerun and seed time run only on the coordinator's
  message; the parser and checker tests run without a stack.

## Non-goals

- Unexported fields, fields of anonymous or function-local structs, embedded fields as nodes, interface methods as
  nodes, and fields in other languages.
- Struct tags or string literals in search text (#706); field uses across repositories; any coverage row saying the
  list is whole.

## Consumers

SemTeams and SemDragon agents through `code_impact` and `code_context` (MCP) gain field nodes and their `used_by`
dependents; no payload, port or setting changes. SemEngine is unchanged.
