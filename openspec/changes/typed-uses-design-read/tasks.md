# Design read: type-checked uses for Rust and TypeScript — tasks

## 0. Approval

- [x] 0.1 Owner approves `proposal.md` and `design.md` at one digest.

## 1. Design read

- [x] 1.1 A Fable architect writes `design.md` answering the proposal's three questions with file:line evidence.
  - Premise: only Go is type-checked (`processor/ast-source/typecheck.go:28`); the other parsers resolve by hand and
    drop on doubt (`source/ast/ts/calls.go:13-21`; `source/ast/java/imports.go:109-126`;
    `source/ast/python/parser.go:954-963`); #712's costs are in
    `scripts/scorecard/results/SUMMARY-712-go-uses-trial.md:63-73`.
  - Check: `design.md` § Context and D1-D3 answer questions 1 and 2, § The issue map question 3;
    `scripts/ateam state spec-check` passes and `design.md` is at most 120 lines.
- [x] 1.2 `design.md` covers the seven signature-binding cases moved from #718.
  - Premise: the Go-only rule drops the three roles elsewhere (`processor/code-context/signature_filter.go:31-36`,
    `:46-64`); Java binds top-level same-file kinds only (`source/ast/java/imports.go:53`, `:120-125`).
  - Check: § Context names each of cases 1-7 and D4 says what each gets under its recommended option.
- [x] 1.3 The proposal's decisions section lists `design.md`'s decisions in plain words.
  - Premise: `design.md` § Open Questions names D1-D6, each with a recommended option.
  - Check: `proposal.md` has one bullet per decision, six in all, and `scripts/ateam state spec-check` passes.

## 2. Archive

- [ ] 2.1 File or re-scope the follow-on issues named by the approved design, then archive this change.
  - Premise, under the options the owner approves: D4 changes `source/ast/java/imports.go:109-126`,
    `source/ast/python/parser.go:954-963` and `processor/code-context/signature_filter.go:31-36`; D5 adds a Java view
    beside Go's (`processor/ast-source/peers.go:15-20`); D6 adds rows to
    `processor/code-context/dependents.go:343-353`. None of these is a gate file.
  - Check: #681 and #682 each carry a comment naming their row of the issue map; one issue exists for D4, one for
    D6, and one Backlog issue per language for a checker trial, each naming its trigger; #796 is unchanged;
    `openspec validate --all` passes.
  - Filed 2026-12-19: #804 (D4) and #805 (D6), both awaiting placement; in Backlog, the trial issues #799
    (TypeScript and Svelte), #800 (Rust), #801 (Java), #802 (Python) and #803 (TypeScript across repositories). #681
    and #682 carry their rows. The archive move is what remains.
