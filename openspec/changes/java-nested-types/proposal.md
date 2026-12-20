# Java records nested in a class, and types nested in an interface, are indexed

Approved-by: Coby Leuschke (2026-12-20) sha256:958c564249bf

Track: quick (one capability, one Requirement modified and none added, no exported surface, no path the review policy
lists as design). Implements #812.

## Why

`class Order { record Line(int n) {} Line first; }` is ordinary Java. Looking up `Order.Line` finds nothing, and
`first` silently links to nothing. The same holds for `enum Kind` in `interface Codec`, and for every annotation type.
#804 made these names hide an outer type of the same name, and left indexing them to this issue.

## What Changes

- Every class, interface, enum, record and annotation declared in a class, interface or annotation body becomes an
  entity contained by the type that declares it. A field, parameter or return naming one links to it.
- One list of type declarations serves the entities, the call index and the type lookup, so they cannot disagree.
- A type declared in an interface is marked public, as Java defines it.
- No existing ID changes. A store gains the entities when the source is next parsed; the release note says so.

Measured with a trial on osh-core `235c0ea`, comparing every edge between two entities, in byte order:

| | before | lost | gained |
|---|---|---|---|
| calls | 22,065 | 0 | 0 |
| field / parameter / return links | 73 / 159 / 211 | 0 / 0 / 0 | 20 / 9 / 6 |
| extends | 925 | 0 | 4 |
| types | 2,431 | 0 | 26 (12 classes, 4 enums, 10 interfaces, 9 of them annotations) |

Every gained link was read and is right, such as `CommandStatus.statusCode` to `ICommandStatus.CommandStatusCode`. The
corpus declares no record, so nested records are shown by tests only.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Annotation types, the top-level ones too (recommended).** An annotation such as `@interface DisplayInfo` is indexed as an interface, which is what Java calls it. #812 names only nested annotations, but a nested one needs its container: on osh-core seven of the eight nested annotations sit inside the top-level `DisplayInfo`, which is not indexed today either. The alternative is to index only those nested in a class or interface, one on osh-core.
- **What a record or enum declares goes to its own issue (recommended).** The methods, fields and constructors of a record or enum, and types declared inside one, stay absent from every answer, as today. Java users reach this already: osh-core's enums declare 35 methods, 13 constructors and 13 fields, and no type. Doing it here would also change call links, since calls to those methods would start to resolve. The issue would cover interface constants and annotation elements too, which are absent the same way.

## Non-goals

- `extends` and `implements` that name a nested type, and an interface's own `extends` (#813).
- Calls from tests to the main source tree (#808) and across repositories (#682).
- Links from a use of an annotation (`@DisplayInfo`) to its declaration.

## Risk

Two types of one name in one file make a call through that name resolve to nothing, as today for nested classes. More
names now count, so such a call can lose its link. osh-core has no case.

## Consumers

SemTeams and SemDragon agents through `code_context`, `code_search` and `code_impact`.
