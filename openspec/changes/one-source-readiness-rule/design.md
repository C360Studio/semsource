# Design: one rule for source readiness on status, capabilities and health

## Context

At main 3750fb1f, and s3 at 2318894f:

- `processor/source-manifest/status.go:192-220`: the aggregate degrades on phase `errored` or on seed loss, and its
  comment says why not on the error count. No source reports `errored`.
- `processor/source-manifest/workbench_capabilities.go:244` and `component.go:820` degrade on an error count too.
- `workbench_capabilities.go:169` makes `source_inventory` depend on source readiness.
- `internal/seedsup/supervisor.go:46-69,123-152`: a seed that failed for good sets `last_error`. Git
  (`processor/git-source/component.go:270-278`) and watched docs (`processor/doc-source/roots.go:298-302`) set it at
  each failed attempt and clear it on success. Git sets it for a failed poll (`component.go:548-566`), and s3 does so
  through a handler callback per poll (`processor/objectstore-source/component.go:774-811`).
- `processor/url-source/component.go:259-269`: a failed fetch is counted and skipped, the seed succeeds, and the source
  reports `watching`. `handler/url/handler.go:138-141,170-174`: later failures are only logged. `last_error` stays
  empty (`component.go:511`), so the count is the only warning, and it never falls.
- One url source holds a list of pages (`config/source.go:96`). Each is polled on its own, the first time right after
  the seed, whatever `watch` says.
- `retry.Persistent` is 30 attempts with delays up to 10 s, about four minutes. Unwatched docs
  (`processor/doc-source/component.go:316-335`), config (`processor/cfgfile-source/component.go:254-272`) and code
  (`processor/ast-source/component.go:537-557`) retry inside it without setting `last_error`.
- Every source sets its loss baseline once, at start (`seedLoss.Begin`), so loss after the seed also degrades the
  phase. Dropping the count hides no delivery loss.

## Goals / Non-Goals

Goals: one rule on three surfaces; a source failing now stays visible on each; one bad file or page flags nothing.
Non-goals: as in the proposal.

## Decisions

### D1. Readiness is the phase; a current failure is a flag beside it

- **A (recommended).** `ready`, `state` and `healthy` come from the phase. `last_error` sets the reason and the
  `Sources` row. Cost: a reader of only `healthy` misses a failed poll. Blast radius: two functions in source-manifest.
- B. `healthy: false` while any `last_error` is set. Health then disagrees with status again.
- C. A `last_error` degrades the phase. That stops every consumer waiting for `ready` during a short network failure,
  and breaks the git requirement that a failed poll does not change the phase.

Adopter seam: nothing to do. Fields, codes and wording stay; they appear for fewer causes.

### D2. The source list does not wait for the sources

- **A (recommended).** Only `source_inventory` is unconditional.
- B. Also `predicate_schema`, which is configuration too. No consumer in this repository fetches it early.

### D3. When a url source sets last_error

- **A (recommended). When every page's latest fetch failed.** Correct for one page, for an unreachable site, and for
  one dead page among many, which is only counted. Cost: with several pages, a partial failure is not flagged.
- B. When any page's latest fetch failed. Nothing is missed, but one removed page flags the source until the
  configuration changes. Both goals cannot hold with one `last_error` per source.
- C. A status field per page. Meets both; new contract surface that nobody has asked for. A leaves it open.

The handler calls back after every fetch, as s3 does in #951: nil for success, including `304`. A fetch cut short by a
stop is not a failure. The component keeps the failing pages; `error_count` is the lifetime publish errors, plus the
pages failing now, plus loss. The code is `WATCH_FAILED`, as for git and s3, also when the seed's own fetch failed.

### D4. What the text may say

A configured URL can hold credentials or a signed query, and an HTTP client error repeats the URL. The text is the
host from the existing `weburl.ExtractDomain`, which leaves out user info, path and query, plus `HTTP <status>` or one
fixed sentence. No URL redaction helper exists; the s3 helper parses store endpoints and errors and does not fit.

## Risks / Trade-offs

- The url source's error count falls on recovery, where it was a lifetime count. Nothing here reads it as one.
- A url failure after the seed shows at the next status report, within 30 seconds.
- The workbench stops polling once ready, so a failure that starts later shows after a reload (#475).

## Migration Plan

None: no stored data and no configuration changes. The url part lands before the count is dropped.

## Open Questions

None beyond the decisions above, each with a recommended option.
