# code-reference-resolution delta

## ADDED Requirements

### Requirement: A Java parent type binds as Java resolves its name

Each type in a Java `extends` or `implements` clause SHALL give an edge when it resolves in-tree. A bare name SHALL bind
to a member type that an enclosing type declares or inherits, innermost first, else to the file's, imported or
same-package type, and a full name to its file. An ancestor outside the source tree is passed over. A name inherited twice at one distance, and a
parent written as `Outer.Inner`, SHALL give no edge.

#### Scenario: A Java interface extends several interfaces
- **GIVEN** `A.java` with `interface A extends B, Repo<String> {}`, and `B.java` and `Repo.java` in the same package
- **WHEN** `A.java` is parsed
- **THEN** `A` has an `extends` edge to `B` and one to `Repo`, by the IDs built against their own files

#### Scenario: A Java parent nested beside its subtype
- **GIVEN** `Node.java` with `class Node {}`, and `Tree.java` with `class Tree { static class Node {} static class Leaf extends Node {} }`, in one package
- **WHEN** `Tree.java` is parsed
- **THEN** `Tree.Leaf` extends `Tree.Node`, not the `Node` of `Node.java`
