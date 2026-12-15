# Deleted and recreated documents get the right stale marker without a lucky event

Approved-by:

Track: design (adds two Requirements to `entity-staleness` and work to the doc source's boot path).

## Why

#456: the doc source asks for a staleness pass only when its watcher reports a delete or a document shrinks. If that
one request is missed, the answer stays wrong: a deleted document keeps being served as current, or a document that
came back stays demoted as stale. A restart repairs neither. Config files and code already have a sweep; AST sweeps
cannot cover documents, because each root judges only its own entities.

A probe on this branch (run 2026-12-15, then removed) found it is worse than the issue says in the setup our wizard
writes (`README.md`, `docs/`):

- With a relative root such as `docs`, the delete event's path is relative and is compared with an absolute root, so
  the delete never asks for a pass.
- One single-file root such as `README.md` makes the watcher fail to start for the whole source, so no delete is seen.

## What Changes

For a watched doc source (`watch: true`); a source indexed once stays frozen, as now:

- After the first index is published, each root asks for one staleness pass.
- Every minute the source lists each root's document paths, without reading the files, and asks for a pass when the
  list changed since the last look. This runs even when the watcher failed to start.
- A refused request is sent again at the next minute. An accepted one is followed by one more pass 30 minutes later.
- Deletes under a relative root ask for a pass at once, and requests name the same system the documents carry (#457).

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Look at the disk every minute, and run a pass only when the document list changed (recommended).** An idle
  deployment runs no extra passes. The alternative, a pass per root every 30 minutes as code has, would add six passes
  of about 3 minutes each per half hour on the mini (#733's measurement), on top of a queue that is already busy most
  of that time.
- **One follow-up pass 30 minutes after an accepted request (recommended).** The source is told "accepted", never
  whether the pass worked. The follow-up repairs a pass that failed. If both fail, the next change or restart repairs
  it, and health already shows the failure.
- **Each boot costs up to two more passes per docs root (recommended).** On the mini that is about 18 minutes of
  background work after a boot and again 30 minutes later, during which other passes wait their turn.
- **A root folder that is missing marks nothing (recommended).** It may be an unmounted disk. A single-file root that
  is gone while its folder exists counts as deleted.
- **Fix #457 here (recommended).** For a root like `docs/guides` the new sweep would otherwise judge nothing and
  report success. It is a small edit to the same function, and this PR would then close #457 too.

## Non-goals

- Re-reading a document whose edit the watcher missed. Clearing its marker does not refresh its text. The
  single-file-root watcher failure belongs here too; I recommend a separate issue in M for it.
- Retrying failed passes inside the staleness service, sharing listings (#733), or any new setting.
- A document whose root was removed from the configuration.

## Consumers

SemTeams and SemDragon agents, through `doc_context`, `code_search` and graph queries that demote stale documents.
