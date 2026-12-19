# Design

Drafted by the implementing run: provider `claude`, model `claude-opus-5-5`, effort `medium`, at `adce356`. Code was
read, not run: the host was measuring #680, so no figure below is new.

## Context

**Settled.** #717's design § D4 option A, approved at `sha256:405b09886b21`, is the rule. Its accepted costs stand:
cases 1 and 7 get no annotation link, and a Java class with an out-of-tree ancestor loses same-file links.

**Java today.**
- `typeRefID` (`source/ast/java/imports.go:109-126`) gets a name and a file, no scope. `localKinds` holds top-level
  types only (`:53-81`). Fields, parameters and returns all call it (`source/ast/java/parser.go`,
  `extractFieldDeclaration`, `extractParameters`, `extractMethod`), and each caller already has `scope`.
- `classMembers` (`source/ast/java/calls.go`) records methods, constructors, fields and supers per type, keyed by
  scope in `selfByScope` and cached per file in `memberCache`. It does not record member types.
- `nextAncestors` resolves one level of supers and silently skips one it cannot resolve. `resolveClass` resolves a
  built-in name (`isBuiltinType`, `parser.go:936`) to nothing, the same answer as for an unreadable one.
- A nested class, interface or enum in a class body is an entity (`extractClassBody`). A nested record, and any type
  nested in an interface, record or enum, is not.
- `fieldVisibleToSubclass` and `fieldAccessOf` already apply Java's access rules to inherited fields.

**Python today.**
- `typeNameToEntityID` reads `p.imports` before the local class (`source/ast/python/parser.go:954-963`). It serves
  bases, parameters, returns and module-level annotated variables alike.
- `extractImportBindings` (`imports.go:33`) reads top-level imports only and ignores star imports.
- `trackTypeVar` already follows module statements in source order, for `TypeVar` names only.

**Reads.** `goSource` (`processor/code-context/signature_filter.go:31-36`) decides by the source ID's language
segment, for the engines, the dependents list and the graph projection.

## Goals / Non-Goals

Goal: the approved rule with the fewest new parts. Non-goals are the proposal's.

## Decisions

### D1 How the rule is built (no ruling needed; recorded for review)
- **Java.** `classMembers` gains `memberTypes`: name to kind, access and whether the parser emits an entity, for every
  type declared directly in a class or interface body. `typeRefID` gains the scope. From the innermost type outward:
  its own `memberTypes`, then its ancestors breadth-first through `resolveClass`, one level at a time.
  - The first match binds through `NewScopedCodeEntity` with the owner's scope and file. A match that is not an
    entity, or that two same-level ancestors both declare, gives no edge.
  - An inherited match must be visible: private is skipped, package-private needs the same package, and an interface's
    member types are public. Without this, `private static class Node` in a base class would capture its subclasses'
    `Node`, a new wrong edge in ordinary code.
  - A level holding an ancestor that does not resolve, or the depth cap, ends the lookup with no edge, after that
    level's readable ancestors were tried. Nearer matches have already bound.
  - With no match anywhere, today's path runs unchanged. The `builtin:` marker is kept for a built-in name, since it
    names no entity. Callers append nothing for an empty ID.
- **Python.** One walk over the module, not entering functions, lambdas or class bodies, lists every name binding
  with its position: imports, classes, functions, assignment (with a value), augmented and walrus targets, `for`,
  `with` and `except` targets, and `del`. The same walk over a class body gives that class's names. An annotation
  that is a bare name binds when the module count is exactly one and the enclosing class body does not bind it. A
  name the module never binds keeps today's inert ID.
- **Reads.** `goSource` accepts the `golang`, `java` and `python` segments and is renamed for what it now decides.

### D2 Java ancestors outside the indexed code
| Option | What changes | Cost and blast radius | Forecloses |
| --- | --- | --- | --- |
| **A (recommended)** | As approved, but a bare ancestor on the parser's existing built-in list counts as read, with no member types, when the file, its imports and its package declare no such type. Those on the list that can be extended (`Object`, `Exception`, `RuntimeException`, `Throwable`, `Error`, `Number`, `Comparable`, `Iterable`, `CharSequence`, `Cloneable`) expose no inheritable member type | One condition and a test. `class Foo implements Comparable<Foo> { Foo parent; }` keeps the right edge it has today | nothing |
| B | Every out-of-tree ancestor gives no edge, those included | No code. Who hits it: any exception or comparable class with a field or method naming a top-level type of its file, often itself. The link is live and right today | nothing |
| Adopter seam | A class extending any other library type, such as `Serializable` or `Runnable`, still loses these edges under both, unless it declares the type itself | | |

### D3 Member types that are not entities: nested records, and types nested in an interface
| Option | What changes | Cost and blast radius | Forecloses |
| --- | --- | --- | --- |
| **A (recommended)** | Recorded so they shadow, then give no edge. An issue is filed to index them | None beyond D1. Who hits it: a class with a nested `record Line` and a `Line` field, common from Java 16 on; the record cannot be looked up at all today, so the gap is wider than this edge | nothing |
| B | Index them here, then bind | Entities for nested records (one case in two walks) and for types in interface bodies; new entities and containment edges in every Java store, a second Requirement, more tests | nothing |
| Adopter seam | A: such a type stays absent from every answer until the filed issue lands | | |

### D4 Python bases when a name is bound more than once
| Option | What changes | Cost and blast radius | Forecloses |
| --- | --- | --- | --- |
| **A (recommended)** | The base takes the latest binding before the class statement: an import or a class binds, anything else, or a binding inside `if`, `try`, `for` or `with`, gives no edge. A name bound once is read as today. Cases 1 and 7 keep their base edge | About 15 lines over D1's list. `class Sub(Client)` after `class Client(Client)` links to the local class | nothing |
| B | Leave bases alone: the import always wins | None. The wrong `extends` edge above stays, and is walked today | nothing |
| Adopter seam | None: only modules reusing a name see a change | | |

### D5 Python star imports
| Option | What changes | Cost and blast radius | Forecloses |
| --- | --- | --- | --- |
| **A (recommended)** | A star import is not counted as binding a name | None. Wrong only where the star brings in a second definition of a name the file also imports or declares | nothing |
| B | A star import makes every name in the module uncertain | All annotation edges vanish from any file with a star import, right ones included | nothing |
| Adopter seam | None | | |

## Risks / Trade-offs

- D2 A keeps a fixed list. It is the existing one and is not to be grown: the general answer is a checker (#801).
- Not counted as Python bindings: `match` captures and a `global` assignment inside a function. Neither is a normal
  way to rebind a class name; each could leave a wrong edge.
- A Java edge can depend on an ancestor's file. Editing only that file refreshes the subclass at the next full pass,
  as inherited calls do now.
- Java seeds gain mostly `receiver_of` entries: 18,081 on OSH core by PR #691's count, before this binding change.
- Parse time: each bare type now walks supers. The calls pass already resolves the same ancestors, and `classMemo` and
  `memberCache` are shared. To be measured with the count table.

## Migration Plan

Wrong edges already stored are cleared only by a clean reseed, as for #718. The composition generation stays at 11:
the generated wiring does not change, so nothing refuses a kept store and the release note must say it. No ID changes.

## Open Questions

Each needs the owner's ruling. Recommended: D2 A, D3 A, D4 A, D5 A. D2, D3 and D5 each leave a case unlinked or
uncertain that another option treats differently, so that choice is the owner's.
