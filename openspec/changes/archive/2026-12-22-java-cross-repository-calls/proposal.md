# A Java call into another indexed repository links by the name it proves

Approved-by:
Judged-by: codex (gpt-6.3-astra, medium) sha256:ebe526a3db85

Track: design (adds a Requirement to `code-call-graph`; changes the process-wide peer registry and the frozen
re-link in `processor/ast-source`). Implements #682, Java only: #717's design (D5 A) moved TypeScript to #803.
Revised on the judge's ruling at `sha256:074fbe7727bc` (PR #837): all five corrections adopted as written.

## Why

Go links a call into another indexed repository (#576, #581); Java does not. On osh-addons, which imports osh-core
by 2,042 single-type imports (13 wildcard), every call on an osh-core type is an `external:` marker.

## What Changes

- **The same registry, a second view.** Each Java path's accepted full pass publishes, beside its Go view, its
  types by canonical name. Per type: per method name, every candidate the owning repository's resolver collects
  (implicit and unadmitted ones kept, without a target), and its constructors. A type an unread ancestor could give
  a competing method serves no method; a name declared twice in one path blocks every lookup of it.
- **Only a proved name consults it.** The shared occurrence binding stops proving an imported name outside the tree
  when a local type, a type variable, or a member type an unread ancestor may declare could bind nearer, and when a
  static import supplies it. A repeated receiver keeps its type only when every declaration proves the same one.
  Exactly one other path may declare the name, and the argument count must select one explicit, admitted
  candidate. Anything else keeps today's marker, or no edge.
- **Freshness.** B indexed after A links at A's next sweep, or by the frozen re-link, which now accepts a Java-only
  path and wakes only readers of B's language. B removed stops linking at A's next pass.

Trial (local branch, not in this PR): osh-core `235c0ea` as peer, osh-addons `2924423` (`services`, `processing`,
`persistence`, `comm`: 917 files) as caller. **+439 call edges**, all to osh-core entities; 318 markers replaced.
Of the first draft's 1,409, the nearer-member rule removed 719 and the unread-ancestor rule 251. In-repo cost of
the stricter binding against `origin/main`: 7 call edges and 46 markers on the two corpora, nothing gained.
osh-core full pass 13.6 s → 15.8 s.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Inherited methods are in the view (recommended).** A call on an osh-core interface links to the method it
  inherits. The other option, declared methods only, misses those calls.
- **A peer type extending a library outside both repositories links none of its methods (the judge's ruling).** It
  costs a quarter of the links and gives no link where a library overload could win.
- **The stricter proof applies to every Java call, not only to links into another repository (the judge's
  ruling).** Seven in-repo overload edges go, each where a nearer type could exist; none comes back wrong.
- **Calls through a parent class from another repository stay unlinked: #838 (recommended).** 206 of the 917
  addon files have such a parent; it is also why the nearer-member rule costs half the links.
- **A full pass of a large Java repository costs about a sixth more (recommended: accept).**

## Non-goals

TypeScript (#803); `extends`/`implements` and reference edges to a peer type; on-demand imports; #838.

## Risk

A wrong edge needs a wrong identity or overload: identity needs proof that one view holds, the overload the peer's
own resolver with no unread ancestor.

## Consumers

SemTeams and SemDragon agents through `code_impact` and `code_context` across repositories.
