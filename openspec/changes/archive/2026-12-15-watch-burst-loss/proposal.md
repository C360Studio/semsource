# A large checkout no longer leaves stale or missing documents

Approved-by:
Judged-by: codex (gpt-6.3-astra, medium) sha256:23d6791840cc

Track: design (adds two Requirements to `typed-source-change-events`).

## Why

#461, checked again at `dc1d707`. A watched docs, config, image, video or audio source still loses file changes when a
`git checkout` or `git pull` touches many files. The sweeps from #738 and #743 only fix stale markers; they do not read
a changed or new document again.

Measured with a real `git checkout` on Linux that edited, deleted and added the same number of documents:

| Documents of each kind | Edits seen | Deletes seen | New files in new folders seen |
| --- | --- | --- | --- |
| 300 | 201 to 204 | 300 | 48 to 50 |
| 2,000 | 188 to 197 | 500 | 0 |

- **More than about 500 changed files at once:** the rest are thrown away. A lost edit serves the old text until the
  file changes again or semsource restarts. Saving the same text again does not help.
- **New folders, not in the issue:** files already in a folder when semsource notices it are never read. On macOS a
  checkout of 300 lost all 300. The size of the checkout does not matter: pulling one new folder of docs, or moving a
  folder, is enough. This is the more common case.

## What Changes

- A change that does not fit in the queue waits for the next round, a fraction of a second later, instead of being dropped.
- A new folder is read when it appears, with every folder below it.
- If the operating system reports that it dropped events, the whole source folder is read again.

About 70 lines added and 47 removed in one file, `handler/internal/fswatcher/fswatcher.go`. A trial version saw every edit,
delete and new file at 300, 2,000 and 5,000 of each, the last beside 20,000 changed code files.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Changes wait instead of being dropped (recommended).** Triggered by a checkout touching more than about 500 watched
  files. Users see every change arrive, later ones after the earlier ones are published.
- **New folders are read when they appear (recommended, beyond the issue's text).** Triggered by a checkout, copy or move
  that brings in a folder. Users see its documents without a restart.
- **The source folder is read again after the system drops events (recommended).** Nobody we measured hits this: a checkout
  of 25,000 edited files did not. A slower disk or a lower system limit could. It costs about five lines, because it reuses the new-folder
  step, and when it happens each file not yet changed since the start is published once more.
- **No dropped-changes count in the source status (recommended, instead of the issue's wording).** Nothing is dropped any
  more, so it would always be zero; the unused counter is removed. A system drop is logged as a warning.

## Non-goals

- Publishes lost under load (#460), single-file docs roots (#739), Dockerfile edits (#466), dot-named roots (#501).
- The code source: it reads its files again on its own schedule.
- A config or media folder moved out of the source keeps its entries current until the next delete or new file there,
  or a restart. Docs are swept within 2 hours. A checkout never does this; a person moving a folder away by hand would.

## Consumers

SemTeams and SemDragon agents, through document search and graph queries.
