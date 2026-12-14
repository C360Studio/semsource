# TypeScript imports through `$lib` and tsconfig `paths` resolve to the module file

Approved-by:
Judged-by: codex (gpt-6.3-astra, medium) sha256:44634d2f6964

Track: quick (modifies one existing `code-reference-resolution` Requirement; no new Requirement, no boot path,
durability or gate file; no `design_paths` are configured). Scope is #709's reshape of #704 (row #704, approved by
the owner at `sha256:cf544c819b09`, PR #710).

## Why

#704: `code_impact parseSourceManifest` lists no dependents, though `loadInventory`
(`ui/src/lib/api/workbench.ts:112`) calls it. The call imports from `$lib/contracts/sourceManifest`, and the TypeScript
resolver resolves only specifiers starting with `.` (`source/ast/ts/imports.go:263-266`), so the call becomes an
`external:` marker. `ui/src` writes 50 imports this way. The spec says a tsconfig path alias stays external
(`openspec/specs/code-reference-resolution/spec.md:154-158`). Inventory set 2005 misses I06 U1 for this reason.

## What Changes

- `resolveTSModulePath`, which every TypeScript/JavaScript and Svelte type reference and call resolution uses, also
  resolves a non-relative specifier through:
  1. the `compilerOptions.paths` of the nearest `tsconfig.json` or `jsconfig.json` above the importing file, inside the
     source root (`baseUrl` honoured; exact and one-`*` patterns; the longest matching prefix wins; its targets are
     tried in order);
  2. otherwise SvelteKit's `$lib` alias: `$lib` and `$lib/…` map to `src/lib` beside the nearest `svelte.config.*`
     above the importing file.
  The target is then probed exactly as a relative specifier is (extensions, then `index`), and a target outside the
  source root stays unresolved.
- A `code-reference-resolution` delta drops "a tsconfig path alias" from the inert list and adds the alias scenarios.
- No ID changes and no reseed: aliased imports gain edges the next time their files are parsed.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **`$lib` follows SvelteKit's default (`src/lib`), not `svelte.config`'s `kit.files.lib` or `kit.alias`
  (recommended).** Reading them means evaluating JavaScript. A project that moves `lib` gets no edge unless the
  default path also holds a module exporting the same name. The alternative, reading the generated
  `.svelte-kit/tsconfig.json`, fails on every fresh clone, which is how sources are ingested.
- **tsconfig `extends` is not followed (recommended).** Only the nearest config's own `paths` count; an inherited
  `paths` stays external, as today. Following `extends` adds package-name lookups into `node_modules`.
- **An aliased import whose target is missing keeps today's `external:` marker.** Making it inert is a separate
  change to three callers' relative-specifier checks.
- **No D1 coverage row for TypeScript (recommended).** TypeScript is still not covered: value uses, barrel re-exports
  and inherited aliases stay unrecorded, so `code_impact` keeps `complete: false` for TypeScript seeds. Adding the row
  without `recordsEveryUse` would add only a note.
- **Verified by a mini run of inventory set 2005** on a build of this change: I06 U1 found, no new wrong assertion.

## Non-goals

- Cross-repository TypeScript linking, `node_modules` packages, other bundler aliases (`$app`, Vite `resolve.alias`).
- Re-parsing importers when a `tsconfig.json` or `svelte.config.*` changes under watch.

## Consumers

Agents through `code_impact`, `code_context` and graph queries gain caller and reference edges into aliased modules.
