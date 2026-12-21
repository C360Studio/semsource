# A Java call through an override of a generic parent's method links to the override

Approved-by:
Judged-by: codex (gpt-6.3-astra, medium) sha256:30a742ef58c5

Track: quick (one capability, `code-call-graph`; one Requirement's scenarios change, none added; no exported surface,
boot path or gate file). Implements #824.

## Why

`interface Users extends Repo<User> { void save(User u); }` overrides `Repo<T>.save(T)`. The parser compares the
parent's parameter erased (`Object`) against `User`, sees two one-argument methods, and links neither. "Who calls
this?" on `Users.save` misses every call made through a `Users`. #813 kept this limit by the owner's choice until now.

## What Changes

- Each ancestor the call walk reaches carries the type arguments its child wrote (`Repo<User>` binds `T` to `User`),
  through any number of generic levels, through superclass chains, and through a child's own variable (`Mid<U>
  extends Base<U>`). A parent's parameter typed by a bound variable is compared as the argument, resolved in the file
  that wrote it. For a substitution, the parent is discarded only when the child signature matches the adapted parent
  signature or is itself the erasure of that signature. Enough argument and variable identity is kept to prove the
  match; equal erasures alone are insufficient. When uncertain both candidates stay, giving no same-arity link.
  Declaration IDs and receiver binding are unchanged.
- A raw supertype (`extends Base`) binds nothing, so its methods stay erased and a namesake is an overload, as in Java.
- A method's own type parameter (`<T> void put(T t)`) is never replaced. No ID changes.

Trial on osh-core `235c0ea` against `origin/main` `b8547c7`, every link to an entity, in byte order:

| | before | lost | gained | after |
|---|---|---|---|---|
| calls | 23,097 | 0 | 17 | 23,114 |
| extends / implements | 1,511 / 613 | 0 / 0 | 0 / 0 | 1,511 / 613 |

All 17 were read against the source and are right. They include the four #813 gave up
(`IDataStreamStore.add`, `ICommandStreamStore.add`, two `AbstractModule.init`), and 13 more such as
`DataStreamFilter.test(IDataStreamInfo)` overriding `ResourceFilter<T>.test(T)`. No link changes target. Parse time 12.0 s on both.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **A generic parent's method counts as overridden once its type is filled in (recommended; the judge scheduled it on
  #824).** A call through `Users` links to `Users.save`. A same-arity method beside an inherited generic one still gives
  no link, and an argument whose type cannot be known gives no link. Equal erasures alone are not an override:
  `save(List<Integer>)` beside `Repo<List<String>>`, `save(B)` beside `Repo<A>` with one bound, and a method-generic
  `<U extends User> save(U, Class<U>)` beside `Store<User>.save(T, Class<?>)` each keep both, so no link.
- **A raw supertype keeps the parent's methods erased (recommended).** This is Java's rule; filling the bound in
  instead could pick an overload as an override.
- **The type arguments written on a receiver's declared type are not used (recommended).** `Repo<User> r; r.save(u)`
  still links to `Repo.save`, which is the one declaration; nothing reads `<User>` off a variable.

## Non-goals

- `Outer.Inner` parents (#825), and the other accepted limits #826 and #828.
- Choosing between overloads that take the same number of arguments.
- Type arguments a parent outside the source tree would pass on.

## Risk

A wrong argument would invent an override. Mitigation: the parent is discarded only on a proved match of the adapted
signature, never on equal erasures, and the sibling shapes (class and interface parents, chains, private intermediates, raw types,
wildcards, nested generics, arrays and varargs of `T`) are fixtures checked with javac before review.

## Consumers

SemTeams and SemDragon agents through `code_context` and `code_impact`.
