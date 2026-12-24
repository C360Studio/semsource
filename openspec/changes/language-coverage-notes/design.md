# Design

Drafted by the developer run for #805 at `35dcede` (`claude`, `claude-opus-5-5`, `medium`).

## Context

- **The table.** `coverage` in `processor/code-context/dependents.go:359` maps (domain, kind) to a note and a test;
  `newDependents` copies the row's note onto every seed's page, and a missing row gives no note. Every row so far
  is `complete: false`. Impact walks incoming `calls`, `extends`, `implements`, `references`, `embeds`,
  `parameter`, `returns`, `receiver` and `uses` (`source/fusion/lens/code/code.go:103-122`).
- **What each parser links**, read at `35dcede` and checked by a probe parse where marked:
  - TS/JS and Svelte calls (`source/ast/ts/calls.go:13-21`, `:568-617`): `f()` on a same-file or in-tree imported
    function, `ns.f()` through a namespace import, `this.m()` on the class's own method. Inert: any other receiver,
    property chains, computed callees, call chains, re-export barrels past one hop, bare specifiers with no
    matching in-tree alias. Only function bodies are walked (`ts/parser.go:830`, `:950`, `:1092`;
    `svelte/parser.go:485`, `:645`), so top-level and Svelte markup calls give none (probe).
  - TS/JS types: `extends` targets a class (`ts/parser.go:726`) and `implements` and interface `extends` an
    interface (`:735`, `:865`), resolving imports (`imports.go:178`); a type alias named there gets an edge to an
    interface of its name, so a type alias or enum seed has no hierarchy user (probe). A Svelte script emits no
    `extends` (`svelte/parser.go:492-513`, probe). Parameter and return triples are stored (same-file only,
    `imports.go:205-230`; an imported `Foo` dangles, #850), but `signatureClient` drops every signature edge from a
    TS/JS/Svelte source (`processor/code-context/signature_filter.go:30-69`), so impact lists none. No field,
    variable or `new` edge.
  - Svelte component: `<Button />` builds the target in the referencing file (`svelte/parser.go:719-727`, probe:
    dangles, #851).
  - Java calls (`source/ast/java/calls.go:2239-2340`): unqualified and `this.` calls on the class or an ancestor,
    `x.m()` on a declared parameter, local or field, `Type.m()`, `new Type(...)`, each only when argument count
    picks one declaration (`calls.go:2335`, `:2369`; probe: `save(int)`/`save(String)` and `x.save(1)` give no
    edge). Inert: chains, `super`, field
    access receivers, `var`, method references, anonymous and local class bodies; only method and constructor
    bodies are walked (`parser.go:513`, `:664`), so field initializers and initializer blocks are not; a bare call
    resolves on the class only, so a static import is not. A call through `Base.m` links `Base.m`, never an override.
  - Java types: `extends`/`implements` resolve like a call's type (`resolveClass`, `imports.go:91-116`), qualified
    or in another file; methods by `receiver`. Field, parameter and return types (erased, generic arguments
    dropped) resolve only to a member type in scope or a same-file top-level type (`imports.go:125-150`); a
    qualified name is `external:`, a top-level type in another file dangles (probe: `p/App.java`'s field,
    parameter and return of `C` point at `java.type.p-App-java-C`, while `extends p.C` reaches `C`).
  - Python calls (`source/ast/python/calls.go:1-27`, `:324-325`): same-module and imported functions, `m.f()`
    through an imported module or alias, `self.`/`cls.` methods of the class itself. Inert: other receivers,
    inherited methods, instantiation, parameter defaults; only function bodies are walked (`parser.go:487`), so
    module top-level and class-body calls give none (probe: `self.m()` on a parent's `m`, `C().m()` and a
    top-level `helper()` give no edge).
  - Python types: base classes, methods by `receiver`, annotations on parameters, returns and module variables
    naming the class bare or through an imported module or alias (`imports.go:169-182`, `parser.go:976-984`;
    probe: `m.C` resolves in all three, while `Optional[C]`, `list[C]` and `C | None` give no edge to `C`).

## Goals / Non-Goals

Goals: every kind these parsers mint has a row whose note lists the uses its index never links and the issue that
would close each gap. Non-goals: as in the proposal.

## Decisions

- **D1. Three texts per family, plus TS/JS/Svelte's two extra.** Callable (function, method), type (Java class,
  interface, enum, record; Python class, dataclass) and other (const, var, file). TS/JS/Svelte splits its type text
  in two: a hierarchy text for TS/JS classes and interfaces, and an unlinked type text for TS/JS type aliases and
  enums and Svelte interfaces and type aliases; the Svelte component has its own. The exact texts are the spec delta's
  scenarios. A text lists gaps an ordinary repository hits; shapes the compiler rejects or that need a contrived
  layout are not listed (owner's real-world filter).
- **D2. One test per family**, as `TestImpactDependentsRustSeedsCarryNotes` does: every kind's row on a healthy read
  and on a failed read, `complete: false` both times. The test names go in each row's `test` field. The Java
  two-file fixture also runs through the parser into impact, so the type text is checked against real edges.

- **D3. A C seed stands in where a scenario needs a seed with no note.** Two current scenarios name a Python class
  for that; with these rows it carries the type text. A C function has no row. Each MODIFIED block repeats its
  requirement verbatim except that one seed.

## Risks / Trade-offs

- A text can go stale when a parser learns a new link. Mitigation: each text names the issue that would change it,
  and that issue's change edits the row and the scenario together.
- The notes are long. They follow the Rust texts' length; an agent reads them only on a short list.

## Migration Plan

None: the note is computed per request. Rollback is reverting the rows.

## Open Questions

None beyond the proposal's decisions.
