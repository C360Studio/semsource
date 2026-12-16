# Design: the file watcher keeps what it cannot deliver yet, and reads new directories

## Context

Read at `dc1d707`; `fswatcher.go` is `handler/internal/fswatcher/fswatcher.go`.

- One goroutine reads fsnotify events and flushes due paths (`fswatcher.go:262`, `:348`). `processOne` records the new hash
  (`:426`) and then `sendEvent` drops the event when the 500-slot channel is full (`:445`). The next identical save is
  suppressed by that hash. A delete is dropped the same way.
- The doc, cfgfile, image, video and audio handlers each read that channel, parse, and block on their own output channel, so
  the channel fills whenever publishing is slower than the checkout.
- `handleNewDirectory` (`:330`) adds a watch and does not list the directory. A file or subdirectory already there produces no
  event, then or later.
- `fsnotify.ErrEventOverflow` is only logged (`:283`). Linux queues 16,384 events by default.
- `DroppedEvents` (`:225`) has no caller. Nothing outside tests calls `SetHash`, so after a start the watcher knows no hash
  and reports a file's first change as a create.
- doc-source sweeps each root every 2 hours; config and media sweep once per start. A sweep judges whether a file exists, not
  its content.
- `burst_test.go` on this branch fails at `dc1d707` for all three: 501 of 1,001 creates, edits and deletes lost, both files of
  a new directory lost, and an overflowed change never reported.

## Goals / Non-Goals

Goals: every change under a watched root that fsnotify reported, or that a new directory brought in, reaches the handler.
Non-goals: in the proposal.

## Decisions

### D1 When the channel is full

- **A (recommended): leave the path pending.** `flushPending` takes at most as many due paths as the channel has room for. The
  goroutine is the only sender, so the send cannot block, and the hash is recorded only for a change that is delivered. The
  rest go out on later ticks (a quarter of the debounce delay). Memory is one map entry per changed file. Nothing to configure.
- **B: block the send, bounded by the context.** Fewer lines, as the issue suggests. While it blocks nobody reads fsnotify, so
  the loss moves into the kernel queue.
- **C: a larger channel.** Moves the limit and keeps the bug.

### D2 A directory that appears

- **A (recommended): watch it, then list it, then the same below it, queueing every watched file found.** Watching first means
  a file written meanwhile is seen at least once; the pending map and the hash absorb a second sighting. Exclusions, hidden
  names and repository boundaries are judged as they are today.
- **B: leave it for a separate issue.** D1 alone still loses most new documents of the checkouts measured in the proposal.

### D3 A kernel overflow

- **A (recommended): warn and run D2's step on the root.** A changed file is published; a file that had not changed since the
  start is published once more, unchanged. Deletes lost with the overflow are marked by the next sweep: for docs within 2
  hours, for config and media at the next create or delete under that root, which the re-read normally supplies.
- **B: only log it.** Saves about five lines. Who hits it: nobody measured, up to 25,000 edited files.

### D4 The dropped count

- **A (recommended): remove it.** After D1 the watcher drops nothing.
- **B: report it in source status,** as the issue says: a new field in every source's status that is always zero.

Adopter seam: none. No setting, field or exported surface changes; `fswatcher` is an internal package.

## Risks / Trade-offs

- Each first-time change of a file is a create, and a create or delete asks for a staleness pass. A checkout of thousands of
  files now sends thousands of requests instead of about 500. Identical waiting requests merge
  (`processor/supersession/lifecycle_queue.go`), so they cost a message each, not a pass each.
- Listing a very large new directory holds the event goroutine for that time. Excluded directories are not entered.
- A change delivered to a handler can still be lost if its publish is refused after that. This change does not touch it.

## Migration Plan

None. No stored data changes.

## Open Questions

None beyond the decisions above.
