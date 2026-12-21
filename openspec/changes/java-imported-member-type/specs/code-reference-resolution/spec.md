# code-reference-resolution delta

## MODIFIED Requirements

### Requirement: A Java parent type binds as Java resolves its name

Each Java `extends` or `implements` type SHALL give an edge when it resolves in-tree. A bare name SHALL bind to a
member type an enclosing type declares or inherits, innermost first, else to the file's, imported or same-package type;
an imported nested type binds as a dotted name's first type. A dotted name's first type SHALL bind only where no nearer
binding is possible, never retried as a package; later segments bind as strict members. An ancestor outside the tree
is passed over. Doubt SHALL give no edge.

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

#### Scenario: A Java dotted parent whose first segment an unread ancestor could supply
- **GIVEN** `app/Options.java` with `class Options { static class Builder {} }`, and `app/Screen.java` with `class Screen extends lib.Framework { static class Custom extends Options.Builder {} }`, where `lib.Framework` is outside the tree
- **WHEN** `Screen.java` is parsed
- **THEN** `Screen.Custom` has no edge to `app/Options.java`'s `Builder`

#### Scenario: A Java member inherited from outside keeps a marker only for an external outer
- **GIVEN** `JdkMap.java` with `abstract class JdkMap extends java.util.AbstractMap<String, String> {}`, and parents written `JdkMap.Entry<String, String>` and `java.util.Map.Entry<String, String>`
- **WHEN** they are parsed
- **THEN** `JdkMap.Entry` gives no edge and no marker, and the external outer keeps its `external:` marker

#### Scenario: A Java bare parent imported as a nested member type
- **GIVEN** `lib/Events.java` with `class Events { interface Listener { void changed(); } }`, `app/Listener.java` with `interface Listener {}`, and `app/Subscriber.java` with `import lib.Events.Listener;` and `interface Subscriber extends Listener { default void notifyChange() { changed(); } }`
- **WHEN** `Subscriber.java` is parsed
- **THEN** `Subscriber` extends `Events.Listener`, by the ID built against `lib/Events.java`, and `notifyChange` calls `Listener.changed`
