# A Java name spelled like a java.lang type binds as any simple name does

Approved-by:

Track: quick (one capability, `code-reference-resolution`; two Requirements' text changes and four scenarios are added;
no Requirement added, no exported surface, boot path, `design_paths` or gate file). Implements #834.

## Why

A bare `Boolean`, `Error`, `String`, `Object`, ... written with no import is classified as `java.lang` before any lookup
(`bindWritten`'s builtin step; `paramType` then sets `java.lang.<name>`; `parentIDs` renders `builtin:`). Java binds a
member type in scope, a type of the file or of its package first (JLS 6.4.1, 7.4.3). So `put(Boolean)` in `app.Child`
and the inherited `put(Boolean)` of `model.Sink`, where `model` declares its own `Boolean`, compare as one type and
`Child.go` links to `Child.put` while javac calls `Sink.put` (#834). Every other builtin step (#826, #828, #808) already
reads the one shared occurrence binding; this is the last one that does not.

## What Changes

- In `bindWritten`, a capitalized name on the built-in list binds through the same `bareClass` lookup as any simple name
  (enclosing members, file, package across the source roots #808 made visible). An in-tree match binds; its doubt
  withholds. Primitives are unchanged; an explicit or nested-type import keeps its earlier step.
- With no match, the binding proves `java.lang.<name>` only when nothing nearer can bind it (`provesJavaLang`): no
  enclosing type declares, inherits or names it as a type variable, none has an unread ancestor that could declare it
  (`nearerMayBind`), and the existing exact full-name probe finds no file of its package in another module, which may be
  on its class path. Anything else is withheld: no edge, no marker, no signature proof. A wildcard import cannot hide
  `java.lang` (javac 21: "reference to Boolean is ambiguous").
- `paramType` drops its own `java.lang` fallback, `isJavaLangType` and `parentIDs`' `builtin:` marker read that proof,
  `importHidesBuiltin` goes. `bindingOf` withholds a binding that needs itself (a cycle javac rejects).
- `jdkMemberTypes` (the existing mechanism) lists seven more JDK 21 interfaces and their member types, so they count as
  read: `Serializable`, `Collection`, `List`, `Spliterator`, `Flow.Subscriber`, `XMLStreamReader`, `XMLStreamWriter`.

Trial on osh-core `235c0ea` against `286ce6a`, every entity and edge: calls 32,002 -> 32,000 (+1, -3), 0 retargeted,
parents and references unchanged, parse 13.5 s / 13.9 s. The gain, `Pose.create` -> `PoseImpl.PoseBuilder()`, is right
(`Pose extends Serializable`, now read). The three losses are right links main makes in one Vaadin form hierarchy
(`GenericConfigForm`, `CommProviderConfigForm` -> `build`/`getPossibleTypes`): `VerticalLayout` and `ComponentContainer`
are unread, so their `String` is unproved (decision 1). osh-core's own `net.opengis.swe.v20.Boolean` changes no edge.
Sibling fixtures (javac 21, javap): origin/main gives 7 wrong call edges and misses 3; the trial gives none wrong.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **1. An unread ancestor that could declare the name leaves it unproved (recommended).** A class nested in one
  extending a framework type with a nested `Error` gets no wrong link (`Screen.Kid`; main links it wrongly). Cost on
  osh-core: the three Vaadin-form links above, and `type_scope_test`'s `Merge` case flips to no edge. Option B: skip
  unread ancestors as other bare names do (#813), keeping those three links and main's wrong `Screen.Kid` edge.
- **2. Another module declaring the same package leaves the name unproved (recommended)**, found by the existing
  bounded full-name probe (`fqnToRelPath`), no new discovery. Option B: look only in the own module, as main does;
  then `Hub2` in the fixture keeps a wrong edge.

## Non-goals

- `typeRefID`'s `builtin:` marker on a field, parameter or return type (a reference marker, no entity edge, no
  comparison); argument typing or overload selection; modules nested deeper than two levels (`siblingSourceRoots`).

Risk: a wrong binding is a wrong edge; names move only from an assumed `java.lang` to a proved package type or withheld.

## Consumers

SemTeams and SemDragon agents through `code_context` and `code_impact`.
