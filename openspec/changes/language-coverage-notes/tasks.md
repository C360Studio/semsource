# code_impact says what each language's index never links — tasks

## 0. Approval


## 1. Repro (each fails on main)

- [x] 1.1 `processor/code-context` test per family (TS/JS/Svelte, Java, Python): every kind on a healthy and a failed
  read carries `complete: false` and its text; expected texts hand-written from the spec delta.

## 2. Implementation

- [x] 2.1 Note constants and rows in `processor/code-context/dependents.go`; the table comment updated.
- [x] 2.2 `openspec validate --all --strict`, `task verify`, `scripts/ateam test-spec --base origin/main`.

## 3. Review round 1 (REQUEST CHANGES at b7611254)

- [x] 3.1 Script texts: signature users are never listed (even same file; #850 stays the imported-ID defect); the
  hierarchy claim limited to TS/JS class and interface targets; type aliases, enums and Svelte interfaces and type
  aliases get the unlinked type text.
- [x] 3.2 Java type text: the qualified-name and other-file gap only for fields and signatures; hierarchy resolves
  both. Java two-file fixture test through the parser.
- [x] 3.3 Java method text: overloads of the same argument count.
- [x] 3.4 Python texts: module and alias qualification for calls and annotations.
- [x] 3.5 Top-level execution clause on the TS/JS/Svelte and Python function texts.

## 4. Archive

- [ ] 4.1 Archive the change after the approving review record.
