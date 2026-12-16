# Files in hidden and vendor folders are refreshed, not only read at startup

Approved-by:
Judged-by: codex (gpt-6.3-astra, medium) sha256:6e002cbeb96c

Track: design (adds a Requirement to `typed-source-change-events`).

## Why

#501, checked again at `cb27f3d` with a test that seeds a source, edits every file and compares. Semsource reads some
folders at startup and then never notices a change in them. Search serves the old text until a restart, and nothing in the
log says so.

| Read at startup, never refreshed | Who hits it |
| --- | --- |
| Hidden folders: `.github`, `.claude`, `.agents`, `.devcontainer` | Many repositories. Semsource's own has 60 such documents, its agent rules and skills among them. **The common case.** |
| `vendor/` | Go repositories that vendor. It changes when a dependency is updated. Occasional. |
| A folder whose name only ends in `vendor`, `.git` or `node_modules`, such as `myvendor` | Rare; plainly a bug. |
| A source that itself points at a hidden or `vendor` folder, such as `/srv/.docs` or `.github` | Uncommon, but then nothing at all is refreshed. |
| Images, video and audio inside `node_modules` or a nested repository (not in the issue) | Only someone using a media source on such a tree. Rare. |

One row of the issue is already fixed: documents now treat `openspec/` the same way at startup and later (#692).

## What Changes

- The watcher skips the same folders as the startup read: `node_modules`, `.git` and nested repositories, and nothing else.
- A source on which nothing could be watched logs a warning at startup.

A trial passes the new test for docs, config and images: 13 lines added and 34 removed outside tests, mostly in
`handler/internal/fswatcher/fswatcher.go`.

**What is already in the graph:** nothing is removed, renamed or marked stale, and no reseed is needed, because what is read at
startup does not change. The restart that installs the fix also refreshes the files that had gone stale.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Watch the hidden and `vendor` folders (recommended), instead of no longer reading them.** Triggered by any edit there. Users
  see the new text within a second or so. The cost is more folders to watch: 739 instead of 677 for semsource's own repository.
  A Python `.venv` inside a source would add many more; that was not measured. Not reading them would remove `.github` and agent
  documents from answers and leave the copies already in the graph behind.
- **Leave media in `node_modules` and nested repositories as it is, and say so in the spec (recommended).** Triggered by a changed
  image there. Users see it after a restart, as today. Making them match means either watching all of `node_modules` or dropping
  images people may have, for a case nobody has reported. **Owner decision 2026-12-15:** "document the media gap and file an
  issue for it"; filed as #757.
- **Warn, and keep running, when nothing could be watched (recommended).** Triggered by the system's limit on watched files, or a
  source pointed at a folder named `node_modules` or `.git`, which is not read either. Failing instead would also stop the same
  source's other folders from being watched.

## Non-goals

- The code source. It has its own watcher and skips the same folders at startup and later, so it serves no old text from them. A
  code source pointed at a folder with a hidden name reads nothing at all; that is a different fault, #758.
- A replaced checkout folder (#751) and #742.
- Any change to what is read at startup.

## Consumers

SemTeams and SemDragon agents, through document search and graph queries.
