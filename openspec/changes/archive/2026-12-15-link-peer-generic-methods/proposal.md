# Calls to another indexed repository's methods on generic Go types are linked

Approved-by:
Judged-by: codex (gpt-6.3-astra, medium) sha256:7b30702cddeb

Track: quick (one capability, no new Requirement, no exported surface, no path the review policy lists as design).

## Why

#755: semteams calls `view.Run(ctx)` on semengine's generic `graphview.View`, and `code_impact` on `View.Run` lists no
caller from semteams. The same call on a plain type is linked, and so is the generic type itself. The answer's note
does not mention the gap.

Reproduced at 80423e6 with the issue's example. Each repository publishes a list of its declarations for others to link
to, and that list skips every method of a generic type. #759 settled those methods' IDs, so a link can no longer credit
the wrong type's method.

## What Changes

- The published list gains the methods of generic types. A type-checked call to one becomes a `calls` edge, and using
  one as a value becomes a `uses` edge, under the same conditions as any other cross-repository use.
- Calls through an embedded generic type, through an alias such as `type IntView = View[int]`, and from inside generic
  code are covered by the same lines. All were run as tests.
- About 15 lines in two files (`source/ast/golang/imports.go`, `peers.go`).

Measured with a trial of the change: semteams (`6d329c7f`) against the semengine version it pins goes from 70,405 to
70,416 `calls` and `uses` edges. The 11 new ones are all calls to `View` and `Subscription` methods, the issue's call
among them, and no edge is removed or moved. Semsource calls no such method, and its edges do not change.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Link the methods (recommended).** The alternative is to leave them out and say so in the note.
- **Code that was not type-checked still gets no such link (recommended).** There, calls on a generic type are not
  linked even inside one repository, because SemSource's own name matching does not follow generic types. A file behind
  a build tag, or a package the Go tools could not load, is in this group. The note already says those packages are
  resolved by hand, but does not name this case. Closing it would be a separate, larger change to the name matching.
- **Leave the note as it is (recommended).** Its limits on replacements, workspaces and sources indexed once apply to
  these methods as they do to plain ones.

## Non-goals

- Methods of interfaces, generic or not, which have no entity; struct fields of another repository; implementers (#740).
- Entity IDs. None changes.

## Consumers

SemTeams and SemDragon agents through `code_impact` and `code_context`. No payload, setting, tool or SemEngine change,
and no reseed beyond the one #759 needs: links appear as each repository is next indexed.
