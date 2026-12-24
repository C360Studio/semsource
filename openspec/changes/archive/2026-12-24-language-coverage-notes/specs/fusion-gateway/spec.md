## ADDED Requirements

### Requirement: TypeScript, JavaScript and Svelte dependents disclose what the index omits

Each paged TypeScript, JavaScript or Svelte seed's `dependents` SHALL carry `"complete": false` and a `note` ending
with its kind's text, on healthy and incomplete reads. The function text SHALL serve functions and methods, the
hierarchy text TypeScript and JavaScript classes and interfaces, the unlinked type text TypeScript and JavaScript type
aliases and enums and Svelte interfaces and type aliases, the component text Svelte components, and the last text
constants, variables and files.

#### Scenario: The function text

- **THEN** it reads "This index links a TypeScript, JavaScript or Svelte function only to calls inside a function's
  body that name it: f() on a function of the same file or one imported from a module in the same tree, ns.f()
  through a namespace import, and this.m() on a method of the class itself. It never links a call at a file's or
  script's top level or in Svelte markup, a call on any other value, a call chain, a computed call, a call through a
  re-export past one hop, a function used as a value, or a call through an unresolved package import or from another
  repository (#799)."

#### Scenario: The hierarchy text

- **THEN** it reads "This index links a TypeScript or JavaScript class only to the classes that extend it, and an
  interface only to the classes that implement it and the interfaces that extend it. It never links a parameter or
  return type, even in its own file (one from another file also links to an entity that does not exist, #850), a new
  expression, a field or variable type, a type argument such as Promise<T>, a use inside a body, an extends or
  implements in a Svelte script, or a use through an unresolved package import or from another repository (#799)."

#### Scenario: The unlinked type text

- **THEN** it reads "This index links no use of a TypeScript or JavaScript type alias or enum, or of a Svelte
  interface or type alias: an extends or implements naming it, a parameter or return type, a field or variable type
  and a use inside a body are not linked (#799)."

#### Scenario: The component text

- **THEN** it reads "This index links no use of a Svelte component: a <Component /> in another component's markup is
  not linked (#851)."

#### Scenario: The text for every other kind

- **THEN** it reads "This index links no use of this kind of TypeScript, JavaScript or Svelte symbol (#799)."

#### Scenario: A method called on a value

- **GIVEN** a TypeScript method `load` called only as `store.load()`
- **WHEN** `code_impact` resolves `load`
- **THEN** its dependents list no caller, carry `"complete": false`, and the note holds the function text

#### Scenario: A failed read keeps the note

- **WHEN** the neighbors read of a TypeScript, JavaScript or Svelte seed fails
- **THEN** its dependents carry `"complete": false` and a note ending with its kind's text

### Requirement: Java dependents disclose what the index omits

Each paged Java seed's `dependents` SHALL carry `"complete": false` and a `note` ending with its kind's text, on
healthy and incomplete reads. The method text SHALL serve methods and constructors, the type text classes,
interfaces, enums and records, and the last text fields and files.

#### Scenario: The method text

- **THEN** it reads "This index links a Java method or constructor only to calls whose receiver it can read from a
  declaration: m() and this.m() in its own class or a subclass, x.m() on a declared parameter, local variable or
  field, Type.m(), and new Type(...). It never links a call among overloads that take the same number of arguments,
  a call made through an interface or superclass method it overrides, a call chain, super.m(), a field access such as
  this.x.m(), a var-declared variable, a method reference, a statically imported method, a call in a field
  initializer or initializer block, or a call inside an anonymous or local class (#801)."

#### Scenario: The type text

- **THEN** it reads "This index links a Java type to the types that extend or implement it and to its own methods. It
  links a field, parameter or return type naming it only when the type is declared in the same file or is a member
  type in scope. It never links a field, parameter or return type naming a top-level type from another file or by
  its package name, a type argument such as List<T>, a local variable, a new expression, a static call, an
  annotation, a cast or instanceof, or a use from another repository (#801)."

#### Scenario: The text for every other kind

- **THEN** it reads "This index links no use of this kind of Java symbol (#801)."

#### Scenario: A field typed with a class from another file

- **GIVEN** public class `C` in `p/C.java`, and `package p; class App extends p.C { C field; C run(C x) { return x;
  } }` in `p/App.java`
- **WHEN** `code_impact` resolves `C`
- **THEN** its dependents list `App` under `extended_by` and neither `field` nor `run`, carry `"complete": false`,
  and the note holds the type text

#### Scenario: A failed read keeps the note

- **WHEN** the neighbors read of a Java seed fails
- **THEN** its dependents carry `"complete": false` and a note ending with its kind's text

### Requirement: Python dependents disclose what the index omits

Each paged Python seed's `dependents` SHALL carry `"complete": false` and a `note` ending with its kind's text, on
healthy and incomplete reads. The function text SHALL serve functions and methods, the type text classes and
dataclasses, and the last text constants, variables and files.

#### Scenario: The function text

- **THEN** it reads "This index links a Python function only to calls inside a function's body that name it: f() on
  a function of the same module or one imported from a module in the same tree, m.f() through an imported module or
  its alias, and self.m() or cls.m() on a method of the class itself. It never links a call at a module's top level
  or in a class body, a call on any other object, self.m() on a method a parent class defines, a class
  instantiation, a function used as a value, a call in a parameter default, or a call from another repository
  (#802)."

#### Scenario: The type text

- **THEN** it reads "This index links a Python class only to its subclasses, its methods, and the parameters, return
  types and module variables annotated with its name, bare or through an imported module or its alias (m.C). It
  never links an instantiation, an annotation that wraps it such as Optional[C], list[C] or C | None, a use inside a
  body, or a use from another repository (#802)."

#### Scenario: The text for every other kind

- **THEN** it reads "This index links no use of this kind of Python symbol (#802)."

#### Scenario: A failed read keeps the note

- **WHEN** the neighbors read of a Python seed fails
- **THEN** its dependents carry `"complete": false` and a note ending with its kind's text

## MODIFIED Requirements

### Requirement: A dependents read that leaves a dependent out says so

If a batch fails or omits a source, the reply SHALL retain entries from successful reads and set `complete: false`
for each seed missing a dependent. A seed's `complete` SHALL be `true` only when its reads left nothing out **and**
the coverage table has a row for the seed's language and kind saying the index records every use of that kind; a
row MAY say so only when a named test shows it. A seed with no row, or with a row that does not say so, SHALL carry
`complete: false`.

#### Scenario: A read that left something out says so

- **WHEN** the seed's neighbors read reports a damaged entity, or one dependent does not hydrate
- **THEN** that seed's dependents carry `"complete": false`, and the dependents that were read are still listed

#### Scenario: A healthy read of a kind the index does not fully record

- **WHEN** `code_impact` resolves a Go constant or a Python class on a healthy read
- **THEN** its dependents carry `"complete": false`

#### Scenario: A row that records every use

- **GIVEN** a coverage row saying the index records every use of its language and kind
- **WHEN** `code_impact` resolves a seed of that kind on a healthy read
- **THEN** its dependents carry `"complete": true`, and on a failed read `"complete": false`

#### Scenario: The note opens with what a read left out

- **WHEN** a seed's reads leave something out, whatever its language
- **THEN** its note opens with each sentence below that applies, before every other sentence, and `total` counts only
  the dependents that were read; a seed whose reads left nothing out carries none of these sentences

#### Scenario: Dependents that did not hydrate are counted

- **WHEN** 50 of a seed's 195 dependents do not hydrate
- **THEN** its `total` is 145 and its note begins "Dependents that could not be read, so they are missing from entries
  and total: 50."

#### Scenario: A failed neighbors read is named

- **WHEN** a C function seed's neighbors read fails
- **THEN** its note is "The read of this symbol's dependents failed, so entries and total do not count them."

#### Scenario: Damaged entities are named

- **WHEN** a seed's neighbors read reports 2 damaged entities
- **THEN** its note begins "The index reported 2 damaged entities on this read, so dependents may be missing from
  entries and total."

### Requirement: Go interface dependents disclose what the index omits

Each paged Go interface seed's `dependents.note`, on healthy and incomplete reads, SHALL end with the interface
sentence, scoped to hand-resolved packages. `complete` SHALL be `false`. Go interfaces, structs, named types,
functions, methods, constants and variables carry a note.

#### Scenario: The interface sentence

- **THEN** it reads "In hand-resolved packages, this index can omit implementers declared in external test packages
  or build-constrained files, implementers outside the interface's own package and its importing packages, other
  interfaces with the same or a larger method set, and references in function signatures and bodies."

#### Scenario: A healthy read of a Go interface carries the note

- **GIVEN** `graph.Graphable` (a Go interface) with three indexed production and eight internal test implementers
  and a healthy graph
- **WHEN** `code_impact` is called with `{"query": "Graphable"}` and every page is followed
- **THEN** its dependents carry `"complete": false` and a `note` ending with that sentence, which no longer names test
  files in general, and the eight test handles appear under the `implemented_by` role with `test: true`

#### Scenario: A failed read of a Go interface keeps the note

- **WHEN** `code_impact` resolves a Go interface seed and its neighbors read fails
- **THEN** its dependents carry `"complete": false` and a `note` ending with that sentence

#### Scenario: Other seeds carry no note

- **WHEN** `code_impact` resolves a C function on a healthy read
- **THEN** its dependents carry no `note`
