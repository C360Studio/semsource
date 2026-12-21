# code-call-graph delta

## MODIFIED Requirements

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

#### Scenario: An override of a generic parent's method links

- **GIVEN** `interface Repo<T> { void save(T t); }` and `interface Users extends Repo<User> { void save(User u); }`
- **WHEN** a method calls `users.save(u)` on a parameter `Users users`
- **THEN** it has one `calls` edge, to `Users`'s `save`, because `save(User)` overrides `save(T)` with `T` bound to `User`

#### Scenario: A type argument passes through a superclass chain

- **GIVEN** `class Base<T> { void save(T t) {} }`, `class Mid<U> extends Base<U> {}` and
  `class Leaf extends Mid<User> { void save(User u) {} }`
- **WHEN** a method calls `leaf.save(u)` on a parameter `Leaf leaf`
- **THEN** it has one `calls` edge, to `Leaf`'s `save`

#### Scenario: A raw supertype keeps the parent's method erased

- **GIVEN** the same `Base<T>` and `class RawImpl extends Base { void save(User u) {} }`
- **WHEN** a method calls `raw.save(u)` on a parameter `RawImpl raw`
- **THEN** it has no `calls` edge, because `save(User)` is an overload of `save(Object)`

#### Scenario: An overload beside an inherited generic method

- **GIVEN** the same `Repo<T>` and `interface Batches extends Repo<User> { void save(Batch b); }`
- **WHEN** a method calls `batches.save(u)` on a parameter `Batches batches`
- **THEN** it has no `calls` edge, because both methods take one argument

