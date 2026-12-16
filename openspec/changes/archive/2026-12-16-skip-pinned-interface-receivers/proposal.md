# A type-checked call on a pinned interface is not linked to a concrete method

Approved-by:
Judged-by: codex (gpt-6.3-astra, medium) sha256:fe70be72d3e4

Track: quick (one capability, no new Requirement, no exported surface, no path the review policy lists as design).

## Why

#765: an app pins an older version of an indexed library, in which a name is an interface. The library's indexed
checkout now declares a concrete type of that name. The app's call on the interface is linked to the concrete type's
method, so `code_impact` on that method lists a caller that never chose it.

This happens today. semsparql pins semengine `v0.1.0-alpha.2`, where `graph.ExactEntityReader` is an interface; it has
been a struct since `alpha.3`. The parser and type checker link semsparql's `NATSRPCReader.GetEntity` to the struct's
method. A pinned generic interface against an indexed plain type has the same fault in type-checked code.

## What Changes

- In type-checked code, a call or method value whose receiver is an interface in the pinned version gets no link to a
  method. About three lines in `source/ast/golang/typecheck.go`.
- In code that was not type-checked, nothing changes. The spec and the language guide now say that such a link is kept
  and can be wrong, and name the follow-up, #767.

Measured with a trial of the change over semsource, semteams, semsparql and semvocab: of the 656 cross-repository
method calls SemSource's own name matching links, the `GetEntity` link is removed and the other 655 stay. This
compared the parser's and type checker's output, not a running stack.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Remove the wrong link in type-checked code (recommended).** The caller disappears from the concrete method's
  `code_impact` answer. Code that names the type is still listed as using the type.
- **Say in the spec that the other wrong link is kept (recommended).** You decided on 2026-12-16 to keep these links and
  leave `code_impact` answers alone. The spec now promises that a call on an interface is never linked, which is not
  true for this case, so it gains that one exception.
- **One sentence in the language guide (recommended).** You ruled out text in the answers. That the guide sentence stays
  is the coordinator's reading of your words, not your words.

## Non-goals

- Links from code that was not type-checked (#767), and any text in a `code_impact` answer, note or tool description.
- Choosing link targets by version: links still go by import path and name to what the library's last index holds.
- Entity IDs. None changes.

## Consumers

SemTeams and SemDragon agents through `code_impact` and `code_context`. No payload, setting, tool or SemEngine change,
and no reseed beyond the one #759 needs: a wrong link goes when its repository is next indexed.
