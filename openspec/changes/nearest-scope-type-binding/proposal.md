# Code graph: Java and Python types bind to the nearest scope, else to nothing

Approved-by: Coby Leuschke (2026-12-19) sha256:8b66c647c98b

Track: design (adds two Requirements and touches `code-reference-resolution` and `fusion-gateway`). Implements #804.
The rule itself is settled: the owner approved D4 A of #717 ("#717: approve sha256:405b09886b21"). This change only
asks for the choices that rule left open.

## Why

A Java class that declares `enum Status` and a field `Status status` gets no link between the two, so asking what
depends on the enum silently omits the field. That is an ordinary file with one top-level class. When the file also
declares a top-level type of that name, the field links to the wrong one. Python reads its imports before its own
classes, so an annotation can link to the imported class when it means the local one. Because of these cases the code
tools drop every Java and Python "method of", "takes" and "returns" link (#718).

## What Changes

- **Java:** a bare field, parameter or return type is looked up outward from the declaring type, through each type's
  own and inherited member types, then among the file's top-level types. The first match gets the link.
- **Python:** an annotation's bare name links only when the module binds that name once and no enclosing class body
  binds it.
- **Code tools:** Java and Python join Go for `receiver_of`, `parameter_of` and `returned_by`. TypeScript does not.
- No entity ID changes. Stores need a reseed, and the release note says so.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Java classes that extend a basic Java type.** When a class extends or implements a type outside the indexed code, its fields and methods lose their links to other types in the file unless the class declares the type itself; you accepted that. We recommend one exception: a few basic Java types, such as `Exception` and `Comparable`, hold no nested types, so a class that extends only those keeps its links. Without it, links that are right today disappear.
- **Java records and types nested in interfaces.** When a field names a record nested in a class, or a type nested in an interface, it gets no link, because those types are not in the index at all today. It also stops linking to a same-named type elsewhere in the file. We recommend a separate issue to index them; doing it here adds new entities to this change.
- **Python base classes.** When a module uses one name for both an import and its own class, a later subclass links to whichever the name meant at that line. Today it always links to the import. We recommend fixing this here; leaving it keeps a wrong "extends" link.
- **Python star imports.** When a file has `from x import *`, its other names still link as if the star import brought in nothing of the same name. We recommend this, because the strict reading would remove every annotation link from such files.

## Non-goals

- Java types declared in another file and not inherited, and `extends`/`implements` naming a nested type.
- Quoted, dotted or subscripted Python annotations (`"Client"`, `m.Client`, `list[Client]`): unchanged.
- TypeScript's parameter and return links; per-language notes (#805); a type checker (#801, #802).

## Consumers

SemTeams and SemDragon agents through `code_impact` and `code_context`.
