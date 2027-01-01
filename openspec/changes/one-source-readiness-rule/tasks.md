# One rule for source readiness on status, capabilities and health — tasks

## 0. Approval

- [ ] 0.1 Approve `proposal.md`, `design.md` and the spec deltas, revised after sha256:e26b3fa17a3c for code sources
  (section 1b). Hold: OPEN-Q proposal awaits owner approval

## 1. URL source, before the count is dropped

- [x] 1.1 Premise `processor/url-source/component.go:259-269`, `handler/url/handler.go:138-174`. Tests drive the real
  seed pass and poll loop over a gated HTTP transport: one page failing and recovering, several pages with one failing, all
  failing, `304`, and a stop. They fail on main.
- [x] 1.2 The handler reports each fetch's outcome; the component derives `last_error` and the count from it.
- [x] 1.3 A test with user info, a signed query and a redirect finds no secret in the serialized status report.

## 1b. Code source, before the count is dropped

- [ ] 1b.1 Premise `processor/ast-source/component.go:877-893`. Tests drive `performFullIndex` over real folders: one
  deleted and restored, one of two deleted, and a stopped pass. They fail before the change.
- [ ] 1b.2 The pass keeps its latest failure in `last_error` and clears it after a pass without one.
- [ ] 1b.3 A test reads a code source's own report through all three surfaces, and QUICKSTART names the case.

## 2. Rule

- [x] 2.1 Premise `workbench_capabilities.go:244`, `component.go:820`. `TestSourceRule_*` feed reports through
  `handleStatusReport` and read all three surfaces: a skipped file, a failed git poll and s3 poll and their recovery, a
  failing seed before and after the seed timeout, seed loss, the url source's own reports, and a seeding source.
- [x] 2.2 `sourceReadiness` and `buildHealthPayload` take readiness from the phase and share one check for a current
  failure. Premise `workbench_capabilities.go:169`: `source_inventory` is always `ready`.
- [x] 2.3 The Sources card shows the source reason; `WorkbenchShell.test.ts` covers it.
- [x] 2.4 `docs/QUICKSTART.md:335` explains an error count without a `last_error`.

## 3. Archive

- [ ] 3.1 Archive the change after the approving review record.
