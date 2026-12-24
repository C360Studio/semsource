## ADDED Requirements

### Requirement: TypeScript, JavaScript and Svelte dependents disclose what the index omits

Each paged TypeScript, JavaScript or Svelte seed's `dependents` SHALL carry `"complete": false` and a `note` ending
with its kind's text, on healthy and incomplete reads. The function text SHALL serve functions and methods, the type
text classes, interfaces, type aliases and enums, the component text Svelte components, and the last text constants,
variables and files.

#### Scenario: The function text

- **THEN** it reads "This index links a TypeScript, JavaScript or Svelte function only to calls that name it: f() on
  a function of the same file or one imported from a module in the same tree, ns.f() through a namespace import, and
  this.m() on a method of the class itself. It never links a call on any other value, a call chain, a computed call,
  a call through a re-export past one hop, a function used as a value, or a call through an unresolved package
  import or from another repository (#799)."

#### Scenario: The type text

- **THEN** it reads "This index links a TypeScript, JavaScript or Svelte type only to the classes and interfaces that
  extend or implement it, and to the functions in its own file that take or return it. It never links a new
  expression, a field or variable type, a parameter or return type written in another file (#850), a type argument
  such as Promise<T>, a use inside a body, or a use through an unresolved package import or from another
  repository (#799)."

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
  field, Type.m(), and new Type(...). It never links a call made through an interface or superclass method it
  overrides, a call chain, super.m(), a field access such as this.x.m(), a var-declared variable, a method reference,
  a statically imported method, a call in a field initializer or initializer block, or a call inside an anonymous or
  local class (#801)."

#### Scenario: The type text

- **THEN** it reads "This index links a Java type only to the types that extend or implement it, its own methods, and
  the fields, parameters and return types that name it. It never links a type argument such as List<T>, a local
  variable, a new expression, a static call, an annotation, a cast or instanceof, a type written with its package
  name, or a use from another repository (#801)."

#### Scenario: The text for every other kind

- **THEN** it reads "This index links no use of this kind of Java symbol (#801)."

#### Scenario: A failed read keeps the note

- **WHEN** the neighbors read of a Java seed fails
- **THEN** its dependents carry `"complete": false` and a note ending with its kind's text

### Requirement: Python dependents disclose what the index omits

Each paged Python seed's `dependents` SHALL carry `"complete": false` and a `note` ending with its kind's text, on
healthy and incomplete reads. The function text SHALL serve functions and methods, the type text classes and
dataclasses, and the last text constants, variables and files.

#### Scenario: The function text

- **THEN** it reads "This index links a Python function only to calls that name it: f() on a function of the same
  module or one imported from a module in the same tree, and self.m() or cls.m() on a method of the class itself. It
  never links a call on any other object, self.m() on a method a parent class defines, a class instantiation, a
  function used as a value, a call in a parameter default, or a call from another repository (#802)."

#### Scenario: The type text

- **THEN** it reads "This index links a Python class only to its subclasses, its methods, and the parameters, return
  types and module variables annotated with its bare name. It never links an instantiation, an annotation that wraps
  it such as Optional[C], list[C] or C | None, a use inside a body, or a use from another repository (#802)."

#### Scenario: The text for every other kind

- **THEN** it reads "This index links no use of this kind of Python symbol (#802)."

#### Scenario: A failed read keeps the note

- **WHEN** the neighbors read of a Python seed fails
- **THEN** its dependents carry `"complete": false` and a note ending with its kind's text
