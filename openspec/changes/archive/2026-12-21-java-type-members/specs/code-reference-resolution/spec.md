# code-reference-resolution delta

## MODIFIED Requirements

### Requirement: A Java signature or field type binds to the nearest scope or to nothing

A Java type and each method, constructor or field a type declares SHALL be an entity its declarer contains. A
bare field, parameter or return type SHALL bind to the first type of that name from the declaring type outward: each
enclosing type's own member type, else its nearest ancestors' visible one; then the file's top-level types. Two
ancestors declaring it at one depth, or an unreadable one reached first, SHALL give no edge. A `java.lang` ancestor on
the parser's built-in list counts as read.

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
