# A Go function call's qualifier binds by the declared package name — tasks

## 0. Approval

- [ ] 0.1 Owner (or judge) approves `proposal.md` and the `code-call-graph` delta, revised to judge ruling
  7538632125 (No at `sha256:6e2219552cbf`).
  Hold: OPEN-Q proposal awaits owner approval

## 1. Repro (each fails on main unless marked a guard)

- [ ] 1.1 Parser: #642's fixture (caller `example.org/app` importing `example.org/driver/v2` and its own
  `example.org/app/sdk`, whose `decoy.go` declares `package localname`), with no replace, a replace covering the
  driver, and a `go.work`: `F`'s calls hold no `sdk/decoy.go` ID and no `external:example.org/app/sdk` marker.
  Expected values are literal IDs. Premise: `parser.go:655` keys `importMap` by last path segment.
- [ ] 1.2 Component (`processor/ast-source`): the same fixture before a checkout of `example.org/driver/v2` (declaring
  `package sdk`) registers, while it is registered and withheld, and after it stops, on a full pass and a watch
  parse; beside `TestPeerConfirmedOwnership`'s eligible-peer collision guard, which stays green.
- [ ] 1.3 Standalone handler: the fixture through `ASTHandler.Ingest` and a `Watch` event (no peer snapshot), in the
  style of `TestASTHandler_OwnModuleUnderReplaceOrWorkspace`.
- [ ] 1.4 Parser: a blank import, a dot import, and an alias binding the qualifier elsewhere each supply no target
  through the last-segment key; a package whose declared name is unknown (a build-ignored `package main` file
  beside it) and matches by last segment keeps base's answer (guard).
- [ ] 1.6 Parser, beside the two generator cases (`FallbackSkipsADirectoryNotDeclaringTheQualifier`'s `dot1` and
  `dot2`, which stay removed): the judge's compiling control, `import "example.org/probe/q"` then `import .
  "example.org/probe/q"` with `q/q.go` declaring `package q`, `F` and `G`, keeps `q.F()` at `q/q.go`'s `F`, and so
  does a blank import of the same path in place of the dot (guards: pass on main, fail under task 2.1 at `391f29d`);
  with a `//go:build ignore` file of `q` also declaring `package q` and `F`, `q.F()` gets no target (base picks the
  ignored file).
- [ ] 1.5 Guard (passes on main): an unaliased import whose declared name is the qualifier, and an alias, still
  resolve to their own IDs.

## 2. Implementation

- [ ] 2.1 `funcCallImport` replaces `importMap` in `callNameToEntityID`'s legacy branch: base's last keyed import,
  refused for a known declared name other than the qualifier (`declaredName`: the peer's name, else the admitted
  in-repo directory's agreed clause) or a binding (`bindings`, split from `uniqueBinding`) at another path. A blank
  or dot pick stands only when `bindings` finds exactly one separate import at its path, and then only base's ID
  of that package's one admitted, unconstrained declaration (`uniqueFunc`, `admitsFile`); a marker or any other
  target is withheld, never redirected. `importMap` stays for `typeNameToEntityID`.
- [ ] 2.2 `TestFunctionParity`: `parityFixes` takes a list per entity and a removal form (no replacement), with the
  11 literal removals and the reason for each; nothing else changes. `TestCallNameToEntityID_ExternalFunc` seeds
  `importSpecs`. The `#562` comment in `TestGoParser_QualifierBindsLikeTheCompiler` names #642.

## 3. Verification

- [ ] 3.1 `task lint`, `go test ./...`, `go test -race -tags=integration ./source/ast/... ./processor/ast-source/...
  ./handler/ast/...`, `task spec:check`, `scripts/ateam test-spec --base origin/main`.
- [ ] 3.2 Overlay mutants (`go test -overlay`): dropping each of the three refusals, the same-path exception, or
  its admitted-declaration check is caught by a named test; sources' sha256 unchanged before and after.

## 4. Archive

- [ ] 4.1 After the approving review record, move the change to `openspec/changes/archive/` in a document-only
  commit.
