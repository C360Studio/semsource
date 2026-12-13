# Design read: SemSource's code-graph relationship model — tasks

## 0. Approval

- [ ] 0.1 Owner approves `proposal.md` and `design.md` at one digest. Hold: OPEN-Q proposal awaits owner approval

## 1. Design read

- [ ] 1.1 A Fable architect writes `design.md` answering the proposal's four questions with file:line evidence.
  - Premise: the lens walks five predicates (`source/fusion/lens/code/code.go:99-117`) and `complete` reports read
    health only (`processor/code-context/dependents.go:305-313`, `:357-358`).
  - Check: `design.md` § Context answers questions 1 and 3, § Decisions D2-D3 question 2; `scripts/ateam state
    spec-check` passes and `design.md` is at most 120 lines.
- [ ] 1.2 `design.md` maps #655, #671 and #702-#708 to absorbed, reshaped or dropped.
  - Premise: each miss's mechanism in § Context (`source/ast/golang/parser.go:571-575`,
    `source/ast/golang/implements.go:382-384`, `source/ast/ts/imports.go:263-266`).
  - Check: § The issue map has a row for each of #655, #671, #702-#708 and #672's cutoff, under D2 A, B and D.
- [ ] 1.3 The proposal's decisions section lists `design.md`'s open questions in plain words.
  - Premise: `design.md` § Open Questions names D1-D6, each with a recommended option.
  - Check: `proposal.md` has one bullet per decision, six in all, and `scripts/ateam state spec-check` passes.

## 2. Archive

- [ ] 2.1 File or re-scope the follow-on issues named by the approved design, then archive this change.
  - Premise, under the options the owner approves: D1 reverses `openspec/specs/fusion-gateway/spec.md:452`; the Go
    trial of D2-D3 touches `processor/ast-source/component.go:1208-1245` and `Dockerfile:27-29`; #704 is
    `source/ast/ts/imports.go:263-266`; D5 is `cmd/semsource/run.go:810-818`; D6 is the inventory's doc step.
  - Check: one issue exists for D1 and one for the Go trial, whose Definition of Done names the 13 Go entries of the
    design's step table, zero edges gopls does not report, seed time, image size and offline behaviour; #655, #671
    and #702-#708 each carry a comment naming their row of the issue map; #705-#707 leave `Backlog: ideas` only on
    the owner's word; `openspec validate --all` passes.
