# code-reference-resolution delta

## MODIFIED Requirements

### Requirement: A Java parent type binds as Java resolves its name

Java extends and implements SHALL link to proved in-tree types. Search enclosing members innermost first, then file,
imports and package. For an imported nested type or the first type of a dotted name, stop if a nearer binding is
possible, including through an unread ancestor. Never retry uncertainty as a package. A first segment binding no type
is a package: bind the in-tree outer type it names. Resolve later members strictly. Other bare names skip unread
ancestors. Doubt SHALL give no edge.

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
- **GIVEN** `lib/Events.java` with `public class Events { public interface Listener { void changed(); } }`, `app/Listener.java` with `interface Listener {}`, and `app/Subscriber.java` with `import lib.Events.Listener;` and `interface Subscriber extends Listener { default void notifyChange() { changed(); } }`
- **WHEN** `Subscriber.java` is parsed
- **THEN** `Subscriber` extends `Events.Listener`, by the ID built against `lib/Events.java`, and `notifyChange` calls `Listener.changed`

#### Scenario: A Java nested type written by its full name
- **GIVEN** `lib/Bus.java` with `public interface Bus { class Event {} void put(Event event); }`, and `lib/Stream.java` with `public interface Stream extends Bus { @Override void put(lib.Bus.Event event); default void forward(lib.Bus.Event e) { put(e); } }`, and `lib/Sub.java` with `class Sub extends lib.Bus.Event {}`
- **WHEN** they are parsed
- **THEN** `Sub` extends `Bus.Event`, by the ID built against `lib/Bus.java`, and `forward` calls `Stream.put`
