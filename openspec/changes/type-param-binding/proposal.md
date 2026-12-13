# Code graph: bind type parameters and Go receivers correctly, then walk receivers and signatures

Approved-by:
Track: design (adds a `code-reference-resolution` and a `fusion-gateway` Requirement and changes the impact
closure for Go, Java, TypeScript and Python). Widened on the owner's ruling "#655: option C" (PR #691).

## Why

#718 and #655. A name bound as a type parameter resolves to an unrelated declaration of the same name in Go, Java,
TypeScript and Python (`type Box[T any] struct{ v T }` beside a struct `T` stores `Box references T`, walked by
`code_impact` today). A Go method's receiver binds to the first same-named type in its directory: an external test
package's `type T` sends its methods to production `T`, and `impl_darwin.go`/`impl_linux.go` both send theirs to
darwin's `Platform` (#691 round-2 record). The owner closed #655 into #718 and #712: #718 fixes the binding and
then walks `receiver_of`, `parameter_of` and `returned_by`, so a type's methods and the functions that take or
return it become its dependents.

## What Changes

- Type parameters in scope give no edge (done at `e0b339d`, judge-approved scope): Go function, receiver and
  generic-type binders; Java method, constructor and enclosing-type variables; TypeScript and Python binders on the
  declaration or a syntax ancestor; a Python module-level `typing` TypeVar until a later class rebinds the name.
- Go resolves a bare local type name, for every edge kind, from the same file first; else from a sibling only when
  exactly one declaration of the package compiles under the referring file's build constraints; else no edge.
- The code lens walks `receiver`, `parameter` and `returns` for impact, relations and paths (roles `receiver_of`,
  `parameter_of`, `returned_by`), reusing #655's specs, tests and per-language count table (PR #691).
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
- **Methods, parameter users and returners count as a type's dependents in every language.** Impact counts grow:
  #691 measured osh-core +18,458 entries (mostly `receiver_of`), semengine +6,360, httpx +541. Role names
  `receiver_of`, `parameter_of`, `returned_by` are new to agents and costly to rename. Recommended.
- **The lens change ships in this PR, with the beta.18 reset.** Stores corrected only by the reset (posted on
  #674) walk the three predicates from the first release that has both. Recommended. The alternative splits the
  lens into a later PR, a second review and release for no safety gain, since the mini runs released images.
- **K1 is checked parser-side here; the live inventory runs at #674's regrade.** No stack in this PR.
  Recommended. The alternative takes the stack slot for an extra live run before the release.

## Non-goals

Bodies, map/channel/function/variadic/generic-instance types and cross-module uses (#712); a bare name an external
test package declares in another `_test.go` file (no edge); TypeVar re-exports or `typing_extensions`; Go call
edges; coverage-table rows (#711); grader or question changes; the release, reset and regrade (#674).

## Consumers

SemTeams and SemDragon agents through `code_impact` and `code_context` (MCP); the beta.18 scorecard regrade.
