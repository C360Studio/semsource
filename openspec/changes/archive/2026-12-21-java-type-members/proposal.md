# What a Java record or enum declares is indexed, and calls on one link again

Approved-by:
Judged-by: codex (gpt-6.3-astra, medium) sha256:2cf5a9584a5a
Track: design (changes `code-reference-resolution` and `code-call-graph`, two capabilities). Implements #819.

## Why
`enum Status { NEW; boolean open() { … } }` has no entity for `open`, so a lookup of `Status.open` finds nothing and
"who calls this?" misses its callers. The same holds for what a record declares, interface constants and annotation
elements. Since #817 a call on a record or enum gets no link, even to a method it inherits; the owner ruled on 2026-12-20
that this change restores those, before the next release.

## What Changes
- Each method, constructor, field and nested type of a record or enum is an entity its type contains, and so is each
  interface constant and annotation element. A call on a record or enum links to its own method, or to an interface
  method it truly inherits.
- What Java gives a record or enum with no declaration (accessors, the implicit canonical constructor, `values`,
  `valueOf`, and `java.lang.Record`'s or `Enum`'s `name()`, `equals` …) gives no link (D1). A declaration of the same
  signature wins.
- An interface constant, own or inherited, types a receiver like a field (D3): with `import com.alibaba.fastjson.JSON;`
  and an inherited constant `JSON`, `JSON.load()` goes through the constant, as Java binds it.
- No existing ID changes. A store gains the entities and links when its sources are next parsed.

Trial on osh-core `235c0ea`, not committed, against `main` at `470fb5d`; every edge in byte order (`LC_ALL=C`).

| | before | lost | gained | after |
|---|---|---|---|---|
| entities | 28,006 | 0 | 128 | 28,134 |
| calls to an entity | 23,037 | 0 | 21 | 23,058 |
| calls to an external type | 8,100 | 0 | 6 | 8,106 |

No edge is lost or changes target. New entities: 27 enum methods, 13 constructors, 13 fields, 60 interface constants, 15
annotation elements; the issue's other 8 enum methods sit in an enum constant's body (D4). The 21 new calls reach enum
methods (`SWEValidator` → `DataType.isIntegralType`); the 6 external ones go through `BigId`'s constants
`BASE32_ENCODING` and `BYTES_COMPARATOR`. osh-core has no record: tests show records. Parse time 11.3 s → 11.4 s.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **D1. A member Java supplies gives no link and hides an interface method of its signature (recommended).**
  `label.title()` on `record Label(String title) implements Named` runs the accessor, and `plain.name()` on an enum runs
  `Enum.name()`. Without the hiding both would link to `Named`, a wrong link.
- **D2. A compact constructor is the record's canonical constructor entity (recommended).** `new Point(1, 2)` links to
  it, and its body's calls count. Left out, its validation calls have no caller.
- **D3. Interface constants and record components type receivers like fields (recommended).** It fixes the `JSON` case
  and gives the 6 links above; the other option, no link through a constant, gives none. For array and varargs receivers introduced here, retain the name with no resolvable target. Never use the element type or fall back to a type import. Test an explicit record accessor returning ids.clone() and an array constant.
- **D4. Enum constants and an enum constant's body stay unindexed (recommended).** The body is an anonymous class, which
  no type indexes; identity for it is new work no issue asks for. Keep enum constants and their bodies unindexed. Reserve each constant name as an own receiver with no target before inherited fields or type imports. Test JSON.name() with the namesake import and assert no internal or external edge.

## Non-goals
- Entities for members with no declaration (record accessors, an implicit canonical constructor, `values()`), and D4.
- Choosing between overloads that take the same number of arguments; accepted limits #824, #825, #826, #828.

## Risk
A record constructor with as many parameters as components, of other types, sits beside the implicit canonical one, so a
`new` with that many arguments gives no link; so does a call to `equals(java.lang.Object)`, spelled unlike `Object`.

## Consumers
SemTeams and SemDragon agents through `code_context`, `code_search` and `code_impact`.
