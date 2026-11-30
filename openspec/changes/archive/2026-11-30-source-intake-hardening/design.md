Drafted-by: claude (claude-fable-5-2; reasoning effort was not reported to this run). Lines opened at `main` `32050d2`.

## Context

- **Admission.** `SourceEntry.Validate` requires only a URL or a path for `git` and `repo` (`config/source.go:280-292`).
  It is the one check every route crosses: file load (`config/config.go:238`), `semsource add` (`cli/add.go:69`) and
  both spawn entry points (`internal/sourcespawn/sourcespawn.go:159`, `:264`), which serve NATS
  (`processor/source-manifest/ingest.go:122-151`), HTTP (`http_sources.go:44-76`) and MCP
  (`processor/mcp-gateway/tools.go:71-86`). The git-source component's own `Validate` checks presence only
  (`processor/git-source/config.go:64-70`).
- **Allowlist.** `sourceallow.Enforce` returns early for a URL-only source (`internal/sourceallow/sourceallow.go:24-26`)
  and compares cleaned text, resolving no links (`:38-46`, `:59-66`). Only HTTP (`http_sources.go:62`) and MCP
  (`tools.go:77`) call it; NATS and the file are operator-trusted by its package comment (`:1-5`).
- **Git.** The add path resolves the default branch inside the request (`internal/sourcespawn/components.go:171-173`).
  Two commands take the URL, neither with `--`: `clone` (`workspace/workspace.go:189-198`) and `ls-remote`
  (`:292`). `pull` uses `origin` (`:208`, `:228`). Branch names are already refused when they begin with a hyphen
  (`:269-274`); URLs are not. `ResolveDefaultBranch` documents a local path as valid input (`:281-282`).
- **A validator exists and is never called.** `handler/git.ValidateGitURL` (`handler/git/handler.go:22-27`, `:427-446`)
  accepts `https`, `git`, `ssh` and anything starting `git@`; its only caller since `c90ce32` (`git log -S`) is its test.
- **Token.** `config.GitToken` reads the environment at the point of use (`config/config.go:169-180`; callers
  `components.go:173`, `processor/git-source/component.go:133`, `handler/git/handler.go:370`). `applyAuth` scopes the
  header to the URL's own origin for http and https alike, and falls back to an unscoped header, sent to every http
  host including submodule hosts, when the URL is ssh, scp-style or a path (`workspace/workspace.go:247-266`).
- **Links.** No ingestion code calls `EvalSymlinks` or tests `ModeSymlink`. Every walk is `filepath.Walk`, which does
  not descend a linked directory but hands a linked file to a reader that follows it: doc (`handler/doc/entities.go:263-284`,
  `:315`), cfgfile (`handler/cfgfile/handler.go:96-122`, `:157-183`, watch `:290`), shared watcher
  (`handler/internal/fswatcher/fswatcher.go:213`, `:368-376`), AST (`processor/ast-source/component.go:911-934`,
  `handler/ast/handler.go:185-204`, `source/ast/watcher.go:448-455`, the `ParseDirectory` walk in each `source/ast/*/parser.go`),
  media (`handler/image/handler.go:140-175`, `handler/video/handler.go:129-180`, `handler/audio/handler.go:130-180`).
- **HTTP add** decodes the body without reading `Content-Type` (`processor/source-manifest/http_sources.go:50-52`).
- **Forms in use today** (lines in tasks 1.6 and 2.1). Schemeless `host/path` URLs: `README.md:123`,
  `configs/semsource-example.json:6` and ten test lines. A local path as the URL: three spawn tests and seven
  `workspace` tests. Plain http: only the two token-delivery tests. `file://`: only a submodule URL in test setup
  (`workspace/ensure_submodules_test.go:106`). `docs/QUICKSTART.md` (`:48`, `:68`, `:201`, `:217`) is https only.

## Goals / Non-Goals

Goals: no caller-supplied string reaches git where options are parsed; a URL cannot name a local repository; the
token leaves only over https to listed hosts; no source reads outside its resolved root. Non-goals: as `proposal.md`.
Entity IDs do not change: both slug functions drop the scheme (`entityid/entityid.go:132-137`, `workspace/workspace.go:162-181`).

## Decisions

### D1 Where a git URL is checked, and what passes
- **A (recommended).** One validator in `config`, replacing the uncalled one, called from `SourceEntry.Validate` and
  from the git-source component's `Validate`. It accepts `https://host/…`, `ssh://[user@]host/…` and `git@host:path`,
  each with a host that starts with a letter or digit, and refuses everything else: no scheme, a local path, any
  other scheme, a leading hyphen. `workspace` refuses a URL beginning with a hyphen and passes `--` before the URL in
  `clone` and `ls-remote`, but stays transport-agnostic. Cost: about twenty fixture lines and two doc examples move
  to `https://`; three spawn tests need a served remote. Blast radius: every admission route, and retained component
  configurations at boot. Forecloses a URL as a way to name a local repository.
- **B.** Also gate the scheme inside `workspace`. Cost: its hermetic local-path tests need a bypass, and the bypass is the hole. **C.** Only the hyphen refusal and `--`. Cost: a URL still clones a repository outside `source_roots`.
- **Adopter seam.** A `semsource.json` whose git URL has no scheme, as the README and example config show today,
  stops loading; `semsource validate` names the accepted forms. Writing `https://` in front changes no entity ID.
  A deployment that passed a directory as `url` moves it to `path` and lists its parent in `source_roots`.
  `init` and the wizard wrote that form for a repository with no remote (`cli/detect.go:118`); they now write `path`, so that install's git system slug becomes the directory name and its commit IDs change (owner ruling 2026-11-30).

### D2 Plain `http://` and `git://`
- **A (recommended).** Refuse both. No doc, compose file or fixture uses either as a git remote; the only plain-http
  remotes are the two token tests, which D3 moves to TLS anyway. Cost: an http-only internal mirror cannot be a
  source. Forecloses nothing a later explicit opt-in setting could not restore.
- **B.** Keep `http`, never sending the token over it. Cost: content anyone on path can alter becomes graph facts.
  Blast radius: every http source. Forecloses nothing. **Adopter seam:** such a remote fails to load after upgrade.

### D3 Where the git token goes
- **A (recommended).** `SEMSOURCE_GIT_TOKEN_HOSTS`, comma-separated, read from the environment beside the token and
  never persisted. Unset or empty means `github.com`. An entry is `host` or `host:port`, compared case-insensitively
  with the URL's authority. The header is configured only for `https://<entry>/`, one per listed host, never
  unscoped. Cost: one more variable for non-GitHub hosts. Blast radius: every authenticated clone, pull, branch
  lookup and submodule fetch. Forecloses token use over http and the accidental all-hosts header for ssh parents.
- **B.** Keep host-follows-URL, restricted to https. Cost: whoever can add a source still chooses the receiving host.
  **C.** Host list in `semsource.json`. Cost: it is replicated to the config bucket; credential settings stay outside it.
- **Adopter seam.** Setting the variable replaces the default, so a GitHub Enterprise deployment that also clones
  from `github.com` lists both. Do nothing on GitLab, Gitea or Enterprise and private clones fail authentication at
  the first pull after upgrade; public clones keep working. There is no "no hosts" value: unset the token instead.

### D4 Symbolic links
- **A (recommended).** One leaf helper (standard library only) answers whether a path's resolved location is inside
  a resolved root. Every walk and every watch read path listed in Context calls it for an entry that is a link. A
  link that resolves outside, or does not resolve, is skipped and counted, with one summary line per root per pass.
  A link that resolves inside is read under the link's own path, as today. Linked directories stay not descended.
  `sourceallow.Enforce` resolves the path and each root before comparing and refuses a path it cannot resolve. Cost:
  one `Lstat` per file, one resolve per link. Blast radius: all six filesystem sources. Forecloses linking shared
  files into a source tree from outside it.
- **B.** Skip every link. Cost: in-tree links vanish from the graph for no gain. Forecloses nothing. **C.** Check only
  at registration. Cost: a link created after registration is still followed.
- **Adopter seam.** Files reached through an outward link stop being ingested, and their entities go stale by the
  normal staleness pass; register the target directory as its own source to keep them. A registration over HTTP or
  MCP for a path that does not exist yet is now refused: create the directory first.

### D5 Content type on the HTTP add route
- **A (recommended).** After authentication and before decoding, refuse with 415 unless the media type is
  `application/json` (parameters allowed). Cost: the test helper and any client omitting the header. Forecloses a form
  post reaching the decoder. **B.** Leave it. Cost: the write route accepts a body type a cross-site form can send.
  **Adopter seam:** a client without the header gets 415.

## Risks / Trade-offs

- A system directory can itself be a link (macOS temp, `/var`); both sides are resolved before comparing.
- A link can change between check and read; the check runs on every pass and event. Hard links are out of scope.
- Git may follow a redirect from a listed host (Open Question 2). Submodule URLs come from repository content and
  keep git's defaults; only the token rule (D3) applies to them.

## Migration Plan

No storage break and no identity change. Additive steps first (validator, `--`, helper, host setting), then the two
breaking switches in separate commits (URL enforcement; token scoping), then fixtures and docs. The beta.12 adoption
note gains two "What you must do" items. Rollback is the previous image; nothing persisted changes shape.

## Open Questions

1. **Owner ruling: a URL with no scheme.** Refuse it (recommended, D1-A), or rewrite it to https? Rewriting keeps the
   README example loading but silently changes what a string means; today git reads that form as a relative path.
2. **Owner ruling: redirects while the token is attached.** Recommended: a test first shows whether the header reaches
   a second host on redirect; if so, token-bearing commands disable redirects, and a renamed repository fails until
   its URL is updated. I could not settle git's behaviour by reading this repository.
3. **Owner ruling: a URL that embeds a password.** Recommended: refuse it in D1's validator; the URL is written to
   replicated configuration and logged (`internal/sourcespawn/components.go:177`, `:191`).
