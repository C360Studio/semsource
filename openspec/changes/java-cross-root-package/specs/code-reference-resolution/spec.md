# code-reference-resolution delta

## MODIFIED Requirements

### Requirement: Java type resolution spans a repo's module source roots

Java SHALL probe other roots of the referrer's layout after its own; a full name under exactly one binds, under
several none and is not external. A same-package simple name SHALL bind in its own directory, then in its module's
roots its set compiles against (test: main, testFixtures; testFixtures: main), only when the occurrence excludes a
nearer binding. Doubt, several matches or one in another set SHALL give no edge, marker or signature proof. Discovery
SHALL be bounded and order-independent.

#### Scenario: Type imported from a sibling module resolves

- **GIVEN** `lib/core/src/main/java/a/Repo.java` declares `public class Repo`
- **AND** `app/src/main/java/x/Svc.java` imports `a.Repo` and references it
- **WHEN** `Svc.java` is parsed
- **THEN** the reference resolves to `Repo`'s entity ID built against
  `lib/core/src/main/java/a/Repo.java`

#### Scenario: Test sources reach main sources

- **GIVEN** `app/src/main/java/a/Repo.java` declares `Repo`
- **AND** `app/src/test/java/a/RepoTest.java` references `Repo`
- **THEN** the reference resolves, because a referrer under one standard layout
  still reaches roots of the sibling layout

#### Scenario: The same fully-qualified name in two modules resolves to neither

- **GIVEN** `m1/src/main/java/a/Dup.java` and `m2/src/main/java/a/Dup.java` both
  declare `a.Dup`
- **WHEN** a third module imports `a.Dup`
- **THEN** no edge is emitted for that reference, and it is NOT reported as an
  `external:` third-party type

#### Scenario: A flat repo layout is unaffected

- **GIVEN** a repository whose sources are not under a `src/<phase>/java` layout
- **THEN** resolution behaves exactly as before, probing the referrer's own root
  and the repository root only

#### Scenario: A same-package name in a test binds to its module's main source

- **GIVEN** `svc/src/main/java/org/u/ModuleUtils.java` declares `ModuleUtils.expand(String)`
- **AND** `svc/src/test/java/org/u/TestExpansion.java`, in package `org.u` with no import, calls `ModuleUtils.expand("x")`
- **AND** `other/src/main/java/org/u/ModuleUtils.java` declares the same type in another module
- **WHEN** `TestExpansion.java` is parsed
- **THEN** the call links to `expand` in `svc/src/main/java/org/u/ModuleUtils.java`

#### Scenario: A test class shadowing a main class binds to the test's own

- **GIVEN** `svc/src/main/java/org/u/Helper.java` and `svc/src/test/java/org/u/Helper.java` both declare `org.u.Helper`
- **WHEN** a test in `svc/src/test/java/org/u` calls `run()` on a `Helper`
- **THEN** the call links to the test's `Helper.run`, and main sources never bind a test class

#### Scenario: A same-package name the module cannot prove gives no edge

- **GIVEN** `org.u.Shared` declared under both `svc/src/main/java` and `svc/src/testFixtures/java`, and `org.u.ModuleUtils` under `svc/src/main/java`
- **WHEN** a test under `svc/src/test/java/org/u` calls a method of `Shared`, and a class under `svc/src/integrationTest/java/org/u` calls `ModuleUtils.expand`
- **THEN** neither call has an edge or a marker

#### Scenario: A cross-root match an unread ancestor could shadow gives no edge

- **GIVEN** `app/src/main/java/app/Listener.java` with `interface Listener { void changed(); }`, and `app/src/test/java/app/Screen.java` with `class Screen extends ext.Framework { static class K implements Listener { public void changed() {} } void go(Listener l) { l.changed(); } }`, where `ext.Framework` is outside the tree and declares a public nested `Listener` with `changed()`
- **WHEN** `Screen.java` is parsed
- **THEN** neither `Screen.K`'s parent nor `go`'s call links to `app/src/main/java/app/Listener.java`, and a proved same-type call in `Screen` keeps its link
