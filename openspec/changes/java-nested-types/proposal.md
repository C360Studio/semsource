# Java records nested in a class, and types nested in an interface, are indexed

Approved-by:
Judged-by: codex (gpt-6.3-astra, medium) sha256:3aecb1962935

Track: design (changes `code-reference-resolution` and `code-call-graph`, two capabilities). Implements #812. First
approved as `quick` at sha256:958c564249bf; review of PR #817 added the limit on calls below.

## Why

`class Order { record Line(int n) {} Line first; }` is ordinary Java. Looking up `Order.Line` finds nothing, and
`first` silently links to nothing. The same holds for `enum Kind` in `interface Codec`, and for every annotation type.
#804 made these names hide an outer type of the same name, and left indexing them to this issue.

## What Changes

- Every class, interface, enum, record and annotation declared in a class, interface or annotation body becomes an
  entity contained by the type that declares it. A field, parameter or return naming one links to it.
- One list of type declarations serves the entities, the call index and the type lookup, so they cannot disagree.
- A type declared in an interface is marked public, as Java defines it.
- In a call, a nested type's bare name means it only inside the type that declares or inherits it, as for field types.
- A call on a record or enum gives no link until #819, which must merge before the next release.
- No existing ID changes. A store gains the entities when the source is next parsed; the release note says so.

Measured on osh-core `235c0ea` at `76bd74f`, comparing every edge between two entities, in byte order:

| | before | lost | gained |
|---|---|---|---|
| calls | 22,065 | 0 | 35 |
| field / parameter / return links | 73 / 159 / 211 | 0 / 0 / 0 | 68 / 13 / 16 |
| extends | 925 | 0 | 4 |
| types | 2,431 | 0 | 26 (12 classes, 4 enums, 10 interfaces, 9 of them annotations) |

No link changes target. The gained calls go through a type that an enclosing class inherits. The gained links were
listed and a sample was checked against the source. The corpus declares no record, so tests alone cover records.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Annotation types, the top-level ones too (recommended).** An annotation such as `@interface DisplayInfo` is indexed as an interface, which is what Java calls it. #812 names only nested annotations, but a nested one needs its container: on osh-core seven of the eight nested annotations sit inside the top-level `DisplayInfo`, which is not indexed today either. The alternative is to index only those nested in a class or interface, one on osh-core.
- **What a record or enum declares goes to its own issue (recommended).** The methods, fields and constructors of a record or enum, and types declared inside one, stay absent from every answer, as today. Java users reach this already: osh-core's enums declare 35 methods, 13 constructors and 13 fields, and no type. Doing it here would also change call links, since calls to those methods would start to resolve. #819 covers interface constants and annotation elements too, which are absent the same way.

- **A call on a record or enum has no link until then (recommended; the owner chose it on 2026-12-20).** This holds also when the type truly inherits the method from an interface. Today a top-level one gets that link, but it gets the same link when it declares the method itself, which is wrong. A missing answer is kept over a wrong one until #819 can tell them apart. osh-core loses no link.

## Non-goals

- `extends` and `implements` that name a nested type, and an interface's own `extends` (#813).
- Calls from tests to the main source tree (#808) and across repositories (#682).
- Links from a use of an annotation (`@DisplayInfo`) to its declaration.

## Risk

Until #819, "who calls this?" on an interface method misses calls made through a record or enum. For a call, an ancestor
outside the source tree is still ignored, as today, so a nested type it declares can go unseen.

## Consumers

SemTeams and SemDragon agents through `code_context`, `code_search` and `code_impact`.
