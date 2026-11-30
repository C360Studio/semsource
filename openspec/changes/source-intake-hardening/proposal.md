# Source intake hardening: git URLs, the git token, and symbolic links stay inside their trust boundary

Approved-by: Coby Leuschke (2026-11-30) sha256:22764a7b3c89
Track: design (adds spec Requirements in three capabilities; changes which configurations load and where a credential is sent).

## Why

A whole-repository review of `main` at `32050d2` found three trust-boundary gaps, reachable by whoever can register a
source (MCP `add_source`, HTTP `POST /source-manifest/sources`, NATS `graph.ingest.add.*`) or write into a source tree.

1. **A git source URL is not validated.** `config.SourceEntry.Validate` checks only that a URL or a path is present
   (`config/source.go:280-292`), and the add path hands it to git during the request
   (`internal/sourcespawn/components.go:171-173`, `workspace/workspace.go:196`, `:292`). A URL that git would read as
   an option is not refused, and a URL naming a local repository is cloned although it lies outside `source_roots`,
   because a URL-only source skips that allowlist (`internal/sourceallow/sourceallow.go:24-26`).
2. **The git token follows the URL.** `SEMSOURCE_GIT_TOKEN` is attached for whichever host the URL names, over http or
   https, and for every http host when the URL is not http(s) (`workspace/workspace.go:247-266`).
3. **Ingestion reads through symbolic links.** No handler resolves a link before reading it, and the path allowlist
   compares text (`internal/sourceallow/sourceallow.go:38-46`), so a link inside a registered root can make a file
   outside it part of the graph.

## What Changes

- **BREAKING: a git URL is checked before git sees it.** Accepted: `https://`, `ssh://`, and `git@host:path`.
  Everything else fails `semsource validate`, boot and every add route: `http://`, `git://`, `file://`, a local path,
  a URL with no scheme, and a URL that begins with a hyphen. A local repository is registered with `path`, which
  `source_roots` governs. Every git command that takes the URL passes `--` first.
- **BREAKING: the git token is sent over https only, and only to listed hosts.** A new `SEMSOURCE_GIT_TOKEN_HOSTS`
  (comma-separated) names them; unset, it is `github.com`. A deployment that uses the token with another host must
  set it, or private clones there fail authentication after the upgrade.
- **A symbolic link that resolves outside its source root is skipped,** in the walk and in the watch path of every
  filesystem source, and the path allowlist resolves links before it compares. A link that resolves inside is read.
- **`POST /source-manifest/sources` requires `Content-Type: application/json`.** The beta.12 adoption note, README and ROADMAP say all of the above. One entity ID change: `init` now records a repository that has no remote by `path`, so its git system slug becomes the directory name and its commit IDs change (reseed). Consumers: SemTeams (its
  curator adds repositories over NATS), SemDragon, and any operator `semsource.json`.

## Capabilities

`runtime-configuration`: the git-token requirement MODIFIED, one ADDED (git URL validation). `source-lifecycle`: two ADDED (resolved-path allowlist; JSON content type). `asset-ingestion-guards`: one ADDED (no read outside the root).

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- When a git source names its remote in any form other than a secure web address or a secure-shell address,
  SemSource refuses it at validate, at boot and on every add route; a setup that wrote the remote without a
  protocol, as the README example does today, must add one before it loads again.
- When setup runs in a repository that has no remote, it records the repository by its folder, not as a remote;
  the history records of such an install get new identifiers, so it re-ingests them once after the upgrade.
- When a git remote uses unencrypted web or the anonymous git protocol, it is refused too; a mirror reachable only
  that way can no longer be a source.
- When the git token is set, it is sent only over an encrypted connection and only to the hosts you list, which is
  the public GitHub host until you list others; a deployment on its own GitHub Enterprise, GitLab or Gitea host must
  list that host or its private clones stop authenticating after the upgrade.
- When a file in a source tree is a link to something outside that tree, it is skipped and counted, not read; a link
  that points inside the tree is still read, and a tree that relied on outside links loses those files from the graph.
- When a source is added over the web route without declaring a JSON body, the request is refused.

## Non-goals

Per-identity authentication and read-only roles (#200); making the API token cover the read routes; how the URL source's network dialer treats the unspecified address; submodule URL transports (git's defaults); hard links; SemEngine.
