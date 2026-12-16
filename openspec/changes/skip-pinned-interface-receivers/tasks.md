# Skip pinned interface receivers: tasks

## 0. Approval

- [ ] 0.1 Hold: OPEN-Q proposal awaits owner approval

## 1. Tests that fail on main unless marked a guard

- [x] 1.1 `source/ast/golang`: a caller pins an interface, and a generic interface, against an indexed plain `View` with
  `Run`. No method edge when checked or applied again, vendored or not: a call through a parameter, a field, the
  library's own field and a constructor's result, and a method value. Literal expected IDs. Extend the fixture of
  `TestPinnedVersionWithoutTheGenericMethodGetsNoEdge`. Premise: `outsideRef` keeps an interface receiver's type name
  and `peerID` returns `t.Methods[ref.Name]` for it.
- [x] 1.2 Guard, same fixture: the pinned plain type links, as `calls` and as `uses`.
- [x] 1.3 Guard for the kept behavior (#767): by hand, the pinned plain interface's call links to `View.Run`, and the
  pinned generic interface's does not when the caller writes `view.View[int]`. Through the library's own field or a
  constructor's result it links too, because those types are read from the indexed checkout.

## 2. Implementation

- [x] 2.1 `source/ast/golang/typecheck.go`: `outsideRef` returns nil for a method whose receiver is an interface; the
  `Generic` field and its comment lose the interface condition that this makes redundant.
- [x] 2.2 `docs/design/code-edges-by-language.md`, "How Go links another indexed repository": one sentence saying a call
  from a file that was not type-checked can be linked to a concrete method when the pinned version has an interface of
  that name, naming #767, and that type-checked code gets no such link. No `code_impact` text changes.

## 3. Verification

- [x] 3.1 `task verify` to the end; `go test -race -tags=integration ./processor/ast-source/...`.
- [x] 3.2 Overlay mutants (`scripts/ateam mutate`) of the new lines are each caught.
- [x] 3.3 Recount semsparql with the built code: the `GetEntity` link is the only one lost.

## Review round 1 (PR #766, at 83e3501)

- [x] R1.1 The two shortened requirements in the spec delta keep every clause of the current text: `calls` only where a
  function or method is called, and one declaration per receiver for a method. Both start from the text on main again.

## 4. Archive

- [ ] 4.1 After the approving review record, move the change to `openspec/changes/archive/` in a document-only commit.

This change touches no gate file.
