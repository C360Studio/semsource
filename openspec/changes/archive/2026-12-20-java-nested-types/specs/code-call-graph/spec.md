# code-call-graph delta

## MODIFIED Requirements

### Requirement: Java calls to inherited methods resolve to the declaring ancestor

For Java sources, when a receiver's resolved type does not itself declare the invoked method, the AST layer SHALL follow
its `extends` and `implements` chain to the **nearest ancestor that declares it**. The walk SHALL be depth-capped and
cycle-safe, and SHALL stop without an edge when an ancestor's name cannot be resolved unambiguously to one in-tree file.
A call on a record or enum SHALL give no edge, because its own members are not indexed (#819).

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

#### Scenario: A call on a record or enum gives no edge

- **GIVEN** `interface Named { default String title() { return ""; } }`, `record Line(int n) implements Named {}`,
  `record Label(String title) implements Named {}` and `enum State implements Named { ON }`
- **WHEN** a method calls `title()` on a parameter of each of the three types
- **THEN** it has no `calls` edge for any of them, although `Line` and `State` inherit the method, until #819 indexes what
  a record or enum declares
