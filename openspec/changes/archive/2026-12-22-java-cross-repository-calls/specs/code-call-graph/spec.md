## ADDED Requirements

### Requirement: Java calls into another indexed repository resolve to that repository's admitted entity

A call on a type proved outside the tree and declared once by exactly one other Java path of its authority SHALL
link the one explicit candidate that path admitted and its argument count selects, reading neither the pinned
version nor the peer's disk. Withhold peer method selection when an unread ancestor could supply a competing method.
Constructors are never inherited and remain eligible under the same unique-arity and admission rules. Otherwise no
edge SHALL go to another repository.

#### Scenario: A method an imported interface inherits

- **GIVEN** repository B declares `org.b.api.IModule` with `String getId()` and `org.b.api.ISensor extends IModule`,
  and repository A, indexed under the same authority, imports `org.b.api.ISensor`
- **WHEN** a method in A calls `s.getId()` on a parameter `ISensor s`
- **THEN** its `calls` include the entity ID B admitted for `IModule.getId()`

#### Scenario: Overloads select by argument count

- **GIVEN** B's `org.b.data.Block` declares `double get(int)` and `double get()`
- **WHEN** A calls `b.get(0)` on a `Block b`
- **THEN** the edge targets B's `get(int)`
- **AND** when B declares two one-argument `get` overloads, `b.get(0)` emits no edge to B

#### Scenario: An implicit constructor takes part in selection

- **GIVEN** B declares `public record Key(String value) { public Key(int i) { this(String.valueOf(i)); } public Key()
  { this(0); } }`: implicit `Key(String)`, explicit `Key(int)` and `Key()`
- **WHEN** A calls `new Key("abc")`, `new Key(3)` and `new Key()`
- **THEN** neither one-argument call emits an edge, because two candidates accept one argument, and only `new Key()`
  links, to B's `Key()`

#### Scenario: A library ancestor withholds the peer type's methods

- **GIVEN** B declares `public class Log extends java.util.ArrayList<String> { public Log() {} public boolean
  add(int count) {…} }`
- **WHEN** A calls `log.add("x")` on a `Log log`, and `new Log()`
- **THEN** no edge targets B's `add(int)`, and `new Log()` targets B's `Log()`

#### Scenario: Ownership counts every declaring path

- **GIVEN** B declares `org.shared.Client` in two modules and C declares it once, each with `send()`
- **WHEN** A imports `org.shared.Client` and calls `c.send()`
- **THEN** no edge targets B's or C's `send()`
- **AND** with C alone, the edge targets C's `send()`, even when another method of C's `Client` was not admitted

#### Scenario: A split package's bare name never links

- **GIVEN** A and B both declare classes in package `org.x`, and only B declares `org.x.Helper` with `run()`
- **WHEN** a class of A in `org.x` calls `h.run()` on a `Helper h` without importing it
- **THEN** no edge targets B's `run()`
- **AND** with `import org.x.Helper;` the edge targets B's `run()`

#### Scenario: A nearer binding withholds the imported name

- **GIVEN** A imports `api.Client`, which B declares with `send()`
- **WHEN** A calls `c.send()` on `Client c` in a class extending a library `lib.Base` (whose member type `Client`
  javac binds), in `<Client extends Sender> void run(Client c)`, beside a local class `Client`, or where `Client`
  comes from `import static api.Outer.Client;`
- **THEN** no edge targets B's `Client.send()`

#### Scenario: A receiver declared twice keeps one proved type

- **WHEN** A declares `Client c` in two sibling blocks of one method and calls `c.send()`
- **THEN** the edge targets B's `send()` when both declarations prove `api.Client`, and none when one names
  another type

#### Scenario: B indexed after A

- **GIVEN** A was indexed before B's first view, and A's call to `org.b.data.Block.get(int)` had no edge to B
- **WHEN** B's first full pass is accepted
- **THEN** A's next full pass, or its re-link when A is indexed once (Java only, or Java and Go), emits the edge
- **AND** after B's source stops, A's next full pass emits no edge to B
