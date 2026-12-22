## ADDED Requirements

### Requirement: Java calls into another indexed repository resolve to that repository's admitted entity

A Java call's receiver, static or `new` type that its occurrence binding proves to a canonical name outside the
caller's tree, and that exactly one other Java path under the same authority admitted, SHALL emit a `calls` edge to
the candidate that path's last accepted full pass admitted and the argument count selects. Any other binding, two
declaring paths, or no unique candidate SHALL emit no edge to another repository; neither the pinned version nor
the peer's disk SHALL be read.

#### Scenario: A method an imported interface inherits

- **GIVEN** repository B declares `org.b.api.IModule` with `String getId()` and `org.b.api.ISensor extends IModule`,
  and repository A, indexed under the same authority, imports `org.b.api.ISensor`
- **WHEN** a method in A calls `s.getId()` on a parameter `ISensor s`
- **THEN** its `calls` include the entity ID B admitted for `IModule.getId()`

#### Scenario: Overloads and constructors select by argument count

- **GIVEN** B's `org.b.data.Block` declares `double get(int)` and `double get()` and one constructor `Block(int)`
- **WHEN** A calls `b.get(0)` on a `Block b` and `new Block(3)`
- **THEN** the edges target B's `get(int)` and `Block(int)`
- **AND** when B declares two one-argument `get` overloads, `b.get(0)` emits no edge to B

#### Scenario: A canonical name two other repositories declare links nowhere

- **GIVEN** repositories B and C both admit `org.shared.Client` with `send()`
- **WHEN** A imports `org.shared.Client` and calls `c.send()`
- **THEN** no edge targets B's or C's `send()`

#### Scenario: A split package's bare name never links

- **GIVEN** A and B both declare classes in package `org.x`, and only B declares `org.x.Helper` with `run()`
- **WHEN** a class of A in `org.x` calls `h.run()` on a `Helper h` without importing it
- **THEN** no edge targets B's `run()`
- **AND** with `import org.x.Helper;` the edge targets B's `run()`

#### Scenario: B indexed after A

- **GIVEN** A was indexed before B's first view, and A's call to `org.b.data.Block.get(int)` had no edge to B
- **WHEN** B's first full pass is accepted
- **THEN** A's next full pass, or its re-link when A is indexed once, emits the edge to B's `get(int)`
- **AND** after B's source stops, A's next full pass emits no edge to B

#### Scenario: Unproved bindings never consult another repository

- **GIVEN** B admits `org.b.data.Block` with `get(int)`
- **WHEN** A reaches `Block` only through `import org.b.data.*;`, or its receiver name is declared twice in the
  method, or a nearer type variable named `Block` shadows it
- **THEN** no edge targets B's `get(int)`
