# Java and Python types bind to the nearest scope, else to nothing — tasks

## 0. Approval

- [x] 0.1 The owner approves `proposal.md`, `design.md` and the spec
  deltas at one digest.

## 1. Java (D1, D2, D3)

- [x] 1.1 Failing fixtures first, in `source/ast/java`, with each definition's emitted ID as the oracle: one top-level
  class with a nested enum used by a field, a parameter and a return; cases 2, 3 and 4; a private and a
  package-private inherited member type; a nested record and an interface's member type beside a top-level namesake;
  an unreadable ancestor; `Comparable` and `Exception` ancestors, and an in-tree `Error`.
  - Premise: `typeRefID` takes no scope (`source/ast/java/imports.go:109-126`).
  - Check: each fails on `main` or is marked a guard.
- [x] 1.2 Record member types in `collectTypeMembers`; walk them in `typeRefID`; callers skip an empty ID.
  - Premise: `classMembers` holds no member types and `nextAncestors` hides an unresolved super
    (`source/ast/java/calls.go`).
  - Check: 1.1 passes; existing Java tests pass unchanged; `scripts/ateam mutate` on the walk reports no survivor
    left unexplained.

## 2. Python (D1, D4, D5)

- [x] 2.1 Failing fixtures first, in `source/ast/python`: cases 1, 5, 6 and 7, on parameters, returns and an annotated
  module variable; a third class deriving from a rebound name; one fixture per binding form; a name bound once in a
  file with a star import.
  - Premise: imports are read before the local class (`source/ast/python/parser.go:954-963`).
  - Check: each fails on `main` or is marked a guard.
- [x] 2.2 The binding list, the annotation rule and the base rule.
  - Premise: one function serves bases and annotations (`source/ast/python/parser.go`, `typeNameToEntityID`).
  - Check: 2.1 passes; existing Python tests pass unchanged; mutation as in 1.2.

## 3. Reads

- [x] 3.1 Accept Java and Python sources in the signature filter; rename it and its comments, and the lens comment.
  - Premise: `processor/code-context/signature_filter.go:31-36`; `source/fusion/lens/code/code.go:112-117`.
  - Check: in `signature_dependents_test.go` each of the seven cases is read through the dependents list on the right
    and the wrong seed; Java and Python seeds list the three roles; TypeScript still lists none and projects none.
    The six citations of the renamed Requirement follow it.

## 4. Evidence and land

- [x] 4.1 Once the host is released: rerun PR #691's count table (comment 7671449094) for osh-core and httpx before and
  after, with parse time, and post it on the PR. Count Java fields and say how many edges D2 A keeps.
- [x] 4.2 `ROADMAP.md`: a note for the next release that stores need a clean reseed and that Java and Python seeds list
  the three roles.
- [x] 4.3 File the issue D3 names, for the judge to place.
- [x] 4.4 `task lint` (exit code), `task verify`, and `go test -race -tags=integration` on the touched packages.

## R1. Review round 1 (REQUEST CHANGES at b98dd7b)

- [x] R1.1 A varargs parameter (`Status... states`) binds like any other, through `spreadElementType`.
  - Premise: the grammar gives `spread_parameter` no `type` field, so `extractParameters`
    (`source/ast/java/parser.go`) skipped it.
  - Check: method, constructor, scalar and array users of one nested enum in the parser and the dependents list, with
    a generic `T...` control; the osh-core count rerun.

## 5. Land

- [ ] 4.5 Archive this change after the approving review record.

No gate file is changed by any task.
