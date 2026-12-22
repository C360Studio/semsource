# code-reference-resolution delta

## MODIFIED Requirements

### Requirement: A Java signature or field type binds to the nearest scope or to nothing

A Java type and each method, constructor or field it declares SHALL be an entity it contains. A bare field, parameter
or return type SHALL bind the first type so named from the declaring type outward: each enclosing type's own
member type, else its nearest ancestors' visible one; then the file's top-level types. Two ancestors declaring it at
one depth, or an unreadable one first, SHALL give no edge. A built-in name binds alike; a miss, or a farther match a
nearer one may hide, proves nothing.

#### Scenario: A nested enum used in its own class binds
- **GIVEN** a file whose only top-level type is `class Job { enum Status { NEW } Status status; Status next(Status s) { return s; } }`
- **WHEN** it is parsed
- **THEN** `status` references `Job.Status`, and `next` has a `parameter` and a `returns` edge to it

#### Scenario: A nested type wins over a top-level namesake
- **GIVEN** `class Config {}` beside `class Server { static class Config {} Config cfg; class Inner { Config deep(Config c) { return c; } } }`
- **WHEN** the file is parsed
- **THEN** `cfg` and `deep` bind to `Server.Config` and nothing binds to the top-level `Config`

#### Scenario: An inherited member type binds across files
- **GIVEN** `Base.java` with `public class Base { public static class Node {} }`, and `Sub.java` with `class Node {}` and `public class Sub extends Base { Node get() { return null; } }`
- **WHEN** `Sub.java` is parsed
- **THEN** `get` returns `Base.Node`, by the ID built against `Base.java`

#### Scenario: A private member type is not inherited
- **GIVEN** the same files with `Node` declared `private` in `Base`
- **WHEN** `Sub.java` is parsed
- **THEN** `get` returns the top-level `Node` of `Sub.java`

#### Scenario: A nested record is an entity and binds over a top-level namesake
- **GIVEN** `class Line {}` beside `class Order { record Line(int n) {} Line first; }`
- **WHEN** the file is parsed
- **THEN** `Order` contains the entity `Order.Line`, `first` references it, and nothing references the top-level `Line`

#### Scenario: A type nested in an interface is an entity and is inherited
- **GIVEN** `Codec.java` with `public interface Codec { enum Kind { JSON } }`, and `Json.java` with `class Json implements Codec { Kind kind; }`
- **WHEN** both files are parsed
- **THEN** `Codec` contains the public entity `Codec.Kind`, and `kind` references it by the ID built against `Codec.java`

#### Scenario: An annotation is an interface entity, nested or not
- **GIVEN** `@interface Info { @interface Field { enum Type { A } } }` as a file's only top-level type
- **WHEN** the file is parsed
- **THEN** the file contains the interface `Info`, `Info` contains the interface `Info.Field`, and that contains the enum `Info.Field.Type`

#### Scenario: A name inherited from a class and an interface gives no edge
- **GIVEN** `class P { static class Kind {} }`, `interface Q { class Kind {} }` and `class Both extends P implements Q { Kind k; }`
- **WHEN** the file is parsed
- **THEN** `k` has no `references` edge to an entity

#### Scenario: An unreadable ancestor gives no edge
- **GIVEN** `class Node {}` beside `class Sub extends com.vendor.Base { enum Kind { A } Node node; Kind kind; }`, with `com.vendor.Base` outside the source root
- **WHEN** the file is parsed
- **THEN** `node` has no `references` edge to an entity, and `kind` references `Sub.Kind`

#### Scenario: A basic Java ancestor does not remove edges
- **GIVEN** `class Version implements Comparable<Version> { Version parent; }` and no in-tree `Comparable`
- **WHEN** the file is parsed
- **THEN** `parent` references `Version`

#### Scenario: What a record, enum, interface or annotation declares is an entity
- **GIVEN** `enum Status { NEW; private int n; Status() {} boolean open() { return true; } static class Map {} }`, `record Point(int x) { Point {} static int ZERO = 0; int twice() { return 2 * x; } }`, `interface Limits { int MAX = 10, MIN = 1; }` and `@interface Tag { String value(); }`
- **WHEN** the file is parsed
- **THEN** `Status` contains `n`, its constructor, `open` and `Map`; `Point` contains its constructor, `ZERO` and `twice`; `Limits` contains the public fields `MAX` and `MIN`; `Tag` contains the method `value`; and no entity exists for `NEW`, `Point.x()` or `Status.values()`

#### Scenario: A package type named like a java.lang type wins over it

- **GIVEN** `model/Boolean.java` with `public interface Boolean {}`, `model/Sink.java` with `public class Sink { public void put(Boolean value) {} }`, and `app/Child.java` with `public class Child extends model.Sink { public void put(Boolean value) {} public void go(model.Boolean value) { put(value); } }`
- **WHEN** they are parsed
- **THEN** `go` has no `calls` edge to `Child.put`, and a call on a `Boolean` receiver in package `model` binds `model/Boolean.java`'s interface

#### Scenario: A built-in name an unread ancestor could supply proves nothing

- **GIVEN** `app/Logger.java` with `public class Logger { public void log(Error e) {} }`, and `app/Screen.java` with `class Screen extends ext.Framework { static class Kid extends Logger { public void log(Error e) {} void go(java.lang.Error e) { log(e); } } }`, where `ext.Framework` is outside the tree
- **WHEN** they are parsed
- **THEN** `Kid.go` has no `calls` edge to `Kid.log`

#### Scenario: A built-in name another module's same package declares proves nothing

- **GIVEN** `model/Error.java` and `app/Logger.java` in the main source root of a module at `core/` or at `services/billing/core/`, `Logger` declaring `public class Logger { public void log(Error e) {} }`, and `other/src/main/java/model/Hub2.java` with `class Hub2 extends app.Logger { public void log(Error e) {} void go(java.lang.Error e) { log(e); } }`
- **WHEN** they are parsed
- **THEN** `Hub2.go` has no `calls` edge to `Hub2.log`

#### Scenario: A built-in name a nearer unread ancestor could supply does not bind a same-directory type

- **GIVEN** `app/Error.java` with `public class Error { public void report() {} }`, and `app/Screen.java` with `class Screen extends ext.Framework { void go(Error e) { e.report(); } }`, where `ext.Framework` is outside the tree and declares `public static class Error { public void report() {} }`
- **WHEN** they are parsed
- **THEN** `go` has no `calls` edge to `app/Error.java`'s `report`, and without `extends ext.Framework` it has one

### Requirement: A Java parent type binds as Java resolves its name

Java parents SHALL link to proved in-tree types. Search enclosing members innermost first, then file, imports,
package. For an imported nested type or the first type of a dotted name, stop if a nearer binding is possible,
including via an unread ancestor. Never retry uncertainty as a package. A first segment binding no type is a
package: bind the in-tree outer type it names. Resolve later members strictly. Other bare names, except built-in ones,
skip unread ancestors. Doubt SHALL give no edge.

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

#### Scenario: A Java parent named like a java.lang type in its own package

- **GIVEN** `model/Error.java` with `public class Error {}` and `model/Failure.java` with `class Failure extends Error {}`, and `app/Failure2.java` with `class Failure2 extends Error {}`
- **WHEN** they are parsed
- **THEN** `Failure` extends `model/Error.java`'s `Error` with no `builtin:` marker, and `Failure2` keeps `builtin:Error`
