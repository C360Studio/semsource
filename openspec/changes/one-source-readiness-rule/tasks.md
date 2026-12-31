# One rule for source readiness on status, capabilities and health — tasks

## 0. Approval

- [ ] 0.1 Approve `proposal.md`, `design.md` and the spec deltas. Hold: OPEN-Q proposal awaits owner approval

## 1. URL source, before the count is dropped

- [ ] 1.1 Premise `processor/url-source/component.go:259-269`, `handler/url/handler.go:138-174`. Tests drive the real
  fetch and poll loop against a local server: one page failing and recovering, several pages with one failing, all
  failing, `304`, and a stop. They fail on main.
- [ ] 1.2 The handler reports each fetch's outcome; the component derives `last_error` and the count from it.
- [ ] 1.3 A test with user info, a signed query and a redirect finds no secret in the serialized status report.

## 2. Rule

- [ ] 2.1 Premise `workbench_capabilities.go:244`, `component.go:820`. `TestSourceRule_*` feed reports through
  `handleStatusReport` and read all three surfaces: a skipped file, a failed git poll and s3 poll and their recovery, a
  failing seed before and after the seed timeout, seed loss, the url source's own reports, and a seeding source.
- [ ] 2.2 `sourceReadiness` and `buildHealthPayload` take readiness from the phase and share one check for a current
  failure. Premise `workbench_capabilities.go:169`: `source_inventory` is always `ready`.
- [ ] 2.3 The Sources card shows the source reason; `WorkbenchShell.test.ts` covers it.
- [ ] 2.4 `docs/QUICKSTART.md:335` explains an error count without a `last_error`.

## 3. Archive

- [ ] 3.1 Archive the change after the approving review record.
