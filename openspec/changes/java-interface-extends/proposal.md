# A Java interface that extends another links to it, and calls reach its parents' methods

Approved-by:
Judged-by: codex (gpt-6.3-astra, medium) sha256:1f28f11049b8

Track: design (changes `code-reference-resolution` and `code-call-graph`, two capabilities). Implements #813.

## Why

`interface A extends B {}` stores no link from `A` to `B`, so "what depends on B?" omits every interface that extends it.
A call through an `A` to a method `B` declares has no link either, so "who calls this?" on `B`'s method comes up short.

## What Changes

- An interface links to each interface it extends, in the same file and across files.
- A call finds a method declared by a parent of an interface. A superclass's method wins over an interface's, as in Java.
- A call through an override of a generic parent's method gets no link, until #824.
- A type that extends or implements a nested type by its bare name, or any type by its full name (`a.b.Node`), links to it.
- No ID changes. A store gains the links when its sources are next parsed; the release note says so.

Trial on osh-core `235c0ea`, not committed, against `main` at `1e5b99d`: every link between two entities, in byte order.

| | before | lost | gained | after |
|---|---|---|---|---|
| interface extends | 0 | 0 | 306 | 306 |
| class extends / implements | 929 / 550 | 0 / 0 | 276 / 63 | 1,205 / 613 |
| calls | 22,100 | 13 | 1,012 | 23,099 |

Nine lost calls were wrong and now have the right target. For example, `SWEData` calls `getEncoding()`, which its
superclass declares, and `main` links it to an interface that `SWEData` also implements. The other four are right links,
given up by the owner's choice until #824: each calls a method that overrides a generic parent's, such as
`IDataStreamStore.add`. No other link is lost or changes target. The 45 interface parents still without a link are
outside osh-core. Of the 31 calls the issue's trial lost, all right, 27 are kept. Parsing took about 7% longer (11.1 s
against 10.4 s), timed with the generic matching since dropped; not timed again.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **A superclass's method wins over an interface's (recommended).** This decides the link when a class inherits one method from both sides. It corrects the nine wrong links above. Only adding the parents, without this rule, loses 31 right links.
- **A call through an override of a generic parent's method gets no link, until #824 (the owner chose it on 2026-12-20).** `interface Store extends Repo<User> { void save(User u); }` overrides `Repo<T>.save(T)`, but the two are written differently, so a call to `save` sees two methods. Four right links on osh-core are lost and 13 are not gained.
- **Nested and full names are fixed for classes too, not only interfaces (recommended).** The same lookup serves all three clauses. On `main`, `class C extends Node` ignores a `Node` nested beside it, and can link to another file's `Node`. Fixing interfaces alone leaves 339 links missing on osh-core.
- **A parent written as `Outer.Inner` stays without a link, in its own issue, #825 (recommended).** It has none today. osh-core has six such clauses that name its own types, all on classes. Fixing it would also change calls on variables declared that way, which needs its own comparison.

## Non-goals

- What a record or enum declares, and calls on one (#819).
- Matching an override of a generic parent's method (#824), and parents written as `Outer.Inner` (#825).
- Parents and calls from the test tree to the main tree (#808) and across repositories (#682).
- Choosing between overloads that take the same number of arguments.

## Risk

A parent outside the source tree is still ignored, as today, so a method it overrides links to the parent that is
indexed. Until #824, "who calls this?" on a method that overrides a generic parent's misses calls made through the
overriding type. Two unrelated parent interfaces that declare one method at the same distance give no link.

## Consumers

SemTeams and SemDragon agents through `code_context` and `code_impact`.
