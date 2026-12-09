# Go type dependents disclose that functions using the type are not indexed

Approved-by:
Judged-by: codex (gpt-6.2-astra, high) sha256:17b18884fed8

Track: design (adds a `fusion-gateway` Requirement and modifies the Go interface note Requirement).

## Why

#637, found by the #610 relationship band (R03, PR #634) on beta.15: `code_impact {"query": "ManifestPayload"}`
returns semsource's struct with `dependents.total: 0`, `complete: true` and no `note`, while `marshalManifest`
returns and builds it and `RegisterPayloads` builds it. A Go type's dependents come only from type declarations
(struct fields, embedding, named types) and package-level `var`/`const` types in its own module; function and
method signatures, receivers and bodies add none. The reply claims a whole list it does not have: confidently wrong
under the parity triage rule. Go interfaces share the gap, and their note names only "references inside function
bodies", which implies signatures are linked.

## What Changes

- Each paged Go struct or named type (`type`) seed's dependents carry a `note`, on healthy and incomplete reads:
  "This index links a Go type only from type declarations and package-level variable and constant types in the
  same module, so it can omit its methods, functions and methods that take, return, build or convert it, map and
  function types that use it, and references from another module."
- The Go interface note's last clause "references inside function bodies" becomes "references in function
  signatures and bodies".
- `complete` keeps its meaning. Which edges the index produces does not change: the edges are #655.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Admit the limit in `dependents.note`; do not count function references now.** An agent asking what depends on
  a Go struct reads the sentence beside an empty or short list. Counting signatures would change the impact facet
  for every language and still miss composite literals, so it is #655, which this asks you to place in `Backlog`.
- **Named types get it too, not only structs.** `type Phase string` used in function signatures is empty the same
  way, so it carries the same sentence.
- **The interface note's clause is corrected in the same change.** Today it implies a function taking the interface
  is linked; after this it says signatures are not.

## Non-goals

- The edges themselves (#655): signature, receiver and body references, map/function types, other modules.
- Notes for Go `const`/`var` seeds and for other languages' types; the `code_impact` description text.
- Any change to `complete`, `linked_by`, or the function and method notes.

## Consumers

SemTeams and SemDragon agents through `code_impact` (MCP); nothing under `ui/` or GraphQL reads `dependents`.
