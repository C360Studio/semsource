## MODIFIED Requirements

### Requirement: Cross-file references resolve per-language to the defining file
The AST layer SHALL resolve a cross-file type reference — in Java, TypeScript/
JavaScript, and Go — against the **defining file's** repo-root-relative path using a
language-appropriate resolver, so the edge target byte-matches that definition.
Resolution stays per-file and filesystem-driven (no whole-project index) and
order-independent. TS/JS imports also resolve through the nearest tsconfig `paths`
and SvelteKit's `$lib`, for references and calls alike.

#### Scenario: Java import resolves to the package file
- **GIVEN** `a/b/Animal.java` defines `class Animal`
- **AND** `x/Dog.java` contains `import a.b.Animal;` and `class Dog extends Animal`
- **WHEN** `x/Dog.java` is parsed
- **THEN** `Dog`'s `extends` target equals `Animal`'s entity ID (built against `a/b/Animal.java`)

#### Scenario: Java same-package reference without an import
- **GIVEN** `a/b/Animal.java` and `a/b/Dog.java` share package `a.b`
- **AND** `Dog.java` contains `class Dog extends Animal` (no import — same package)
- **THEN** `Dog`'s `extends` target resolves to `Animal`'s entity ID via the referrer's package directory

#### Scenario: TS relative import resolves to the module file
- **GIVEN** `base.ts` exports `class Base`
- **AND** `client.ts` contains `import { Base } from './base'` and `class Derived extends Base`
- **WHEN** `client.ts` is parsed
- **THEN** `Derived`'s `extends` target equals `Base`'s entity ID (built against `base.ts`)

#### Scenario: TS `$lib` import resolves under a SvelteKit project
- **GIVEN** `ui/svelte.config.js` exists and `ui/src/lib/contracts/m.ts` exports `function parse()`
- **AND** `ui/src/lib/api/w.ts` imports `parse` from `$lib/contracts/m` and calls it
- **WHEN** `ui/src/lib/api/w.ts` is parsed
- **THEN** the caller's call target equals `parse`'s entity ID built against `ui/src/lib/contracts/m.ts`

#### Scenario: TS tsconfig `paths` import resolves
- **GIVEN** `tsconfig.json` sets `baseUrl` `.` and `paths` `{"@app/*": ["src/app/*"]}`, and `src/app/base.ts` exports `class Base`
- **AND** `src/x/client.ts` contains `import { Base } from '@app/base'` and `class Derived extends Base`
- **WHEN** `src/x/client.ts` is parsed
- **THEN** `Derived`'s `extends` target equals `Base`'s entity ID (built against `src/app/base.ts`)

#### Scenario: Go same-package cross-file embed
- **GIVEN** `a.go` defines `type Base struct{}` and `b.go` (same directory/package)
  defines `type Derived struct{ Base }`
- **WHEN** `b.go` is parsed
- **THEN** `Derived`'s `embeds` target equals `Base`'s entity ID (built against `a.go` with kind `struct`)

#### Scenario: Out-of-tree and out-of-scope references stay inert
- **WHEN** a reference resolves only via a bare/`node_modules` specifier, a
  fully-qualified stdlib/third-party name, a wildcard/star import, a re-export
  through a barrel/package, a namespace package, a `paths` entry inherited
  through tsconfig `extends`, or an alias whose target is missing or outside the
  source root
- **THEN** the reference is left `external:`/`builtin:`/inert — never mapped to a wrong in-tree entity
