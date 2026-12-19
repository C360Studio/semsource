## ADDED Requirements

### Requirement: A Java signature or field type binds to the nearest scope or to nothing

A bare Java field, parameter or return type SHALL bind to the first type of that name from the declaring type outward:
each enclosing type's own member type, else one visible to it from its nearest ancestors; then a top-level type of the
file. There SHALL be no edge when that match is not an entity or is declared by two ancestors at one depth, or when an
unreadable ancestor is reached first. A `java.lang` ancestor on the parser's built-in list counts as read.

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

#### Scenario: A shadowing type with no entity gives no edge
- **GIVEN** `class Line {}` beside `class Order { record Line(int n) {} Line first; }`
- **WHEN** the file is parsed
- **THEN** `first` has no `references` edge to an entity

#### Scenario: An unreadable ancestor gives no edge
- **GIVEN** `class Node {}` beside `class Sub extends com.vendor.Base { enum Kind { A } Node node; Kind kind; }`, with `com.vendor.Base` outside the source root
- **WHEN** the file is parsed
- **THEN** `node` has no `references` edge to an entity, and `kind` references `Sub.Kind`

#### Scenario: A basic Java ancestor does not remove edges
- **GIVEN** `class Version implements Comparable<Version> { Version parent; }` and no in-tree `Comparable`
- **WHEN** the file is parsed
- **THEN** `parent` references `Version`

### Requirement: A Python annotation binds only a name its module binds once

A Python parameter, return or module-variable annotation that is a bare name SHALL give an edge only when the module
binds that name exactly once and no enclosing class body binds it, for eager and postponed annotations alike. A star
import SHALL NOT count as binding a name. A base-class name bound more than once SHALL take its latest binding before
the class statement: an unconditional import or class binds, and anything else gives no edge.

#### Scenario: A class reusing an imported name
- **GIVEN** `from .base import Client`, then `class Client(Client)`, then `def wrap(x: Client) -> Client`, then `class Sub(Client)`
- **WHEN** the module is parsed, with or without `from __future__ import annotations`
- **THEN** the class extends `base.Client`, `wrap` has no `parameter` or `returns` edge, and `Sub` extends the module's own `Client`

#### Scenario: A reassigned import
- **GIVEN** `from .base import Other`, then `Other = int`, then `def alias(x: Other) -> Other`
- **WHEN** the module is parsed
- **THEN** `alias` has no `parameter` or `returns` edge to an entity

#### Scenario: A class-body name
- **GIVEN** a module-level `class Config` beside `class Server` whose body declares `class Config` and `def copy(self, c: Config) -> Config`
- **WHEN** the module is parsed
- **THEN** `copy` has no `parameter` or `returns` edge to an entity

#### Scenario: A name bound once still binds
- **GIVEN** `from .base import Client` and `from .extra import *`, then `def use(x: Client) -> Client`
- **WHEN** the module is parsed
- **THEN** `use` has both edges to `base.Client`

## MODIFIED Requirements

### Requirement: Type-dependency edge kind is inferred from syntactic position

The AST layer SHALL infer an edge's target kind from syntactic position where the grammar fixes it: a class `extends`
targets a class; `implements` and an interface `extends` target an interface. For a field, parameter, return or alias
type, a **same-file** definition SHALL resolve to its real kind, and a cross-file one of unknown kind SHALL stay inert
rather than guess. In Java and Python the nearest-scope requirements decide which definition a bare name denotes.

#### Scenario: implements targets an interface, extends targets a class
- **WHEN** a Java or TS class declares `extends Base` and `implements Iface`
- **THEN** the `extends` target is built with kind `class` and the `implements`
  target with kind `interface`, each matching its definition's kind segment

#### Scenario: interface extends targets an interface
- **WHEN** a Java or TS interface declares `extends Other`
- **THEN** the `extends` target is built with kind `interface`

#### Scenario: same-file unknown-kind reference resolves via the file's definitions
- **WHEN** a field/return type denotes a class/interface/enum defined in the same file
- **THEN** the reference resolves to that definition's real kind and its entity ID
