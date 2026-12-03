# A remote repo source follows its remote on every poll, at the interval it declares

Approved-by:
Judged-by: codex (gpt-6.2-astra, high) sha256:211dad14e101
Track: design (adds two spec Requirements).

## Why

On the mini (#540) none of the six remote `repo` sources has followed `main` since the container started: every
clone's `FETCH_HEAD` is the boot time, and semengine's graph stops at `779f1c1` while `main` is at `4f67d249`. A remote
`repo` source expands to a git child with only a URL. `Watch` pulls once through `workspace.EnsureRepo`
(`handler/git/handler.go` `resolveRepoPath`); `pollLoop` then reads only the local HEAD on each tick and never fetches.
So the git, AST, doc and config children all freeze at the boot pull until a restart. Separately,
`expandSingleBranch` (`config/expand.go`) does not copy `poll_interval` onto the git child, which then polls at the
60 s spawn default instead of the declared `5m`.

## What Changes

- **Each poll of a URL-only git source fetches and fast-forwards its checkout before reading HEAD**, through the same
  `EnsureRepo` path as the boot pull (origin check, branch checkout, `pull --ff-only`, submodules). A pushed commit
  then reaches the graph within one poll; the AST, doc and config children see the pulled files through fsnotify.
- **A failed fetch is counted** on the source's `error_count` every tick and logged at `Warn` when the source starts
  failing (`Info` when it recovers); the tick is skipped and the next one retries.
- **`poll_interval` on a `repo` source reaches its git child**, for single-branch, per-branch and parent-clone
  expansion; unset stays unset, so the 60 s spawn default applies.
- **The composition generation advances from 6 to 7**, so an upgraded deployment takes the declared interval from its
  file (design D4).
- Consumers: SemTeams and SemDragon read the graph through query and MCP; it now tracks a remote's `main` instead of
  the last restart.

## Capabilities

`typed-source-change-events`: two ADDED requirements.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another (design § Open Questions). Each
option below is the one the judge ruling on #545 (https://github.com/C360Studio/semsource/pull/545#issuecomment-7379765443) chose.

- Advance the composition generation from 6 to 7 and record the generation-7 fingerprints. On the first upgraded boot, a generation-6 store takes the file's generated configuration, including the repo's declared git poll interval. The existing newer-file rule deletes retained-only components absent from the file. Before upgrading, include any runtime-added sources the operator intends to keep in the file. Without this, a deployment that declares `poll_interval: 5m` on a `repo` source would keep polling every 60 s
  after upgrading.
- `poll_interval` declared on a `repo` source applies to every git source it creates: the single-branch one, each
  per-branch one, and the parent clone of a multi-branch source.
- A remote that keeps failing produces one `Warn` when it starts failing and one `Info` when it recovers, not a
  `Warn` every poll; the error count still rises every poll.
- A checkout whose branch can no longer fast-forward (the remote was force-pushed) stays failing and counted until an
  operator removes the clone; SemSource does not reset it.

## Non-goals

Per-source `last_fetch_at` / head-versus-remote on `source_status` and `last_error` for a poll failure (#541);
freshness of multi-branch worktrees (their git children read a local worktree path); recovering a diverged checkout;
SemEngine. Every new or modified test carries a `// spec:` citation and asserts literal expected values.
