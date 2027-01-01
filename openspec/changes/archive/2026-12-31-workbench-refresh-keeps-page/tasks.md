# A background refresh keeps the workbench page — tasks

## 0. Approval

- [x] 0.1 Approve `proposal.md` and the spec delta.

## 1. Refresh lifecycle

- [x] 1.1 Failing browser tests: a poll during an investigation, a backend restart, a file save in watch mode.
- [x] 1.2 Page and poller: keep the last good data, keep polling when ready, poll fast after a failure.
- [x] 1.3 Shell: banner above the page, unknown readiness after a failure, reason next to kept data.
- [x] 1.4 Search and graph panels: `not_ready` disables submit and retry and keeps state; reset on route, contract or
  project change only.
- [x] 1.5 Component and poller tests for the remaining scenarios; each fix mutated to show a test fails without it.

## 2. Verify

- [x] 2.1 UI format, lint, check, unit and browser tests; `scripts/ateam test-spec --base origin/main`.

## 3. Review round 1

- [x] 3.1 The results note covers every displayed answer (miss, empty and deferred included), and a deferral reads as the
  last query's status.
- [x] 3.2 The 10 second pace also applies while a supported query is `not_ready` and its signal has not reported.

## 4. Archive

- [x] 4.1 Archive the change after the approving review record.
