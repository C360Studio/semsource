# code_changes compares a method with the same type's method

Approved-by:
Judged-by: codex (gpt-6.3-astra, medium) sha256:f75cd0491147

Track: design (changes `version-change-detection` and `versioned-source-supersession`).

## Why

#761: `code_changes` matches a symbol between two versions by file, name, kind and package. Two types in one file that
each have a `Get` count as one symbol. One of the two is compared and the other is ignored, so a changed or deleted
method can be reported as unchanged, and a changed one can be reported that did not change.

Reproduced at b91d227 on real releases. "Ignored" is the number of symbols in the older version that `code_changes`
leaves out without saying so:

| Compared | Ignored | What the answer got wrong |
| --- | --- | --- |
| nats.go 1.52 and 1.56 | 282 of 4,246 | 10 changed or added methods missing; 29 of 49 added struct fields missing; 17 fields reported changed, 9 really did |
| testcontainers-go 0.40 and 0.45 | 55 of 1,529 | 8 changed or added methods missing |
| golang.org/x/tools 0.52 and 0.53 | 790 of 13,753 | 1 changed method and 2 changed fields missing |
| OSH core (Java) 2.0.3 and 2.0.7 | 1,982 of 27,896 | 7 added methods and 1 added field missing |

It is not only Go and not only methods. Struct fields, Java overloads and nested classes, TypeScript classes and
namespaces, and Python classes have the same fault.

## What Changes

- `code_changes` compares two symbols only when their entity IDs are the same apart from the part that names the source
  and version. The ID already tells same-named symbols apart in every language.
- The answer has the same fields. It can list several entries with one name and file; `from_id` and `to_id` tell them
  apart, and their order is now fixed.
- No entity ID changes, no reseed, no setting. It works on what is already stored.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Match by the entity ID (recommended).** This covers a method whose type is declared in another file and a method
  with no link to its type (125 in the Go releases above), because the ID names the type in both cases. The spec forbids
  reading the ID today; that rule would be narrowed to the part that names the source and version.
- **Changing a Java or C++ method's parameter types shows as one removed and one added (recommended).** Those languages
  put the parameter types in the ID. Today it shows as one changed entry, which is also what hides a deleted overload.
  In Go, TypeScript and Python it still shows as changed.
- **Fewer "unconfirmed" warnings (recommended).** For a removed or added method the note says today that it could not be
  confirmed. With the ID in the match it can be, so the warning stays only where a check failed, was skipped, or
  shortening for length leaves the other ID uncertain.
- **The on-request version links use the same match (recommended).** They share this code, so a newly written link no
  longer joins one type's method to another's. Nothing else about that pass changes, and wrong links already stored stay.

## Non-goals

- The on-request link pass itself: when it runs, its ordering, its listing, its stored links (#756, #497).
- Pairing a method that moved to another type or file. It stays one removed and one added.
- Naming the type in a field of its own in the answer.
- Methods of generic types need nothing here: since #759 (merged) their IDs name the type, so they are compared like
  any other method. Versions indexed before that fix keep the old IDs until they are indexed again.

## Consumers

SemTeams and SemDragon agents through the `code_changes` MCP tool, and `graph.query.versionDiff` over NATS and HTTP.
