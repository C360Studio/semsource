## MODIFIED Requirements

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
  return type, even in its own file, a new expression, a field or variable type, a type argument such as Promise<T>,
  a use inside a body, an extends or implements in a Svelte script, or a use through an unresolved package import or
  from another repository (#799)."

#### Scenario: The unlinked type text

- **THEN** it reads "This index links no use of a TypeScript or JavaScript type alias or enum, or of a Svelte
  interface or type alias: an extends or implements naming it, a parameter or return type, a field or variable type
  and a use inside a body are not linked (#799)."

#### Scenario: The component text

- **THEN** it reads "This index links a Svelte component only to the components whose markup renders it as <X />
  through a default import whose specifier itself ends in .svelte and names its file in the same tree: relative, or
  through $lib or tsconfig or jsconfig paths. It never links an import whose specifier does not end in .svelte, even
  one a paths alias maps to the file, a component from a package, a dotted tag such as <UI.Button>, a dynamic
  component, an import { default as X }, a use outside markup such as mount(App), or a use from another repository."

#### Scenario: The text for every other kind

- **THEN** it reads "This index links no use of this kind of TypeScript, JavaScript or Svelte symbol (#799)."

#### Scenario: A method called on a value

- **GIVEN** a TypeScript method `load` called only as `store.load()`
- **WHEN** `code_impact` resolves `load`
- **THEN** its dependents list no caller, carry `"complete": false`, and the note holds the function text

#### Scenario: A component rendered by another

- **GIVEN** `Button.svelte`, and `App.svelte` whose script default-imports `./Button.svelte` and whose markup renders
  `<Button />`
- **WHEN** `code_impact` resolves `Button`
- **THEN** its dependents list `App` under `referenced_by`, carry `"complete": false`, and the note holds the
  component text

#### Scenario: A component imported through a paths alias

- **GIVEN** a `jsconfig.json` mapping `@ui/*` to `./*`, and `App.svelte` importing `@ui/Button.svelte` and rendering
  `<Button />`
- **WHEN** `code_impact` resolves `Button`
- **THEN** its dependents list `App` under `referenced_by`; with `@button` mapped to `./Button.svelte` and imported as
  `@button`, in a `tsconfig.json` or a `jsconfig.json`, they list none, and the note holds the component text either way

#### Scenario: A failed read keeps the note

- **WHEN** the neighbors read of a TypeScript, JavaScript or Svelte seed fails
- **THEN** its dependents carry `"complete": false` and a note ending with its kind's text
