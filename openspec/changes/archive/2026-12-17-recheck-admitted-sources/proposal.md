# A source added while running is checked again at every start

Approved-by: Coby Leuschke (2026-12-17) sha256:4a546c877bd1

Track: design (touches the boot path).

## Why

#506, reproduced at `7f9894f` with the real binary. `source_roots` lists the directories from which a source may be added
over HTTP or MCP while SemSource runs. The check happens once, when the source is added. After a restart:

| What changed between the two starts | What the second start did |
| --- | --- |
| The operator narrowed the list | kept reading and serving a source outside the new list |
| An added directory was replaced by a link to a directory outside every root | read the outside directory and answered questions from it |
| The process started in another working directory, and a source had been added as `rel` | read a different `rel` directory |

So narrowing the list after an incident does not stop what was already let in.

## What Changes

- Every start checks each source that was added over HTTP or MCP against the current list. One that fails is not started,
  and a warning names it, the path and the reason.
- A path given over HTTP or MCP must be absolute.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Check again at every start, rather than only document the gap (recommended).** Who hits the gap: an operator who
  narrows the list, and anyone whose added directory can be replaced by someone else. The fix costs about 150 lines with
  tests, and SemSource must start recording that a source came over HTTP or MCP, because nothing stored says so today.
  Sources written in `semsource.json`, and sources added directly over the internal message bus, stay trusted and
  unchecked, as now.
- **A source that fails is left out of that start, not deleted (recommended).** It is checked again at the next start, so
  it returns by itself once the list or the directory is put right. This also covers a directory that is missing at
  start, such as a disk not yet mounted: it stays out until a restart finds it. The only sign is the warning in the log
  and the source's absence from the source list; the service still reports ready.
- **What was already indexed stays answerable (recommended).** Leaving a source out stops new reading; it does not erase
  facts already in the graph. Removing a source behaves the same way today. To erase them, start on fresh storage.
- **A relative path is refused (recommended).** Who hits it: anyone who sends something like `./docs` over HTTP or MCP and
  has had it work because it happened to match the server's own working directory. The error asks for an absolute path.
  Relative paths in `semsource.json` keep working.
- **The built-in configuration version goes from 10 to 11 (recommended).** At the first start after the upgrade the kept
  configuration is rewritten from the file: sources added only while running are dropped, and file sources turned off
  while running come back on. Upgrades from beta.18 already get this rewrite once, so a release adds no second one. Only
  stores written by a build of current `main` see an extra one; without it, their added sources would never be checked.

## Non-goals

- Stopping a source while SemSource runs: an edit still needs a restart, and a directory swapped while running is caught
  at the next start.
- Erasing facts already in the graph.
- Checking sources written in `semsource.json` or added over the internal message bus.
- Reporting left-out sources in the status answer. It can follow if an operator misses the warning.

## Consumers

SemTeams and SemDragon add sources over HTTP or MCP. Replies do not change; a relative path is now refused.
