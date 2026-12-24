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
    matching in-tree alias.
  - TS/JS types: `extends`/`implements` resolve imports (`imports.go:178`); parameter and return types resolve
    same-file only (`imports.go:205-230`, probe: an imported `Foo` dangles, #850); `Promise<Foo>` keeps `Promise`
    (`cleanTSTypeName`). No field, variable or `new` edge.
  - Svelte component: `<Button />` builds the target in the referencing file (`svelte/parser.go:719-727`, probe:
    dangles, #851).
  - Java calls (`source/ast/java/calls.go:2239-2340`): unqualified and `this.` calls on the class or an ancestor,
    `x.m()` on a declared parameter, local or field, `Type.m()`, `new Type(...)`. Inert: chains, `super`, field
    access receivers, `var`, method references, anonymous and local class bodies; only method and constructor
    bodies are walked (`parser.go:513`, `:664`), so field initializers and initializer blocks are not; a bare call
    resolves on the class only, so a static import is not. A call through `Base.m` links `Base.m`, never an override.
  - Java types: `extends`/`implements`, field type, parameter and return type (erased, generic arguments dropped,
    `extractTypeReference`), methods by `receiver`; a qualified name is `external:` (`imports.go:131`).
  - Python calls (`source/ast/python/calls.go:1-27`): same-module and imported functions, `self.`/`cls.` methods of
    the class itself. Inert: other receivers, inherited methods, instantiation, parameter defaults (probe: `self.m()`
    on a parent's `m` and `C().m()` give no edge).
  - Python types: base classes, methods by `receiver`, bare-name annotations on parameters, returns and module
    variables (probe: `Optional[C]`, `list[C]`, `C | None` give no edge to `C`).

## Goals / Non-Goals

Goals: every kind these parsers mint has a row whose note lists the uses its index never links and the issue that
would close each gap. Non-goals: as in the proposal.

## Decisions

- **D1. Three texts per family, plus the Svelte component's.** Callable (function, method), type (class, interface,
  type, enum; Java and Python also struct) and other (const, var, file). The exact texts are the spec delta's
  scenarios. A text lists gaps an ordinary repository hits; shapes the compiler rejects or that need a contrived
  layout are not listed (owner's real-world filter).
- **D2. One test per family**, as `TestImpactDependentsRustSeedsCarryNotes` does: every kind's row on a healthy read
  and on a failed read, `complete: false` both times. The test names go in each row's `test` field.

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
