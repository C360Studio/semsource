# Both ways of adding a source obey the same list of allowed directories

Approved-by:
Judged-by: codex (gpt-6.3-astra, medium) sha256:7e11df6be9ec

Track: design (touches the boot path).

## Why

#505, reproduced at `e0cd935`. `source_roots` lists the directories from which a source may be added while SemSource
runs. There are two ways to add one: HTTP `POST /source-manifest/sources` and the MCP tool `add_source`. After an edit to
the list and a restart, HTTP obeys the new list. MCP keeps obeying the old one until `config_revision` is also raised.

A test that restarts on kept storage shows both directions:

| Edit, then restart | HTTP, path only in the wider list | MCP, same kind of path |
| --- | --- | --- |
| List narrowed | refused | **accepted** |
| List widened | accepted | **refused** |

So an operator who narrows the list after an incident still has the old, wider list open to agents. The boot log does
warn that `components.mcp-gateway` differs from the file, but it does not say the two lists disagree.

## What Changes

- MCP `add_source` takes the list from `semsource.json` at every start, as HTTP already does.
- The list is no longer stored in the kept configuration, so it can no longer go stale there.
- The README says that a `source_roots` edit needs a restart and no `config_revision` change.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **The file's list wins for both ways (recommended).** Triggered at every restart. An edit to `source_roots` takes
  effect with the restart alone, narrower or wider. Until now a wider list also needed a `config_revision` change
  before MCP obeyed it.
- **The stored copy of the list is removed, which raises the built-in configuration version from 9 to 10
  (recommended).** Triggered once, at the first start after the upgrade. The kept configuration is rewritten from the
  file, with the README's usual effect: sources added only while running are dropped, and file sources that were turned
  off while running come back on. Anyone upgrading from beta.18 (version 7) already gets this rewrite once from changes
  on `main`, so a release adds no second one. Only a deployment built from current `main` sees an extra one. No reseed.
  Going back to an older version afterwards leaves MCP refusing every path, while HTTP keeps working.

## Non-goals

- Checking sources that were already added against the new list at restart, and relative paths: #506. A narrowed list
  still does not stop a source accepted earlier.
- Any change to how a path is checked.
- Applying an edit without a restart.

## Consumers

SemTeams and SemDragon add sources over HTTP or MCP. Requests and replies do not change.
