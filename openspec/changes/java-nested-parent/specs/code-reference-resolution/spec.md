# code-reference-resolution delta

## MODIFIED Requirements

### Requirement: A Java parent type binds as Java resolves its name

Each Java `extends` or `implements` type SHALL give an edge when it resolves in-tree. A bare name SHALL bind to a
member type an enclosing type declares or inherits, innermost first, else to the file's, imported or same-package type.
A dotted name whose first segment binds as a type SHALL bind each later segment as a member of the one before, else is
a full name. An ancestor outside the tree is passed over. An unproved segment, or a name inherited twice at one
distance, SHALL give no edge.

#### Scenario: A Java interface extends several interfaces
- **GIVEN** `A.java` with `interface A extends B, Repo<String> {}`, and `B.java` and `Repo.java` in the same package
- **WHEN** `A.java` is parsed
- **THEN** `A` has an `extends` edge to `B` and one to `Repo`, by the IDs built against their own files

#### Scenario: A Java parent nested beside its subtype
- **GIVEN** `Node.java` with `class Node {}`, and `Tree.java` with `class Tree { static class Node {} static class Leaf extends Node {} }`, in one package
- **WHEN** `Tree.java` is parsed
- **THEN** `Tree.Leaf` extends `Tree.Node`, not the `Node` of `Node.java`

#### Scenario: A Java parent written through its outer type
- **GIVEN** `Outer.java` with `class Outer { static class Inner {} }`, `Inner.java` with `class Inner {}`, and `Sub.java` with `class Sub extends Outer.Inner {}`, in one package
- **WHEN** `Sub.java` is parsed
- **THEN** `Sub` extends `Outer.Inner`, by the ID built against `Outer.java`, not the `Inner` of `Inner.java`

#### Scenario: A Java parent written through an outer type that inherits it
- **GIVEN** `Base.java` with `class Base { static class Inner {} }`, `Outer.java` with `class Outer extends Base {}`, and `Sub.java` with `class Sub extends Outer.Inner {}`, in one package
- **WHEN** `Sub.java` is parsed
- **THEN** `Sub` extends `Base.Inner`, by the ID built against `Base.java`
