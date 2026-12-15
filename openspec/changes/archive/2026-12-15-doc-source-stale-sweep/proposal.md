# Deleted and recreated documents get the right stale marker without a lucky event

Approved-by:
Judged-by: codex (gpt-6.3-astra, medium) sha256:b86304a12203

Track: design (adds two Requirements to `entity-staleness` and work to the doc source's boot path).

Revised twice on the judge's rulings (PR #738): a recurring sweep replaces the path listing, and starting a watcher
never recreates a missing root.

## Why

#456: the doc source asks for a staleness pass only when its watcher reports a delete or a document shrinks. If that
one request is missed, the answer stays wrong: a deleted document is served as current, or one that came back stays
demoted as stale. A restart repairs neither, and other sources' sweeps cannot cover documents.

Two more causes sit in the same path, in the setup our wizard writes (`README.md`, `docs/`):

- A relative root such as `docs` never triggers a pass on delete, and a root like `docs/guides` names the wrong system
  (#457), so its pass judges nothing and reports success.
- One root that is missing at startup stops every other root of the source from being indexed at all.

## What Changes

For a watched doc source. A source indexed once (`watch: false`) is unchanged.

- Each available root is indexed, watched and swept without waiting for a missing one.
- Each available root is swept once its first index is published, then every 2 hours, whatever the watcher does.
- A refused sweep or trigger is sent again within a minute.
- A created document asks for a pass at once, as deletes and shrinks do.
- Requests name the system and owner the documents carry, for every form of root (#457).

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Sweep every 2 hours (recommended).** This bounds how long a missed change or failed pass can leave a wrong marker:
  about 2 hours plus the queue, or 2 more for each sweep that fails. On the mini, six docs roots add about 18 minutes
  of passes per cycle. Code passes fill 60 to 75% of the time there now; this makes it about 75 to 90%. Every hour
  would reach 90 to 105%, and every 30 minutes 120 to 135%, so the queue would never empty. #733 is what makes a
  shorter interval affordable.
- **A created document asks for a pass at once (recommended).** Without it, switching a branch away and back leaves
  live documents demoted for up to 2 hours. It costs one pass for a new document, and for the first edit of
  each document after a restart; a burst shares waiting passes.
- **A missing folder is left alone (recommended).** It may be an unmounted disk, so nothing under it is marked. The
  source keeps reporting that it is not fully indexed, as today, and picks the folder up when it appears. Starting the
  watcher no longer creates it: today that makes an empty folder, whose documents would then all look deleted.
- **A missing single file counts as deleted (recommended)** when its folder exists, the startup wait for late
  checkouts (about 4 minutes) is over, and the graph shows this source indexed that path as a file.
- **Fix #457 in this PR (ruled by the judge).**

## Non-goals

- Re-reading a document whose edit the watcher missed, and watching a single-file root (#739). Watching each root
  separately does stop one such root from disabling its siblings' watcher.
- Retrying failed passes in the staleness service, sharing listings or queue changes (#733), or a new setting.
- Documents whose root was removed from the configuration.

## Consumers

SemTeams and SemDragon agents, through `doc_context`, `code_search` and graph queries that demote stale documents.
