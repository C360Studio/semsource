# A Java same-package type in another source root of its module binds

Approved-by:
Judged-by: codex (gpt-6, medium) sha256:61340498ff00

Track: quick (one capability, `code-reference-resolution`; one Requirement's text changes and three scenarios are
added; no Requirement added, no exported surface, boot path or gate file). Implements #808.

## Why

`src/test/java/org/sensorhub/utils` and `src/main/java/org/sensorhub/utils` are one package, and a test compiles
against main. But the package-local lookup (`resolveJavaTypeIn`, `imports.go:147-162`) probes only the referrer's own
directory, so on osh-core `TestVariableExpansion` is missing from `ModuleUtils.expand(String)`'s callers, every
`TestConfigValidator` test from `ConfigValidator`'s users, and four `src/testFixtures` subclasses from
`AbstractSensorModule`'s (#808). Imported names already search the module's other roots (`siblingSourceRoots`).

## What Changes

- The one package-local lookup (`resolveJavaTypeIn`'s same-package branch, now `packageFile`) also probes the same
  package path under the referrer's own module's other `src/<set>/java` roots that its set compiles against: `test`
  against `main` and `testFixtures`, `testFixtures` against `main`. The own directory still wins, as javac's own
  sources win over its classpath. Exactly one visible match binds; anything else is doubt.
- Doubt is carried to every consumer of that lookup, not reread: `bareClass` withholds the binding (no edge, no marker,
  and `paramType` compares it as unknown), `dottedOuter` reports doubt, `provenName` proves nothing and
  `isJavaLangType` does not read the name as `java.lang`. No other lookup is added; IDs are unchanged.

Trial on osh-core `235c0ea` against `be57046`, every entity and edge: +375 calls, +10 `extends`, 1 call retargeted,
1 lost, parse 12.8 s / 13.0 s. All gains are from `src/test` or `src/testFixtures` callers: 322 are direct uses of a
same-package type of the same module, 53 are inherited methods reached through a parent that now resolves (for example
`FakeSensor` → `AbstractSensorModule` → `AbstractModule.init`). The retarget moves
`sensorNet.getUniqueIdentifier()` from `ISystemDriver`'s declaration to `AbstractSensorModule`'s, the declaring class.
The loss is `FakeSensorNetOnlyFois.addFois` → `addFoi(int)`: the now-read `AbstractSensorModule.addFoi(IFeature)` has
the same arity, and the existing overload rule gives no link. A sample of the gains and every non-direct one were read
against source; none is wrong. 51 new parameter, field and return IDs are the existing inert same-file IDs (#825's
ruling); none names an entity.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Only `test` and `testFixtures` widen (recommended).** These are the Gradle and Maven conventions. A match under any
  other set (`integrationTest`, `jmh`, a `src/generated/java`) is doubt, so it gives no link, as does a set's own
  lookup there. Treating every non-`main` set as seeing `main` would link `integrationTest` too, but its classpath is
  build-configured. `main`'s lookup is unchanged, so production code never binds a test class.
- **The same name in `main` and `testFixtures` gives no link (recommended)**, as an import found under two roots does.
- **#834 is not covered.** Its builtin step (`bindWritten`, `parentIDs`) returns before any package lookup, so a test's
  unimported `Boolean` stays `java.lang` with or without this change. Its fix will consult this same lookup.

## Non-goals

- Inherited package-private fields across roots (`fieldVisibleToSubclass` compares directories: a missing edge, noted
  there); split packages across modules; generated sources outside `src/<set>/java`; overload selection.

## Risk

A wrong binding would give a wrong edge. The lookup binds only a file of the same declared package, in the referrer's
own module, in a set Java's build tools compile against; anything else withholds.

## Consumers

SemTeams and SemDragon agents through `code_context` and `code_impact`.
