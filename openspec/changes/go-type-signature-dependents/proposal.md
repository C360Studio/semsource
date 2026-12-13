# A type's dependents include its methods

Approved-by:
Judged-by: codex (gpt-6.3-astra, medium) sha256:224cd14d89de

Track: design (adds a `fusion-gateway` Requirement and changes the impact closure for every language whose parser
records a method's receiver type).

## Why

#655 part 1 (owner decision 2026-12-10: signatures and receivers). `code_impact` on a type lists only type
declarations and package-level variables that name it. The parsers record each method's receiver type, but the
code lens never walks it, so a Go type's methods are never its dependents. Round 1 of review on PR #691 found that
walking `parameter` and `returns` exposes stored triples where a type-parameter name binds to an unrelated
declaration (`func Identity[T any](v T) T` beside a struct `T`), in Go, Java, TypeScript and Python. The owner ruled
"#655: option C" (PR #691): ship the receiver walk alone, file the binding fix (#718), and resume `parameter_of`
and `returned_by` once it lands. The done-when "the inventory finds K1", a `returns` edge, moves to #712, the Go
type-checked uses index.

## What Changes

- The code lens walks the receiver edge for impact, relations and paths: a method of the seed is listed under
  `receiver_of`. The `parameter` and `returns` edges stay unwalked.
- The Go type note says methods are linked. It still names functions and methods that take, return, build or
  convert the type, map and function types that use it, and references from another module.
- Every `complete` stays as #711's coverage table sets it (false for every Go kind today); no row is added.
- The Go interface note is unchanged. No parser change and no reseed: the edges are already stored.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Methods count as dependents of their type, in every language.** Asking what depends on a Go, Java or Python
  type lists its methods and, in the closure, whatever calls them, so impact counts and `code_impact` answers grow
  (a Java or Python class gains every method). Go alone would need a framework change. The PR records the
  per-language counts.
- **Functions that take or return a type are still not its dependents.** Those edges can name the wrong type today
  (#718). They resume after #718, and Go gets them from #712.
- **The new role is named `receiver_of`.** Agents see it in dependents and relations; renaming it later breaks
  anyone matching on it.
- **This is the lens-only half the #709 design read keeps.** The read (approved 2026-12-13) keeps #655 as a lens
  change serving every language's fallback; its roles become signature roles of #712's "uses" relation.

## Non-goals

- `parameter_of` and `returned_by` (#718); uses inside bodies, map/channel/function types, generic and variadic
  signatures, cross-module references (#712); any coverage-table row or `complete: true` (#711).
- Any grader or question-set change; the K1 inventory check (#712) and the full release regrade (#674).

## Consumers

SemTeams and SemDragon agents through `code_impact` and `code_context` (MCP), and the scorecard's impact answers.
