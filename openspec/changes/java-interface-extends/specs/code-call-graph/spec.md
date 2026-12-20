# code-call-graph delta

## MODIFIED Requirements

### Requirement: Java calls to inherited methods resolve to the declaring ancestor

For Java sources, when a receiver's resolved type does not itself declare the invoked method, the AST layer SHALL follow
its `extends` and `implements` chain, an interface's parents included, to the **nearest ancestor that declares it**. The
walk SHALL be depth-capped and cycle-safe, and an ancestor whose name does not resolve to one in-tree file SHALL
contribute nothing. A call on a record or enum SHALL give no edge, because its own members are not indexed (#819).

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

#### Scenario: Method declared by a parent of an interface

- **GIVEN** `interface B { void m(); }` and `interface A extends B {}`
- **WHEN** a method calls `a.m()` on a parameter `A a`
- **THEN** it has one `calls` edge, to `B`'s `m`

## ADDED Requirements

### Requirement: The nearest Java ancestor follows Java's inheritance rules

For each signature, the walk SHALL take the nearest inherited superclass method first, skipping package-private methods
where inheritance crosses a package boundary. Among eligible interface declarations, it SHALL discard those overridden
by a more specific interface; if unrelated declarations remain, no edge, regardless of distance. Private methods, and an
interface's static ones, SHALL NOT be inherited.

#### Scenario: A superclass's method wins over an interface's

- **GIVEN** `class Base { public int id() { return 1; } }`, `class Mid extends Base {}`, `interface HasId { int id(); }` and
  `class Item extends Mid implements HasId {}`
- **WHEN** a method calls `item.id()` on a parameter `Item item`
- **THEN** it has one `calls` edge, to `Base`'s `id`

#### Scenario: An override of a generic parent's method gives no edge

- **GIVEN** `interface Repo<T> { void save(T t); }` and `interface Users extends Repo<User> { void save(User u); }`
- **WHEN** a method calls `users.save(u)` on a parameter `Users users`
- **THEN** it has no `calls` edge, although `save(User)` overrides `save(T)`, until #824

#### Scenario: An overload beside an inherited generic method

- **GIVEN** the same `Repo<T>` and `interface Batches extends Repo<User> { void save(Batch b); }`
- **WHEN** a method calls `batches.save(u)` on a parameter `Batches batches`
- **THEN** it has no `calls` edge, because both methods take one argument
