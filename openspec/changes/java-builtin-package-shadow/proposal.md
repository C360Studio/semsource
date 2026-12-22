# A Java name spelled like a java.lang type binds as any simple name does

Approved-by:
Judged-by: codex (gpt-6.3-astra, medium) sha256:376403b3348d

Track: quick (one capability, `code-reference-resolution`; two Requirements' text changes and five scenarios are added;
no Requirement added, no exported surface, boot path, `design_paths` or gate file). Implements #834.

## Why

A bare `Boolean`, `Error`, `String`, `Object`, ... written with no import is classified as `java.lang` before any lookup
(`bindWritten`'s builtin step; `paramType` then sets `java.lang.<name>`; `parentIDs` renders `builtin:`). Java binds a
member type in scope, a type of the file or of its package first (JLS 6.4.1, 7.4.3). So `put(Boolean)` in `app.Child`
and the inherited `put(Boolean)` of `model.Sink`, where `model` declares its own `Boolean`, compare as one type and
`Child.go` links to `Child.put` while javac calls `Sink.put` (#834). Every other builtin step (#826, #828, #808) already
reads the one shared occurrence binding; this is the last one that does not.

## What Changes

- In `bindWritten`, a capitalized name on the built-in list binds through the same lookup as any simple name; primitives
  and an explicit or nested-type import keep their earlier step. At each scope accept a proved nearer binding first. For
  a builtin spelling, withhold a farther match whenever a nearer type variable or unread ancestor could supply the name,
  including when the match is in the same directory. Carry that result through every consumer without retry.
- Use `packageFile` for positive package matches under #835. No `java.lang` identity is inferred from a miss: no
  cross-module probe. A winning explicit import or qualified binding can establish `java.lang` identity; an unresolved
  bare spelling cannot across different lookup contexts. Equality holds where lookup is demonstrably equivalent after
  excluding nearer shadows, including #830's `Warn`. Doubt keeps both candidates. This applies to ordinary and adapted
  comparisons, type arguments included; `paramType.couldOnlyBe` does not recover the discarded proof.
- Keep the unresolved builtin parent marker for display only. When resolving a builtin spelling, an unresolved bare
  ancestor remains unread even if its spelling is on the builtin list. Only a proved ancestor can exclude a nearer
  member. Apply this in both member lookup and `nearerMayBind`. Preserve existing behavior for unrelated non-builtin
  lookups. `paramType`'s own `java.lang` fallback and `importHidesBuiltin` go. `bindingOf` withholds a binding that
  needs itself (a cycle javac rejects).
- `jdkMemberTypes` (the existing mechanism) lists seven more JDK 21 interfaces and their member types, so they count as
  read: `Serializable`, `Collection`, `List`, `Spliterator`, `Flow.Subscriber`, `XMLStreamReader`, `XMLStreamWriter`.

The first design's trial (osh-core `235c0ea`, PR comment) is superseded; task 3.1 measures this rule's same-type cost.
Sibling fixtures (javac 21, javap): origin/main gives 7 wrong call edges and misses 3.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **1. A nearer unread ancestor or type variable that could supply the name withholds it (recommended).** That holds for
  a miss and for a farther match, same directory included: `Screen extends ext.Framework` with a nested `Error` beside
  `app/Error.java` links neither `Screen.Kid.log` (main's wrong edge) nor `app.Error.report` (the first design's). Cost:
  three Vaadin-form links (first trial) and `type_scope_test`'s `Merge`. Option B: skip unread ones (#813).
- **2. A bounded miss never proves `java.lang` (recommended, the judge's rule).** A same-package type in a module
  `siblingSourceRoots` does not reach (`services/billing/core`) or in a jar cannot turn into `java.lang`, so `Hub2`
  gets no wrong link at either depth. Cost: an override across packages whose parameters are bare built-in names, with
  no explicit import, compares as unknown and gives no link; task 3.1 measures it.

## Non-goals

- `typeRefID`'s `builtin:` reference marker (no entity edge, no comparison); argument typing; a class-path model.

Risk: a wrong binding is a wrong edge; names move only from assumed `java.lang` to a proved type, unknown or withheld.

## Consumers

SemTeams and SemDragon agents through `code_context` and `code_impact`.
