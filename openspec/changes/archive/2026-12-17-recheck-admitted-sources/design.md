# Design: recheck admitted sources at boot

Drafted by claude (opus, medium) at `7f9894f`. Line numbers are from that commit.

## Context

- `sourceallow.Enforce` (`internal/sourceallow/sourceallow.go:43`) has two callers, both at admission:
  `processor/source-manifest/http_sources.go:73` and `processor/mcp-gateway/tools.go:84`.
- The gateway forwards an admitted add over `graph.ingest.add.{namespace}` (`tools.go:93`), the subject trusted in-mesh
  callers also use. `AddRequest.Provenance` (`payload_ingest.go:70`) holds actor, on-behalf-of and trace only, so neither
  the handler nor the store can tell the routes apart. This answers the issue's open question: no route is recorded.
- An add writes the components, then the original entry into the retained source-manifest's `sources`
  (`ingest.go:415`, `:433`). The file's sources are in the same list, unmarked.
- Boot: `startConfigManager`, then `admitDiscovered`, then `checkBootCollisions`, then the service manager snapshots the
  configuration (`cmd/semsource/run.go:151-170`). Discovery expands only the file's sources, so no discovered component
  descends from an add.
- `SafeConfig.Mutate` changes memory only, and the manager's watches open with `UpdatesOnly` (semengine alpha.18
  `config/manager.go:525`), so stored values are not replayed over it.
- Add and remove requests read source components and the manifest from the bucket, not from memory
  (`processor/source-manifest/desired_config.go:43`).
- Reproduced with the built binary and a throwaway broker, two boots on one store: sources `a` (list narrowed), `swap`
  (directory replaced by a link to one outside every root) and `rel` (other working directory) all reached `watching`
  on the second boot, and doc-context answered from the outside directory's file.

## Goals / Non-Goals

Goals: a path admitted over an external route is read only while the current file would admit it; a refusal names the
source. Non-goals: runtime enforcement, graph retraction, any check on file or in-mesh sources.

## Decisions

### D1. Recheck, and how boot knows what to recheck

- **(a) Record the route on the manifest entry (recommended).** `ManifestSource` gains an optional field holding `http` or
  `mcp`. The HTTP handler sets it itself and ignores any value in the body; the gateway sets it in the request's
  provenance. Boot runs `Enforce` on the marked entries as they were sent, so a `repo` entry keeps its git-data check. A
  marked entry whose paths the file also lists in a source is exempt: the operator wrote those paths.
- (b) Check every retained source that neither the file nor discovery owns. No new field, but in-mesh adds would then need
  `source_roots`, whose default is empty, so all of them would stop at the next restart. It also stops a source the
  operator removed from the file without raising `config_revision`, which the README says keeps running.
- (c) Write into the spec that admission is checked once. No code. The narrowed list stays a false promise, and the swapped
  directory stays readable.

Adopter seam: an operator edits the list and restarts. An in-mesh caller that sends nothing new stays trusted.

### D2. What a failed check does

- **(a) Leave the source out of this boot, in memory only (recommended).** After `admitDiscovered` and before
  `checkBootCollisions`, one `Mutate` disables the entry's components, drops the entry from the manifest this boot serves
  and recounts the expected sources, so readiness does not wait for it. The bucket keeps everything, so the next boot
  checks again, and `remove_source` with the handle still works because requests read the bucket.
- (b) Persist a removal. An unmounted disk at one start would then lose the source for good.
- (c) Refuse to boot, as a collision does. Safe, but one stale add takes every source down.

Adopter seam: one warning per entry, with its instance names, its route and `Enforce`'s reason.

### D3. Relative paths

- **(a) `Enforce` refuses a path that is not absolute (recommended).** A caller's working directory is not the server's, so
  a relative path that resolves usually names something the caller did not mean.
- (b) Store the absolute path. It changes the source's derived name and so its entity IDs, and still guesses.

### D4. Entries stored before the mark exists

- **(a) Composition generation 11 (recommended).** The first boot rewrites the store from the file, so no unmarked add
  survives. beta.18 is at 7, so releases pay one rewrite either way.
- (b) No bump. Stores written by generation 10 builds of `main` keep unmarked adds that are never checked.

## Risks / Trade-offs

- The component write and the manifest write are two writes. If the second fails, the add reports the error, and until it
  is retried the stored component has no mark and is not checked.
- A git source's check runs git at every boot; a git failure leaves the source out until the next start.
- Rolling back to an older build on the same store admits unmarked sources; they stay unchecked after going forward again.
- Between two boots nothing is checked. The per-file link guard compares against the root as resolved at start.

## Migration Plan

Upgrade in place, no reseed. Sources added only at runtime must be added again once, as on any generation change.

## Open Questions

None. Each decision has a recommended option above.
