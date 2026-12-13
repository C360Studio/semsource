# Code graph: bind type parameters (four languages) and Go receivers correctly; walk Go receivers and signatures

Approved-by:
Judged-by: codex (gpt-6.3-astra, medium) sha256:340f7011e14a
Track: design (adds a `code-reference-resolution` and a `fusion-gateway` Requirement and changes the Go impact
closure). Narrowed on the owner's ruling "#718: option A" after judge No 3 (PR #719).

## Why

#718 and #655. A name bound as a type parameter resolves to an unrelated declaration of the same name in Go, Java,
TypeScript and Python (`type Box[T any] struct{ v T }` beside a struct `T` stores `Box references T`, walked by
`code_impact` today). A Go method's receiver binds to the first same-named type in its directory: an external test
package's `type T` sends its methods to production `T`, and `impl_darwin.go`/`impl_linux.go` both send theirs to
darwin's `Platform` (#691 round-2 record). The owner closed #655 into #718 and #712, then narrowed #718 to Go plus
the type-parameter fix: Java and Python binding, with every shadowing case the judges and the audit found, moves to
#717. So a Go type's methods and the Go functions that take or return it become its dependents now.

## What Changes

- Type parameters in scope give no edge (done at `e0b339d`, approved at `sha256:cdd9d86b60d9`): Go function,
  receiver and generic-type binders; Java method, constructor and enclosing-type variables; TypeScript and Python
  binders on the declaration or a syntax ancestor; a Python module-level `typing` TypeVar while active.
- Go resolves a bare local type name, for every edge kind, from the same file first; else from a sibling only when
  exactly one declaration of the package compiles under the referring file's build constraints; else no edge.
- The code lens declares `receiver`, `parameter` and `returns` (roles `receiver_of`, `parameter_of`,
  `returned_by`), from #691 `e0a951a`; code-context walks and projects them only from Go sources. Go counts rerun.
- The Go type note says methods and signatures are linked; `complete` stays false. Interface note unchanged.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another. The decisions approved at
`sha256:cdd9d86b60d9` (no inert marker, the beta.13-procedure reset via #674, Python `typing` TypeVar) stand.

- **The Go binding rule covers every bare local type reference, not only receivers.** `parameter_of` and
  `returned_by` would otherwise walk the same wrong cross-variant and test-package targets. Recommended. The
  alternative fixes receivers only and leaves fields, parameters and results binding across variants.
- **A build-constrained declaration binds from a file with the same constraint.** `impl_linux.go` reaches
  `types_linux.go`'s `Platform` and never darwin's; an unconstrained file with only constrained candidates gets no
  edge. Recommended. The alternative, no edge to any constrained declaration, drops real same-variant edges.
- **Go-only walk: one Go-source rule in code-context.** An `EdgeSpec` has no language filter, so code-context
  keeps an edge of these three predicates only when its source ID is in the `golang` domain: on `Neighbors` for
  the engines and `listDependents`, and on the graph projection's edges before it returns (outgoing graph edges
  come from seed triples, not `Neighbors`). No read is added. Go impact grows (#691: semengine +6,360, semsource
  +2,902). Recommended. The alternative stops the other parsers storing the predicates, losing data #717 restores.
- **The lens ships in this PR; the beta.18 reset (#674) clears old type-parameter, receiver and signature
  triples.** Recommended. The alternative is a later lens PR: a second review and release for no safety gain.
- **K1 is checked parser-side here; the live inventory runs at #674's regrade.** No stack in this PR.
  Recommended. The alternative takes the stack slot for an extra live run before the release.

## Non-goals

Java and Python binding and every shadowing case found on PR #719, and walking their three roles (#717); bodies,
map/channel/function/variadic/generic-instance types and cross-module uses (#712); a bare name an external test
package declares in another `_test.go` file (no edge); Go call edges; coverage rows (#711); the release (#674).

## Consumers

SemTeams and SemDragon agents through `code_impact` and `code_context` (MCP); the beta.18 scorecard regrade.
