# code-call-graph delta

## MODIFIED Requirements

### Requirement: Java calls to inherited methods resolve to the declaring ancestor

For Java sources, when a receiver's resolved type does not itself declare the invoked method, the AST layer SHALL follow
its `extends` and `implements` chain, an interface's parents included, to the **nearest ancestor that declares it**. The
walk SHALL be depth-capped and cycle-safe; an ancestor not resolving to one in-tree file SHALL contribute nothing. A
record's or enum's member Java supplies undeclared SHALL give no edge and hide an interface method of its signature.

#### Scenario: Method inherited from a superclass

- **GIVEN** `Base.java` declares `void start()` and `Impl extends Base` does not
- **AND** a caller holds `Impl x` and calls `x.start()`
- **THEN** the call resolves to `start`'s entity ID built against `Base.java`,
  not against `Impl.java`

#### Scenario: Method declared on an implemented interface

- **GIVEN** `IModule.java` declares `void init()` and `Module implements IModule`
  declares it too
- **AND** a caller holds `IModule m` and calls `m.init()`
- **THEN** the call resolves to `IModule.init` — the declaration named by the
  receiver's declared type, not every implementor

#### Scenario: Ancestor chain that leaves the corpus

- **GIVEN** a receiver typed as a class whose superclass is a third-party type not
  present in the source tree, and the method is declared by neither
- **THEN** no call edge is emitted for that call site

#### Scenario: A call on a record or enum links to what it declares or truly inherits

- **GIVEN** `interface Named { default String title() { return ""; } default String name() { return ""; } }`,
  `record Line(int n) implements Named { public String title() { return "line"; } }`,
  `record Other(int n) implements Named {}` and `enum Plain implements Named { ON }`
- **WHEN** a method calls `title()` on a parameter of each type
- **THEN** the call on `Line` links to `Line.title`, and those on `Other` and `Plain` to `Named.title`

#### Scenario: A member Java supplies gives no edge

- **GIVEN** the same `Named`, `record Label(String title) implements Named {}` and `enum Plain implements Named { ON }`
- **WHEN** a method calls `label.title()`, `plain.name()`, `plain.ordinal()` and `Plain.valueOf("ON")`
- **THEN** none of the calls has an edge: the accessor and `Enum`'s methods run, not `Named`'s

#### Scenario: Method declared by a parent of an interface

- **GIVEN** `interface B { void m(); }` and `interface A extends B {}`
- **WHEN** a method calls `a.m()` on a parameter `A a`
- **THEN** it has one `calls` edge, to `B`'s `m`

### Requirement: Java constructor calls emit edges to the constructor entity

For Java sources, `new Type(...)` SHALL emit a call edge to `Type`'s constructor
entity when `Type` resolves to an in-tree file that declares an explicit
constructor. A `new Type(...)` whose target declares no explicit constructor (the
implicit default constructor, which has no entity) SHALL emit no edge. A record's compact constructor SHALL be its
canonical constructor, with the record's components as parameters; an implicit canonical constructor SHALL give no edge.

#### Scenario: Instantiating a class with an explicit constructor

- **GIVEN** `Repo.java` declares `public Repo(String path)`
- **AND** a method body contains `new Repo("/tmp")`
- **THEN** the calling method's `calls` includes the `Repo` constructor's entity ID

#### Scenario: Instantiating a class with only a default constructor

- **GIVEN** `Plain.java` declares no constructor
- **WHEN** a body contains `new Plain()`
- **THEN** no call edge is emitted (no constructor entity exists to target)

#### Scenario: Instantiating a record

- **GIVEN** `record Point(int x, int y) { Point { check(x); } Point(int x) { this(x, 0); } static void check(int v) {} }` and
  `record Size(int w) { Size(String s) { this(1); } }`
- **WHEN** a body contains `new Point(1, 2)`, `new Point(1)` and `new Size(1)`
- **THEN** the first links to the compact constructor, which calls `check`, the second to `Point(int)`, and the third has
  no edge

### Requirement: Java instance calls resolve through declared receiver types

For Java, a call `x.m(...)` where `x` is a local, parameter or field (an interface constant or record component
included) with an explicit declared type SHALL resolve `m` against that type with the own-class walk, and SHALL give no
edge when the type cannot be bound in-tree, is generic or inferred, or two candidates declare `m` at one depth. A
resolved edge MUST byte-match the callee's entity ID.

#### Scenario: Local-variable receiver resolves

- **GIVEN** a Java method declares `ModulePermissions p = ...` and calls `p.cloneAsTemplatePermission(...)`
- **AND** `ModulePermissions` declares `cloneAsTemplatePermission` in-tree
- **WHEN** the file is parsed
- **THEN** the calling method's `calls` includes the entity ID of
  `ModulePermissions.cloneAsTemplatePermission`, and `code_impact` on that method names the caller

#### Scenario: Ambiguous or unbindable receivers stay inert

- **WHEN** the receiver's declared type is not defined in-tree, is a type variable, or two
  ancestors at equal depth declare the method
- **THEN** no call edge is emitted for that call site

#### Scenario: An inherited interface constant wins over an imported type

- **GIVEN** `interface Codes { Helper JSON = new Helper(); }`, an in-tree `class Helper { void help() {} }`, and
  `class Use implements Codes` that imports `com.alibaba.fastjson.JSON` and calls `JSON.help()`
- **WHEN** the file is parsed
- **THEN** the call links to `Helper.help`, not to the imported `JSON`
