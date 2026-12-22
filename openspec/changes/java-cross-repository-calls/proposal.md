# A Java call into another indexed repository links by the name it proves

Approved-by:

Track: design (adds a Requirement to `code-call-graph`; changes the process-wide peer registry in
`processor/ast-source`). Implements #682, Java only: #717's approved design (D5 A) moved TypeScript to #803.

## Why

Go links a call into another indexed repository (#576, #581); Java does not. On osh-addons, which imports osh-core
by 2,042 single-type imports (13 wildcard), every call on an osh-core type is an `external:` marker, so
`code_impact` on `DataBlock.getDoubleValue(int)` shows no addon caller.

## What Changes

- **The same registry, a second view.** Each Java path's full pass publishes, beside its Go view, a read-only view
  of the types it admitted by canonical name (`org.vast.data.DataBlockDouble`, nested types dotted). Per type it
  holds what a call can bind: per method name the candidates the owning repository's own resolver collects
  (declared and inherited in-tree, private left out) and the explicit constructors, each with its admitted ID. It
  is built at parse time from the walk's own resolver state and installed only after an accepted pass, as Go's is.
- **Only a proved name consults it.** A receiver's, static call's or `new` expression's type consults a peer only
  when the shared occurrence binding proved a name outside the tree: a single-type import, a full name, or a dotted
  name through such an import. A withheld binding, a marker echoing a spelling, an on-demand import, an unimported
  same-package name and `java.lang` never do. Exactly one other path must declare that canonical name; arity
  selection is the in-tree rule. Anything else keeps today's `external:` marker or no edge.
- **Freshness and labels are Go's.** B indexed after A links at A's next sweep, or by the frozen re-link; B removed
  stops linking at A's next pass. The caller already carries `linked_by: import_path_and_symbol`.

Trial (local branch, not in this PR): osh-core `235c0ea` as the peer, osh-addons `2924423` (`services`,
`processing`, `persistence`, `comm`: 917 files) as the caller. +1,409 call edges, all to osh-core entities; 1,230
markers replaced; 0 in-repo edges lost or retargeted; osh-core's own edges byte-identical. A seeded sample read
against source is right. Building the view lengthens an osh-core full pass from 13.3 s to 16.2 s.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Inherited methods are in the view (recommended).** A call on an osh-core interface links to the method that
  interface inherits, as an in-tree call does. The other option, declared methods only, misses those calls.
- **A peer's overloads follow today's in-tree rule (recommended).** A unique match by argument count links even
  when the peer type also extends a library outside both repositories, as in-tree calls do (#329, Q1 B). The other
  option drops every method of such a type, which gives fewer links and no wrong one we have seen.
- **Calls through an inherited peer parent stay unlinked, as a follow-up (recommended).** 206 of the 917 addon
  files hold a class whose parent is an osh-core class; its unqualified calls to that parent's methods get no
  edge. Linking them crosses the override rules of #830 to #834 between repositories.
- **A full pass of a large Java repository costs about a fifth more (recommended: accept).** The extra time buys
  the inherited candidates above; there is no cheaper snapshot that keeps them.

## Non-goals

TypeScript (#803); `extends`/`implements` and reference edges to a peer type; static imports; on-demand imports;
calls through inherited peer fields; a classpath or version model.

## Risk

A wrong edge needs a wrong identity (only a proved name one view holds) or overload (the peer's own resolver's).

## Consumers

SemTeams and SemDragon agents through `code_impact` and `code_context` across repositories.
