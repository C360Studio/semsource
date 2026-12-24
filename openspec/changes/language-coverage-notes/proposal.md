# code_impact says what each language's index never links

Approved-by:
Judged-by: codex (gpt-6.3-astra, medium) sha256:934f3986633b

Track: design (adds three Requirements to `fusion-gateway`). It reuses the coverage table (#711, #709 D1 A) and the
Rust rows' shape (#681) unchanged: a note per language and kind, never `complete: true`.

## Why

#805 (#717 D6 A, owner: "#717: approve sha256:405b09886b21"): the coverage table has rows for Go and Rust only
(`processor/code-context/dependents.go:359-381`). A TypeScript, JavaScript, Svelte, Java or Python seed answers
`complete: false` with no note, so an agent cannot tell a short list from a missing mechanism. A TypeScript method
called as `store.load()` has no caller in the index, and nothing says so. This also lands the TypeScript row #704
promised.

## What Changes

- Coverage rows for every kind the TS/JS, Svelte, Java and Python parsers mint, each `complete: false` with a note
  read from the parser (design D1): a callable text, a type text and a "links no use" text per language family; for
  TS/JS/Svelte the type text splits into a hierarchy text and an unlinked type text, plus a Svelte component text.
- Each note names the open issue that would close the gap: #799 (TypeScript, JavaScript, Svelte), #801 (Java),
  #802 (Python), and the two resolver defects found while reading the parsers, #850 (an imported TypeScript
  parameter or return type) and #851 (a Svelte component used in markup).
- Two current scenarios that use a Python class as the seed with no language note ("A failed neighbors read is
  named", "Other seeds carry no note") use a C function instead (design D3); found when the rows broke their tests.
- No parser, ID or graph change; no reseed. The note appears on the next `code_impact` call after deploy.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **The two resolver defects stay separate issues and the notes disclose them (recommended).** Until #850 and #851
  land, a TypeScript type's note says a parameter or return type from another file is not linked, and a Svelte
  component's note says no use is linked. Alternative: fix both here, which turns a note-only change into parser
  work with its own tests and a reseed.
- **One text per family for TypeScript, JavaScript and Svelte (recommended).** The Svelte script runs the TS
  resolver (`source/ast/ts/calls.go:23-28`), so the gaps are the same; one text names all three languages.
  Alternative: three near-identical texts.
- **Kinds the index links nothing to get a row saying so (recommended), as Rust's do.** A TypeScript constant then
  says "This index links no use of this kind of TypeScript, JavaScript or Svelte symbol (#799)." Alternative: no row,
  and those seeds keep answering with no note.

## Non-goals

- Linking any use the notes name as missing (#799, #801, #802, #850, #851 own that); C and C++ rows; any row that
  records every use.
- Naming in the note which uses the cross-repository Java resolver (#682) does link: the Java text lists only gaps.
