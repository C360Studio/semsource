# Design

Drafted by the developer run for #807 at `5f26bc6` (`claude`, `claude-opus-5-5`, `medium`).

## Context

- `ParseGradle` (`handler/cfgfile/parsers.go:334`) scans line by line with `gradleDepRE` (`:328`): five names,
  quoted `g:n:v`, version mandatory. Both callers (`gradleEntityStates`, `entities.go:781`, and the legacy
  `gradleEntities`, `handler.go:565`) take `GradleDep{Configuration, Group, Name, Version}` unchanged.
- `newGradleDependencyEntity` (`entities.go:602`) keys the instance on `group:name` plus classifier/ext, never the
  version, and `appendValues` drops an empty value (`entities.go:851`): a versionless dep needs no entity change.
- Real input (osh-core `235c0eab`, all 17 `build.gradle` files): string notation, `'g:n:' + vaadinVersion`,
  `embeddedApi(project(':x')) { exclude group: ..., module: ... }`, `testFixturesImplementation`, `vaadin`. Outside
  `dependencies`, `osgi { manifest { attributes 'Bundle-Vendor': ... } }` and a pom block.

## Goals / Non-Goals

Goals: every external dependency an ordinary Groovy `build.gradle` declares in its `dependencies` block, under its own
configuration name. Non-goals: proposal § Non-goals.

## Decisions

### D1. A brace-depth scan finds `dependencies` blocks

Per line, a small scanner strips `//` comments and skips `/* */` spans and quoted text, then counts `{`/`}`. A line
whose code starts `dependencies {` (also inside `buildscript`, `subprojects`, `allprojects`) opens a block at the
current depth; it closes when depth falls back. A nested `constraints {` inside it is skipped the same way. A
declaration starting its own line inside a nested conditional counts.

### D2. One line grammar

`^\s*(<ident>)\s*\(?\s*(?:(?:platform|enforcedPlatform)\s*\(\s*)?<quote>(g):(n)(?::(rest))?<quote>(\s*\+)?`, with
`g` and `n` limited to `[A-Za-z0-9_.\-]+` (so `project(':x')`, URLs and `attributes 'K': v` cannot match). Then:
`rest` absent → version empty. Otherwise clear only the computed version: when the string is followed by `+`, or a
double-quoted `rest` holds `$`, the version part (up to the first `:` or `@` after it) is cleared and the classifier
and extension suffix are preserved for the existing entity builder, e.g. `$lwjglVersion:natives-linux` becomes
`:natives-linux` and `${v}@zip` becomes `@zip`; a literal `rest` is passed through as today, and
`newGradleDependencyEntity` cuts classifier and `@ext` unchanged. Map notation is a second expression: configuration,
optional `(`, then `group:`, `name:`, optional `version:` with quoted values in that order; the same computed-version
rule applies to map values, including concatenation (`version: '1.' + minor`).

## Risks / Trade-offs

- **More entities.** osh-core gains about 25 dependency entities; no measurable publish cost.
- **`classpath` deps.** A `buildscript { dependencies { classpath '...' } }` in a `build.gradle` now yields a
  dependency with configuration `classpath`. It is a declared dependency of the build, so it is kept.
- **Braces inside strings or GStrings** are skipped by the scanner; an unbalanced brace in a regex literal could end a
  block early. Accepted, marked with a `// shortcut:`.

## Migration Plan

None. IDs are unchanged; facts appear on each manifest's next publish.

## Open Questions

None beyond the proposal's decisions, each with a recommended option.
