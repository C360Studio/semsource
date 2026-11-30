# SemSource beta.12 — consumer adoption note

Audience: SemTeams, SemDragon, and any deployment moving from `v1.0.0-beta.11` to `v1.0.0-beta.12` (SemEngine
`v0.1.0-alpha.8` plus three graph-index fixes, pinned at untagged commit `b4def72`, #428/#437). This is the delta since beta.11; the tag is tracked on #408. Coming from beta.10 or
earlier, read the [beta.11 adoption note](beta11-adoption-note.md) first (or the
[SemEngine adoption note](semengine-adoption-note.md) from beta.9): one reseed covers every break in the chain.

## What you must do

**1. Remove `streams` from `semsource.json` if it sets it.** The key is gone, and the strict decoder refuses a file
that still carries it (`semsource validate` prints):

```text
semsource: validation failed: config: parse JSON: json: unknown field "streams"
```

Replace it with `graph_stream` ([below](#graph-stream-posture)), or drop it to take the defaults. Run
`semsource validate` before you restart.

**2. Provision fresh storage and re-ingest.** Config-file, git, document and media entity IDs changed, and a server
that still holds the beta.11 `GRAPH` stream refuses boot. There is no alias, rewrite, or migration. For Compose:

```bash
docker compose down -v   # removes the nats-data volume
docker compose up -d     # fresh provision + reseed from source
```

Wait for `/source-manifest/status` → `phase: "ready"`, then `index.ready: true`, before the first query (`ready` does
not wait for entities still in flight; see the `ingestion-readiness` spec). Two reasons an in-place upgrade is not
enough:

1. Config-file, git, document and media IDs changed ([next section](#entity-id-changes-since-beta11)). IDs are never
   aliased or rewritten, so beta.11's entities stay in `ENTITY_STATES` beside the new ones, as orphans.
2. A server still holding the beta.11 memory `GRAPH` stream refuses boot ([GRAPH stream](#graph-stream-posture)).

`nats stream rm GRAPH` clears only the second. It leaves the old IDs, so it is not a substitute for the reseed.

If a media source sets `file_store_root`, empty that directory along with the NATS volume. Media blob keys changed
with the media IDs, and the old blobs are not reachable from any new entity (#454).

**3. Give every git source URL an accepted form.** A `git` or `repo` source's `url` must be `https://host/path`,
`ssh://[user@]host/path` or `git@host:path`. Configuration load, `semsource validate`, `semsource add`, and the NATS,
HTTP and MCP add routes refuse anything else with `VALIDATION_FAILED`, before any git command runs: a URL with no
scheme, `http://`, `git://`, `file://`, a filesystem path, a URL beginning with a hyphen, one that embeds a
password, or one holding whitespace (a space, a no-break space), a control character or an invisible formatting
character (a zero-width space, a bidirectional override); write a space in an https path as `%20`. `semsource
validate` prints, for a URL with no scheme:

```text
semsource: validation failed: config: sources[0]: source type "git": git url has no scheme; accepted forms are https://host/path, ssh://[user@]host/path and git@host:path; a local repository is registered with path
```

Write `https://` in front of a URL that has no scheme (`github.com/org/repo` becomes `https://github.com/org/repo`);
no entity ID changes, because the system slug drops the scheme. A workspace checkout cloned from the `http://` form of
the same URL is reused, and its origin is set to the `https://` URL before its next fetch. A checkout whose saved
origin differs from the configured URL in any other way is left untouched and the source fails with an error naming
that directory: remove or move the checkout, or correct the URL. That covers another transport (`ssh://` or
`git@host:path`), a `.git` suffix, a trailing slash, host letter case, a written-out port and a user part, as well as
distinct repositories whose names map to one checkout directory, such as `widgets_core` and `widgets-core`, or
`widgets.git` and `widgets`, on one host. A local repository moves from `url` to `path`; to register it over HTTP or
MCP, list its parent in `source_roots`. `semsource init` wrote that form in a
repository with no remote and now writes `path` instead; move the value from `url` to `path`, or run `semsource init`
again. Such an install's git system slug becomes the repository's directory name, so it gets new commit, author and
branch entity IDs and re-ingests its history once.

**4. Set `SEMSOURCE_GIT_TOKEN_HOSTS` if your git token is for any host other than `github.com`.**
`SEMSOURCE_GIT_TOKEN` is now sent only over https and only to the hosts named in `SEMSOURCE_GIT_TOKEN_HOSTS`
(comma-separated, `host` or `host:port`, read from the environment like the token and never persisted). Unset or
empty, it is `github.com`. A value replaces that default, so a deployment that clones from `github.com` and from its
own host lists both:

```bash
SEMSOURCE_GIT_TOKEN_HOSTS=github.com,git.example.com
```

A deployment on GitHub Enterprise, GitLab, Gitea or any other host that does not set it keeps cloning public
repositories, but its private clones fail authentication at the first clone or pull after the upgrade. A fetch from a
listed host that answers with a redirect now fails instead of following it, because git would send the token on to
the redirect target; update the URL of a repository that was renamed or moved. There is no value meaning "no hosts":
to send the token nowhere, unset it.

**5. If you set `SEMSOURCE_API_TOKEN`, send it on every HTTP read.** The token now guards every route on the HTTP port,
not only MCP and source mutation (#504): status, the source list, code and doc context, version diff and GraphQL
answer `401` without `Authorization: Bearer <token>`, and so does a path no route serves. Only `/health`, `/healthz`
and `/readyz` stay open. A readiness poller sends the header and keeps waiting for `phase: "ready"`. While the token
is set the `/ws` WebSocket export does not start (it cannot check the token), the `ui` profile does not work, and
live-state consumers query instead. Under Compose the token now reaches the container: before, the compose file
dropped it, so a stack started with the token set was not guarded at all. Without the token nothing changes. The
[MCP quickstart](mcp-quickstart.md#3-optional-enable-the-bearer-token) lists what stays open.

## Source intake hardening

Beyond items 3 and 4, these changes need nothing unless you relied on the old behaviour:

- **A symbolic link that resolves outside its source root is skipped.** Every filesystem source (code, documents,
  config files, images, video, audio) skips such a link unread, in the walk and on a watch event, as it does a link
  that does not resolve. Each pass logs one warning per root that skipped any,
  `skipped symbolic links that do not resolve inside the source root`, with the count. A link that stays inside the
  root is still read under its own path, and linked directories are still not descended. Files reached only through
  an outward link leave the graph through the normal staleness pass; register their directory as its own source to
  keep them. A configured root that is itself a link to a directory is now ingested; before, it produced nothing.
- **`source_roots` resolves links before comparing.** An HTTP or MCP registration whose path is, or passes through, a
  link to somewhere outside every listed root is refused, and so is a path that does not exist yet: create the
  directory first. A path with a `..` element is refused as well; send it without one. So is a path holding a glob
  character (`*`, `?`, `[` or `\`), which the AST source would expand as a pattern at startup and so could index a
  sibling directory instead; a glob in `semsource.json` still expands.
- **A `git` or `repo` source must name a repository's top level** (#507). Git looks for a repository in the
  registered directory and then in each parent, so a source at a subdirectory read the enclosing repository's
  history under the subdirectory's name. Before every ingest and every poll, SemSource now checks that the registered
  directory, links resolved, is the top level git finds there. A source from `semsource.json` that fails the check
  keeps retrying its seed and stays unready, its `last_error` naming the registered directory and the enclosing top
  level; once a clone lands there, the next attempt ingests. Over HTTP or MCP the add is refused before anything is
  written, and the repository's git directory and common directory, links followed, must also lie inside a listed
  root, whether `.git` is a directory, a link to one or a `gitdir:` file. A linked worktree or submodule whose
  repository is under the roots is accepted. To index a subdirectory of a larger checkout, register it as `ast` and
  register the checkout's top level as `git`. Branch and submodule discovery at such a source reports a new state,
  `refused`; the branch or submodule sources an earlier build discovered for it alone stop starting at the next boot,
  and while running status lists them as pending removals with `restart_required`.
- **`POST /source-manifest/sources` requires `Content-Type: application/json`.** A request without it, or with another
  media type, gets `415` before its body is read. Parameters such as `charset=utf-8` are accepted.

## Entity-ID changes since beta.11

Config-file, git, document and media entities change, and so do the git entities of an install that `semsource init`
created in a repository with no remote ([item 3](#what-you-must-do)). Code (AST) and url IDs are the same as in
beta.11. Anything that stores or hard-codes one of the changed IDs must re-resolve it after the reseed
(#393/#422, #453/#454/#455).

- **Git commit IDs carry the full SHA** (#453). A 7-character prefix let two commits share one entity in a large
  repository. The short SHA stays the `source.git.commit-short-sha` fact; an ID built from it no longer resolves.
- **Name-derived instances use a reversible encoding** (#455). It applies to documents and their passages,
  object-store documents, git authors and branches, and media. Letters, digits and `-` stay as they are; every other
  byte, `_` included, becomes `_` and two hex digits. A name that starts with any other byte, or with `0`, gets a
  leading `0`. So `docs/a.md` is `docs_2fa_2emd`, `feature/x` is `feature_2fx`, and `main` stays `main`. Paths
  that differ only in punctuation (`docs/a-b.md`, `docs/a/b.md`, `docs/a.b.md`) are now separate documents instead
  of one. A passage's instance encodes `<path>#<4-digit ordinal>`.
- **Very long names get a hashed instance, never a truncated one.** An ID that would pass 256 bytes uses
  `0h` + the SHA-256 of the name. To keep room for it, `namespace` plus `platform_id` may now total at most 76 bytes
  (was 134); a longer pair fails `semsource validate` (#516). A git commit, author or branch ID that still cannot fit
  under a very long repository name is refused, logged and counted, and nothing is published for it (#515).
- **Media IDs come from the file's path within its root, not its content** (#454). Editing a file updates its entity
  in place, two identical files at two paths are two entities, and a media source whose roots share a directory
  name (`/a/photos`, `/b/photos`) is refused at validation. Blob keys are
  `<kind>/<lowercase hex SHA-256 of the full entity ID>/<suffix>` (`original`, `thumbnail`, `keyframe`), so they stay
  distinct on a case-insensitive store.
- **Media entities go stale with their file.** Each one carries an `entity.lifecycle.owner` fact, and a deleted
  watched file is marked stale.
- **Keyframes are identified by the selected source frame's presentation time in microseconds,** in every extraction
  mode. Interval mode now picks the first source frame in each slot instead of re-timing frames onto the grid. After
  a complete extraction, a video references its current keyframes, and a keyframe an edit drops is marked stale. A
  failed or partial extraction marks and clears nothing; the video then records `failed` and references no keyframe.
  A video whose keyframes change also carries `source.media.keyframe-publication`, an opaque stamp naming the
  publish that supplied its keyframe list; treat it as provenance, not content.
- **Known limitation: two keyframe ordering races (#522).** A dropped keyframe can stay live, with nothing further
  marking it, when a superseded publish's keyframe first applies on another graph-ingest lane after the video and its
  staleness pass, or when the source restarts while graph-ingest lags with a first publish still queued. Neither is
  a regression: earlier releases never marked dropped keyframes stale. The fix waits on a supported applied-through
  signal from SemEngine (C360Studio/semengine#823).

- **Dependency IDs no longer carry the version.** The instance is `hash(coordinate)-hash(declaring file)`: the
  coordinate is the Go module path, the npm package name, the Maven `groupId:artifactId` (plus `:type:classifier`
  when either is set), or the Gradle `group:name`. A version bump now updates the same entity in place instead of
  minting a new one. The old ID is never retracted, aliased or rewritten.
- **Image IDs no longer carry the tag or digest.** The instance is built from the name alone. A colon is a tag
  separator only after the last slash, so a registry port stays in the name (`registry:5000/team/app:1.0` is named
  `registry:5000/team/app`).
- **Several versions or tags in one manifest fold into one entity.** `source.config.dependency-version` and
  `source.config.image-name` are sorted multi-valued facts; each image reference (`golang:1.22`, `golang:1.23`) is one
  value of `source.config.image-name`, and the image's `dc.title` is the bare name. A consumer that read a single
  value must accept several.
- **A Gradle `:classifier` or `@ext` is part of the ID, not the version.** A plain jar and its `natives-*` variant stay
  two entities, as Maven's type and classifier already did. The classifier is `source.config.dependency-classifier`
  and the extension `source.config.dependency-type`; neither is in `dependency-version` any longer.
- **Dependencies carry their declaring manifest's absolute path** in `source.config.file-path`, as modules, packages,
  projects and images already did. The staleness pass judges them by it.

A restart does not reconcile a version that became `dependencyManagement`-managed while the process was down: a managed
version emits no fact, so the old value stays until the next known change to that manifest
(`// shortcut:` in `handler/cfgfile/entities.go`).

## GRAPH stream posture

The raw `streams` block is replaced by one setting. Everything else about the `GRAPH` stream is fixed for both
postures: the five `graph.ingest.*` subjects, workqueue retention, discard `new`, a one-hour age bound, one replica.

```json
{
  "namespace": "acme",
  "sources": [{"type": "ast", "path": "./", "language": "go"}],
  "graph_stream": {"posture": "durable", "max_bytes": 1073741824}
}
```

- **`posture`**: `durable` (the default) stores `GRAPH` on file, so a fact NATS accepted but graph-ingest has not yet
  applied survives a NATS restart. `ephemeral` keeps beta.11's memory storage, so a NATS restart loses those facts. An
  unknown value fails the load and names the posture.
- **`max_bytes`**: optional, positive, bounds the unapplied backlog. The default is 256 MiB. At the bound a publish is
  refused and retried within a bounded budget, then counted as a failure on the source's status; nothing is evicted
  ([entity-publish-integrity](../../openspec/specs/entity-publish-integrity/spec.md)).
- Durability is bounded by the one-hour age bound and needs NATS to keep its disk. The bundled Compose NATS keeps
  JetStream state on the `nats-data` volume, so `docker compose down -v` also clears `GRAPH`. `GRAPH` still holds
  transport only, never graph state; that lives in `ENTITY_STATES`.

**A server holding the beta.11 `GRAPH` stream refuses boot.** The memory stream's storage differs from the declared
file storage, and the server refuses a storage-type change on a live stream. SemEngine reports it as `reconcile stream
"GRAPH" failed: existing stream diverges in a field that cannot be reconciled in place`, naming
`storage: observed=memory declared=file`. The stream is left untouched. `docker compose down -v` (already required) or
`nats stream rm GRAPH` clears it. Switching posture later, in either direction, needs the same reset.

**Measured cost of `durable`** (#395/#423, one machine: M3 Pro arm64, Docker Desktop, fresh NATS per run,
`watch: false`). On an 8,439-entity self-seed (a `git archive` of `main`; ast go, doc and config sources;
`max_bytes` 2 GiB; three seeds per posture, alternating) the median drain was 13.75 s durable against 13.25 s
ephemeral: +0.5 s, +3.8%, inside the 15% or 2 s bar. The run-to-run spread (7.50–14.79 s durable, 9.57–19.47 s
ephemeral) is larger than the difference. All 8,439 entities landed in every run with no refusals, and peak `GRAPH`
size was about 400 KB in both. On a 1,041-entity fixture the roughly one-second ready tick dominates both postures
(1005 ms against 1004 ms), so it cannot separate them. This is one author-run measurement, not reproduced elsewhere.

## Index records and their reset

The `b4def72` pin adds one SemEngine KV bucket, `GRAPH_INDEX_RECORDS` (semengine#774). graph-index keeps one record per
entity of the index rows it wrote, so a warm restart skips entities whose rows already match. It costs about 1,980 bytes
per entity, about 1.2× the five index buckets together on upstream's measured corpus. Plan NATS storage for it. A
reseed (`docker compose down -v`) clears it with everything else, and the SemSource cutover purges it with the index
buckets.

A restart trusts a matching record and does not look at the rows behind it. It does **not** repair:

- index rows edited or deleted by hand, or an index bucket emptied in place or restored from a backup;
- rows written by an older graph-index that kept no records, when records already exist;
- rows left by two SemSource processes running on one NATS store at once. Stop the old one before starting the new
  one;
- writes the NATS host lost to a power cut.

In any of these cases, `index.ready` can report true while structural queries return incomplete results. **The
reset:** stop SemSource (graph-index runs inside it), delete only the record bucket on *that deployment's* NATS, then
start SemSource again. Every SemSource store uses the same bucket name, so point the `nats` CLI at the stopped stack
explicitly rather than at its default context. With the bundled NATS service, run these from the Compose project you
are repairing (same directory, `-p` and `--env-file` as you started it with); `docker compose port` resolves the
published client port, including a `NATS_HOST_PORT` override:

```sh
(
  set -eu
  addr=$(docker compose port nats 4222)
  case "$addr" in
    "" | *:0) echo "no published NATS port for this Compose project; nothing deleted" >&2; exit 1 ;;
  esac
  NATS_SERVER="nats://$addr"
  docker compose stop semsource
  nats --server "$NATS_SERVER" kv info GRAPH_INDEX_RECORDS   # read-only: confirm it is the store you mean
  nats --server "$NATS_SERVER" kv del GRAPH_INDEX_RECORDS -f
  docker compose start semsource
)
```

The subshell stops at the first failure: if the port lookup fails or this project's NATS is not running, nothing is
stopped or deleted.

With an external NATS (`NATS_URL`), set `NATS_SERVER` to that URL and pass the same credentials and account
SemSource uses.

The next start lists every entity once, repairs its rows from `ENTITY_STATES`, and records it again, at the cost of
one listing per entity. Never delete the bucket while SemSource runs: every entity that changes afterwards fails, and
queries are refused until a restart. The limits are SemEngine's, listed under "Known limits" in the pinned
`processor/graph-index/README.md`.

## Fixes that need no action

None of these changes an ID or a config key.

- **#399**: a full `GRAPH` stream at boot no longer crash-loops. `source-manifest` retries its manifest and
  predicate-schema broadcasts in the background (500 ms backing off to 10 s) instead of failing `Start`. `phase:
  "ready"` does not wait for them.
- **#400**: a `repo` source's `index_interval` now reaches its `ast` child. It was dropped, so the 60 s default applied
  whenever `watch: true`.
- **#401**: the periodic reindex no longer rewrites unchanged folder and repo entities. A container whose statements,
  apart from `dc.terms.created`, equal the last this process published is skipped. Seed, watch and reconcile publishes
  still send, and the reindex still re-parses every file, so reparse CPU is unchanged.
- **#402**: the core image is also tagged with the `v` prefix, `ghcr.io/c360studio/semsource:v1.0.0-beta.12`, as the
  UI image already was. beta.11 is not retagged; the beta.12 tag run is the first to exercise it, and
  `docker buildx imagetools inspect` on both tags should resolve to one digest.
- **#405**: ADR-0003 no longer claims that runtime `add_source`/`remove_source` republish the manifest. It is
  published once, at start. Documentation only.
- **#406**: graph-index's `Stop` drops queued index work instead of draining it (semengine#768, #428), so an index
  backlog no longer uses up the 30 s stop deadline; the next boot replays the store anyway. Compose also sets
  `stop_grace_period: 40s` for `semsource`, so Docker's 10 s SIGKILL (exit 137) no longer pre-empts the process's
  own deadline. The remaining stop-path fixes are #439 and #481, below.
- **#419**: the doc, config, image, video and audio watchers flush a path once it goes quiet for the debounce delay,
  or five delays after its first pending event. A burst no longer emits one event per tick boundary. A single save
  now lands about one delay later (500 ms by default). The ast watcher is separate and unchanged.
- **#424**: a config-file lifecycle pass that loses a compare-and-set to the source's own republish
  (`revision_mismatch`) re-runs, up to three attempts, instead of leaving a stale mark in place. Any other error
  returns at once.
- **#377**: `code_search`, `code_context` and `doc_context` expose the substrate's `merge` answer, and the tool
  descriptions name `merge.honoured`. A test pins it at Tier 1 (merged and provider down) and absent at Tier 0.
- **#403**: a warm restart of a large corpus reaches `index.ready` in about 3.5 minutes. The `b4def72` pin
  (semengine#774) replaces graph-index's per-entity `PREDICATE_INDEX` listing with a record per entity in
  `GRAPH_INDEX_RECORDS`. Measured on the dogfood host (about 42k entities): 3 min 24 s, down from 38 min on the
  `3d823c8` pin and about 45 min at beta.11, with zero `_INBOX` slow-consumer drops (about 106k before).
- **#438**: an idle instance no longer re-runs staleness passes it never finishes. The ast periodic sweep runs a pass
  only after boot, a change, or a 30-minute resync (#441). supersession queues lifecycle requests and runs each pass
  on its own context, so a pass at 42k entities is no longer cut off at 30 s and re-sent every sweep (#448).
- **#439**: a graceful stop at idle exits 0. Stop ends a running staleness pass instead of waiting it out (#448).
  Measured on the dogfood host: an idle stop takes 0.25 s.
- **#481, #450, #451**: a stop during a backed-up reseed no longer runs every later component out of time. All
  publishers stop flushing at one shared cutoff, 20 s into the 30 s stop, leaving 10 s for the components stopped after
  them. A cancelled seed stops sending at once, every source stops its publisher, and a stop reports only the entities
  lost during that stop (#484). Measured on the dogfood host: such a stop took 20.3 s (30.3 s before) with no deadline
  errors in any component.
- **#487**: the git, url, objectstore and media sources also stop at the next entity once cancelled, without a warning
  per remaining entity. An object-store object left unpublished by an interrupted pass is fetched again on the next
  one, and an interrupted edit is reconciled when it is retried (#488).

## Behavior you can observe

- **Deleting a manifest marks its entities stale** (#393/#422). Every entity it declared carries
  `entity.lifecycle.stale`, and re-creating the manifest clears the marker. This runs only for `watch: true` sources:
  a watching source also sweeps its roots once the seed settles, so a manifest deleted while SemSource was down is
  marked on the next start. A `watch: false` source is a frozen snapshot and never goes stale.
- **A dependency a manifest stops declaring is kept, and not marked stale.** Only the manifest's edge to it goes.
  Marking it is [#421](https://github.com/C360Studio/semsource/issues/421), which needs a design.
- **Fewer idle writes.** After the first reindex an idle tree no longer rewrites every folder and repo entity each
  `index_interval` (#401). Idle `ENTITY_STATES` write rate and CPU on the released image are measured under #407.

- **A stop that cuts off undelivered entities still exits 1.** When GRAPH refuses writes at shutdown, the entities
  still buffered at the flush cutoff are counted as lost, and the stop fails with `entitypub stopped with N undelivered
  entities`. The next start reseeds them. Components stop one at a time, so a source's seed keeps publishing until its
  own stop begins.
- **The lifecycle trigger reply means "accepted", not "done"** (#448). A request on `graph.LifecycleTriggerSubject`
  that passes validation is queued and answered `{"accepted": true}`; its counts are no longer filled in. A failed pass
  is reported in supersession's log.

## Known open items

- **Untagged SemEngine pin.** beta.12 builds on SemEngine commit `b4def72` (`v0.1.0-alpha.8.0.20261127190819-b4def727267a`),
  not a tag. `go.sum` fixes it exactly; the next SemSource release moves to the first SemEngine tag that carries it.
- **#421**: a dependency a manifest stops declaring is not marked stale (above).
- **Post-tag measurements**: the scorecard regrade (#387) and the dogfood measurement on the released image (#407)
  are recorded after the tag.

Questions: file a SemSource issue that references #408.
