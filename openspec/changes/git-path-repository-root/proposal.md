# A git path source reads only the repository rooted at its registered directory

Approved-by:
Judged-by: codex (gpt-6.2-astra, high) sha256:172ef9002721
Track: design (adds a spec Requirement and changes which git sources the add routes accept and which ones ingest).

## Why

For a git source registered by `path`, every git command runs with only its working directory set to that path
(`handler/git/handler.go:425-426`, `:436-437`, `:470-471`), so git searches that directory and then each parent for a
repository (#507). Two consequences, both confirmed with plain git in a scratch directory:

1. A registered directory that is not a repository picks up the nearest enclosing one: `/srv/work/scratch/notes`
   ingests `/srv/work`'s commits, authors, subjects and file names under the system slug `notes`.
2. A `.git` *file* (`gitdir: <elsewhere>`) is honoured, so the history read can live anywhere on the host while
   `git rev-parse --show-toplevel` still names the registered directory.

`source_roots` (#483) and the readiness check (`workspace/workspace.go:142-147`) look at the registered directory only,
so neither sees this.

## What Changes

- **BREAKING: a git source ingests only when the registered directory is the top level of the repository git finds
  there.** Checked before every ingest and before every poll reads HEAD, for every route (file, NATS, HTTP, MCP,
  SemSource's own branch worktrees). A plain subdirectory fails each seed attempt with an error naming both paths,
  stays unready and keeps retrying; nothing is read or published.
- **The HTTP and MCP add routes refuse it at the request**, for `git` and `repo` sources, before anything is written.
- **On those add routes, the repository's git directory and common directory must each resolve inside a
  `source_roots` entry,** whatever form `.git` takes (a directory, a link to one, or a `gitdir:` file), each resolved
  with links followed; one that cannot be resolved is refused. A linked worktree or submodule whose repository lies
  under the roots is accepted.
- Consumers: SemTeams (its curator adds repositories over NATS), SemDragon, any operator `semsource.json` that
  registers a `repo` or `git` source at a subdirectory of a checkout.

## Capabilities

`source-lifecycle`: one ADDED (a git path source reads only its own repository); the source-roots requirement MODIFIED
(two scenarios for `git` and `repo` sources).

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- When a git or repo source names a folder inside a repository rather than the repository's top folder, SemSource
  refuses it: the web and agent add routes reject the request, and a source from the configuration file reports the
  error on its status, naming both folders, and keeps retrying instead of reading the enclosing repository's history.
  A setup that registered a subfolder of a larger repository as a repo must register the code folder as a code source
  and the top folder as the git source.
- When a folder registered over the web or agent add routes keeps its git data elsewhere, through a pointer file or
  a link, it is accepted only if that data also lies inside the allowed source folders and can be found; a worktree or
  submodule whose repository lives outside them is refused there. Sources from the configuration file and SemSource's
  own branch checkouts keep working as today.
- When the pointer file is changed after a source was accepted, SemSource does not re-check where it points; anyone
  able to rewrite a registered repository's git files is trusted, as they already are for the rest of its history.

## Non-goals

Re-checking git metadata after admission (`.git` file target, `objects/info/alternates`, `commondir`); `ast`, `docs`
and `config` sources at a subdirectory (they read files, not history, and stay accepted); submodule ingestion under
`submodules: true`; SemEngine. Every new or modified test carries a `// spec:` citation and asserts literal values.
