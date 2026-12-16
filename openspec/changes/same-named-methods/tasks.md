# code_changes compares a method with the same type's method: tasks

## 0. Approval

- [ ] 0.1 Hold: OPEN-Q proposal awaits owner approval

## 1. Tests that fail on main

- [x] 1.1 `processor/supersession/versiondiff_test.go`, literal IDs: both rows of #761's table, in both list orders
  (premise: `versiondiff.go:114` keeps one candidate per key); two same-named struct fields; a Java overload deleted.
- [x] 1.2 The same file: a type declared in another file, moved to another file between versions, and a method with no
  link to its type (build variants).
- [x] 1.3 `entityid`: the helper's answers for one instance under a longer system, literal: it fits, it is cut now, it was
  already cut, it was cut and trimmed. Each equals what `Build` stores there. A digest is not reused when the title
  explains it: `$` (the digest alone), `_get`, `deadbeef`, `$` with `-static`, `_connection` with `-setter`.
- [x] 1.3a `versiondiff_test.go`, `main` against a 40-hex pin in both directions, each symbol cut in one version only and
  unchanged: the private setter `_connection` (premise: `python/parser.go:400`), its deleter, the TypeScript getter `_x`
  (`ts/parser.go:653`), a Java overload, a `+page.svelte` component and file, and a plain name.
- [x] 1.3b `A.__init__` and `B.__init__`, `_get` on two Go types, and `_connection` setters in two classes, one changed
  body each: one `changed`, one `unchanged`, uncut and cut on one side. Premise: the hash of the name (`entityid.go:331`).
- [x] 1.3c One test runs every parser's forms through `Build` at two system lengths across the cut, so a form added
  to a probe file is covered without a rule for it, and checks that the title explains every whole ID ending in a
  hash, files apart, and no cut one. Three versions of different lengths group by symbol, with the longest one
  missing the symbol.
- [x] 1.3d The third ruling's case through the TypeScript parser: `$` on `Browser` and `BrowserContext` in one file, with
  its authority, project and path, `main` against a 40-hex pin. `BrowserContext.$` deleted: one `removed`, `Browser.$`
  `unchanged`. `BrowserContext.$` alone in one version and `Browser.$` alone in the other: one `removed`, one `added`.
  The same for `static $` on `A` and on `A.staticHost`. Each in both directions and both list orders.
- [x] 1.3e Two symbols of one version that claim one counterpart: the one with the full-text match gets it; with none,
  neither does, and both are counted unconfirmed. In both list orders, with literal IDs built for it.
- [x] 1.4 `versiondiff_confirm_test.go`: a miss confirms a method and a TypeScript function; an ID that does not
  fit on the other side, and one that ends in a hash when the other system is shorter, stay unconfirmed. An ID shortened
  alike on both sides is confirmed. Premise: `versiondiff_confirm.go:187`.
- [x] 1.5 Same-named entries come out in one order for every input order (premise: `versiondiff.go:182`).
- [x] 1.6 The link pass: two types' same-named methods give one link each, to the same type's method.

## 2. Implementation

- [x] 2.1 `entityid`: the helper (D2).
- [x] 2.2 `correspondence.go`: the key (D1). `versiondiff.go`: the order (D5). `versiondiff_confirm.go`: D4.
- [x] 2.3 Test fixtures whose IDs put the version in the wrong segment get real IDs; their assertions stay.

## 3. Documents

- [x] 3.1 `version-change-detection` and `versioned-source-supersession` deltas match what was built.
- [x] 3.2 `docs/integration/mcp-quickstart.md`, the `code_changes` row: same-named entries and the parameter-type case.
- [x] 3.3 Remove the two #761 known-limit entries PR #754 added: the sentence at `README.md:413` and the list item at
  `ROADMAP.md:1356`.

## 4. Verification

- [x] 4.1 `task verify` to the end; `-race -tags=integration` on `processor/supersession` and the version-diff and
  supersession tests in `internal/governance`; `scripts/ateam mutate` on the changed code.
- [x] 4.2 Recount both of the design's tables with the built code.

## 5. Archive

- [ ] 5.1 After the approving review record, move the change to `openspec/changes/archive/` in a document-only commit.

This change touches no gate file.
