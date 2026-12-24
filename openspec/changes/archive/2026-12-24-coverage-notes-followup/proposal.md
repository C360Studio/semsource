# code_impact notes follow #852 and #853

Approved-by:

Track: quick (edits two scenario texts of one existing `fusion-gateway` Requirement and adds one scenario; no new
Requirement, no new surface, one capability).

## Why

PR #849 (#805) shipped coverage notes written before #852 and #853 merged; the owner chose to merge it and correct
the notes in one follow-up (PR #849, option B). Two texts are now wrong on main:

- The Svelte component text says no use is linked (#851). #852 links a rendered `<X />` through a default import of
  an in-tree `.svelte` file (`source/ast/svelte/parser.go:161-175`, `source/ast/ts/aliases.go:80-103`).
- The TS/JS hierarchy text says a parameter or return type from another file links to an entity that does not exist
  (#850). #853 links it to the defining file. Impact still lists no TS/JS/Svelte signature user: `signatureClient`
  drops those edges (`processor/code-context/signature_filter.go:30-69`).

## What Changes

- The component text says what #852 links (the specifier itself ends in `.svelte`: relative, `$lib`, or tsconfig or
  jsconfig `paths`) and what its `shortcut:` leaves unlinked (package components, dotted tags,
  dynamic components, `import { default as X }`) plus uses outside markup and from another repository. No open issue
  covers those, so the text names none.
- The hierarchy text drops the #850 clause and keeps "even in its own file".
- One parse-through-impact test for the new scenario; the constants and literal tests follow the spec text.

## Non-goals

Linking anything new; the other notes.
