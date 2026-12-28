# Each parent source owns its submodule instance names

Approved-by:
Judged-by: codex (gpt-6.3-astra, medium) sha256:5598802ac5fa

Track: design (adds and removes `source-discovery` Requirements and changes the boot reconcile path in
`cmd/semsource/discovery.go`).

## Why

#914: a discovered submodule's instance names end in `via-<parent slug>-<path>`, and for a local `path` source with
no `project` the parent slug is only the checkout's folder name (`cmd/semsource/discovery.go:176`,
`entityid/entityid.go:151-153`). `/work/upstream/app` and `/work/fork/app` therefore build one component for a
submodule `lib` once both pin one commit: they share one enabled flag, removing `lib` in one stops it in both, and
the stored config's root depends on declaration order. The `internal/subwatch` package doc promises the opposite.
PR #913 (#305) disclosed this, plus two removal edges it causes, as limits for this issue to remove.

Reach, checked with `semsource validate` on this branch's base: two such `repo` sources are refused by the #349
system check (their own doc and config systems are the folder name, `project` or not), and so are two path-only `git`
sources. What validates is a `git` source beside a `repo` or `git` source, each with its own `url` and a `path` of one
folder name (a fork and its upstream cloned side by side), or two `git` sources declaring one `project`.

## What Changes

- **A unique parent slug.** The slug becomes the readable part it has today (the `project`, else the checkout folder
  name) plus 8 hex of the SHA-256 of the parent's source key (its `url` + `path` as declared). Two parents never
  build one submodule instance name.
- **A one-time rename at the first boot after upgrade.** Every discovered submodule component gets a new instance
  name. Enabled ones are retired and put again under the new name, which re-indexes submodule content once under the
  **same entity IDs**. Disabled ones (runtime removals) are carried to the new name by #913's root matching.
- **The upgrade carries removals of a formerly shared name too,** including when the other parent is absent at that
  boot or this parent's submodule tree is empty: a stored root under the other checkout is mapped to this parent's
  own link, by the folder name both checkouts share or, failing that, by the unique tail of the stored path whose
  pre-upgrade name suffix the old name carries, nested links beneath an empty link included (judge rounds 1-2).
- The shared-name requirement from #913 is removed; README's shared-name limits are replaced by an upgrade note.
- Entity IDs, the record format, the manifest format and branch discovery are unchanged.

## Non-goals

- Changing entity identity (ADR-0012 stays: entity IDs canonical, instance names parent-scoped). No storage break.
- Keeping old instance names as aliases, or carrying a name across a change to a source's declared `url`/`path`
  (that already builds new names; it does so today for `project`).
- Branch-discovered components, which never carried a parent slug.

Consumers: operators of SemSource (status and `remove_source` show new instance names); no sem* contract changes.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **The slug is `<project or folder>-<8 hex of source key>` for every parent (design D1).** Recommended over hashing
  only `path` sources without `project` (fewer renames, but two sources declaring one `project` would still share) and
  over the whole path spelled out (very long names). Triggers: every submodule component of every parent is renamed
  once, URL-cloned parents included; editing a source's `path` or `url` text renames its submodule components.
- **No storage break (D2).** Only instance names change, never entity IDs, so rule 1's clean break and reseed does not
  apply. Triggers: one re-index of enabled submodule content at the upgrade boot; operators see new names.
- **Fix the two #913 edges at the upgrade boot rather than disclose them (D3; owner answer A).** Triggers: a removal
  of a formerly shared name survives the upgrade even with the other parent absent or this tree empty.
- **A removed shared name stays off in both parents after upgrade (D2).** A pre-upgrade runtime removal of the shared
  name stopped it for both; each parent's new name is put disabled (nothing re-enables a removed discovered
  component, as today).
