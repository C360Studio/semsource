# A git path source reads only the repository rooted at its registered directory

Approved-by:
Judged-by: codex (gpt-6.2-astra, high) sha256:647dccfd4270
Track: design (adds a spec Requirement, changes which git sources the add routes accept, ingest and boot admits).

## Why

For a git source registered by `path`, every git command runs with only its working directory set to that path
(`handler/git/handler.go:425-426`, `:436-437`, `:470-471`), so git searches that directory and then each parent for a
repository (#507). Both consequences were confirmed with plain git in a scratch directory:

1. A registered directory that is not a repository picks up the nearest enclosing one: `/srv/work/scratch/notes`
   ingests `/srv/work`'s commits, authors, subjects and file names under the system slug `notes`.
2. A `.git` *file* (`gitdir: <elsewhere>`) is honoured, so history can be read from anywhere on the host while
   `git rev-parse --show-toplevel` still names the registered directory.

`source_roots` (#483) and readiness (`workspace/workspace.go:142-147`) look at the registered directory only. Review
round 2 on #512 added a third path: a store kept from a build before this fix can hold branch children that discovery
under a subdirectory admitted for the enclosing repository, and boot keeps and starts them (judge ruling on #512).

## What Changes

- **BREAKING: a git source ingests only when the registered directory is the top level of the repository git finds
  there.** Checked before every ingest and every poll HEAD read, on every route. A plain subdirectory fails each seed
  attempt with an error naming both paths, stays unready and keeps retrying; nothing is read or published.
- **The HTTP and MCP add routes refuse it at the request**, for `git` and `repo` sources, before anything is written;
  there the git directory and common directory, links followed, must each lie inside a `source_roots` entry,
  whatever form `.git` takes. A linked worktree or submodule whose repository is under the roots is accepted.
- **Branch and submodule discovery refuse a confirmed subdirectory with a new state, `refused`,** and boot retires
  what the previous record gave that parent alone before the service manager starts; while running, status lists those
  as pending removals with `restart_required`. An unconfirmed lookup stays `listing_failed` and keeps them, as before.
- Consumers: SemTeams (curator adds repositories over NATS), SemDragon (reads discovery `state` on status), any
  operator `semsource.json` that registers a `repo` or `git` source at a subdirectory of a checkout.

## Capabilities

`source-lifecycle`: one ADDED, the source-roots requirement MODIFIED. `source-discovery`: the typed-status requirement
MODIFIED (the `refused` state and its retirement rule).

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- When a git or repo source names a folder inside a repository rather than its top folder, SemSource refuses it: the
  web and agent add routes reject the request, and a source from the configuration file shows the error on its status,
  naming both folders, and keeps retrying. To index a subfolder, register it as a code source and the top as git.
- When a folder added over the web or agent routes keeps its git data elsewhere, through a pointer file or a link, it
  is accepted only if that data also lies inside the allowed source folders; configuration-file sources and SemSource's
  own branch checkouts are unaffected.
- When the pointer file is changed after a source was accepted, SemSource does not re-check where it points.
- When branch or submodule discovery finds that a source's folder is inside another repository, status reports a new
  state, `refused`, and the branch or submodule sources that discovery started for that source alone stop being
  started at the next boot (status asks for that restart); a listing that cannot be confirmed still keeps them, and a
  dashboard that only knows the four existing states will see a fifth.

## Non-goals

Re-checking git metadata after admission (`.git` file target, `objects/info/alternates`, `commondir`); `ast`, `docs`
and `config` sources at a subdirectory; disabling instead of retiring refused children; SemEngine. Every new or
modified test carries a `// spec:` citation and asserts literal values.
