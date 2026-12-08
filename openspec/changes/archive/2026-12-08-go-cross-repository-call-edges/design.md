# Design

## Context

- Binding scope: the owner's ruling of 2026-12-06 on PR #587
  (https://github.com/C360Studio/semsource/pull/587#issuecomment-7457712927) — "#576 cross-repo linking": link
  callers in another indexed repository, not only disclose them; #581's acceptance stands. This revision applies the
  judge's replacements at `sha256:86fc4f03c651` (comment 7461335822) and `sha256:41c35f665690` (comment
  7461435279), in their wording where given.
- Each `repo` source spawns its own `ast-source` (`internal/sourcespawn/sourcespawn.go:426`); a path's parser gets
  the effective authority from `deps.Platform`, the version-scoped system and the root
  (`processor/ast-source/component.go:276,350,381`); definition IDs end in `entityid.Authority.Build`
  (`source/ast/entities.go:111-133`). `Start` returns before the seed; a path's first fold comes later, in
  `seedPath` (`component.go:436-454,532-545`). A frozen checkout can change or vanish after its single pass
  (`sourcespawn/components.go:105-117`).
- Go calls: `callNameToEntityID` (`source/ast/golang/parser.go:571`) resolves `pkg.Func` only inside the caller's
  module (`inRepoImportDir`, `gomod.go:97`; first-declaration `packageFuncs`, `imports.go:267-283`), else
  `external:<path>.<name>` (`parser.go:597`). `resolveMethodCall` (`methods.go:291-369`) types a parameter or, since
  #577, a local (`locals.go:96,162,203`) and walks fields; every hop's package comes from `methodImportDir`
  (`gomod.go:113`), own module only, so `c.client.SubscribeForRequests` (`processor/code-context/component.go:90`)
  emits nothing.
- Fingerprints include call targets; a full pass republishes any file whose targets changed (`resolution.go:81-120`).
  `code_impact` knows each dependent's incoming role (`caller` for `calls`, `source/fusion/lens/code/code.go:100`)
  and reports the caller's declaration start as `line` (`parser.go:318-319`, `dependents.go:247-254,283-301`).

## Decisions

### D1 The caller emits its own edge to the admitted ID (recommended)

The caller emits its own calls edge to the exact ID admitted by the defining source, including its defining file
and receiver scope. Resolve a package served by the caller's own module with the existing local rules. A directory
inferred solely from the caller's module prefix does not establish that the package is local. When the caller has
no package there and a unique peer serves the import from its separately indexed root module, use that peer's
admitted package for function, field, result and method lookup. If the local package exists but its symbol is
missing or ineligible, preserve the local result. The existing package scan (`imports.go:101-111`) decides "no
package there", since `inRepoImportDir` accepts `example.org/sdk/v2` in module `example.org/sdk` on the prefix alone
(`gomod.go:97-123`). The ID is copied from the D2 view: no second ID builder, alias, peer write or edge writer. A package-qualified call first binds its qualifier through exactly
one of the file's imports, counting aliases and the snapshot's agreed package name for unaliased imports, as
`uniqueBinding` does (`locals.go:136`), then needs exactly one eligible declaration of that name, or it stays
`external:` (two files or a constrained file give no entry). Local resolution, including the first-declaration
`packageFuncs` table, is unchanged. Rejected: query-time matching (a method call on another
module's type leaves no marker), and a post-ingest linker (a second writer of edges for entities it does not own).

### D2 Peers publish a read-only snapshot of admitted declarations (recommended)

Each Go path exposes a read-only view of the declarations its index admitted, including their existing IDs and the
type information needed for field and result lookup. Readers in the same effective authority take a synchronized
snapshot. A path becomes usable after its first successful index and fold, refreshes its module identity and
declarations with indexing, and withdraws its own registration on stop.

- **Content.** The root `go.mod` module path and, per admitted package of that root module (no nested `go.mod` in
  between): its agreed package name; each function with exactly one eligible declaration, with its admitted ID
  and declared result types; each unambiguous type's directly declared fields and the admitted ID of each method
  declared directly on it.
- **Build.** Build the candidate from the folded pass. Install it only once the pass completes and all required
  declaration publications have been accepted by the existing publisher. On cancellation or refusal, keep the
  previous successful view, or leave the path unavailable before its first success. Seed and sweep log per-file
  publication errors and can still return success (`component.go:570-582,830-863`), so the existing publication
  outcome decides, with no graph read-back. IDs come only from that pass's admitted entities. Field and result types are bound with the owner's own
  `uniqueBinding`/`methodImportDir` into (import path, type name), so each type carries its declaring repository;
  a type outside the owner's module is left out. The view is immutable; a per-file watch event does not refresh it
  (`// shortcut: watch-only edits reach peers at the next sweep; upgrade if sweeps are disabled in practice`).
- **Registry.** One process-wide table in `processor/ast-source` under a `sync.RWMutex`: effective authority →
  registrations identified by their path watcher (`component.go:327-395`), each holding one view pointer that a
  refresh swaps. `Stop` removes the registrations of its component's own path watchers; a replacement has distinct
  watchers, so a late `Stop` cannot remove them. No component token is minted. The consumer's `parseMu` plays no
  part in protecting the table.
- **Match.** A consumer pass reads the registry once. Within the effective authority, exclude only the calling
  path's registration. Every other path participates in the unique-owner check, including a sibling in the same
  component (one AST source can own both roots). An import path matches a view whose module path equals it or is
  a slash-delimited prefix of it (`example.org/eng` does not serve `example.org/engine`), and needs exactly one
  eligible owner; two claimants give none. A package the caller's module has resolves locally (D1). Lookups never
  read the peer's disk, live parser or admission callbacks, so a frozen peer stays linked by what it admitted.

Rejected: per-consumer peer parsers over the peer's disk (they link symbols the peer never indexed and lose ones
it still serves once a frozen checkout changes, and copy a parser per consumer-peer pair); a boot-time peer list
(misses sources added while running).

### D3 Scope: Go calls, with the declaring repository threaded through local typing (recommended)

Peer lookup runs only from the call paths: `callNameToEntityID`, `resolveMethodCall`'s parameter and field hops
and final method lookup, and #577's local typing (`initializerFunc`, `resultType`, `uniqueTypeDir`;
`methods.go:326-363`). A type location becomes either a directory in the caller's module or a (peer view, import
path) pair, so a peer constructor returning unqualified `*Client` yields the peer's `natsclient.Client` from its
snapshot entry, and a consumer type also named `Client` cannot capture it. References, implements, embeds and
extends share `typeDir`/`resolveQualifier` and keep in-repo-only behaviour; they and other languages are a
follow-up issue.

### D4 Version semantics, label and freshness (recommended)

Links are by import path and symbol name against the peer's last admitted index; the caller's `go.mod`
require/replace is not read. A symbol the view holds no entry for (absent, unpublished, folded, competing,
constrained or not unique) gets no edge. Mark a cross-system Go caller of this kind with `linked_by:
import_path_and_symbol`: page construction already knows the incoming role, so the label goes on a `caller` whose
system differs from the seed's, and never on a cross-system implementer or reference. `complete` stays about the
graph read. A tracked caller reconciles added, moved and removed targets on its first successful full pass that
observes the peer's updated index. A caller without a periodic pass has no interval guarantee; a one-shot caller
retains its seed result. Sixty seconds is the spawned watched-source default (`sourcespawn/components.go:114-117`).

## Acceptance

The two-repository test (semengine and semsource checkouts) runs `code_impact {"query": "SubscribeForRequests"}`
and asserts, on semengine's `(*natsclient.Client).SubscribeForRequests`, the incoming semsource `caller`
`(*Component).subscribeVerb`, identified by repository `github-com-c360studio-semsource` and path
`processor/code-context/component.go`, with `linked_by`. At `036823a` it verifies the reported declaration start,
281, and the call at 283 within that declaration. The page adds no call-site lines.

## Risks / Trade-offs

- Staleness: until the caller's reconciling pass, an edge can point at a removed symbol (still queryable under
  retention) or miss an added one. A pinned older API links to today's same-named symbol; `linked_by` is the signal.
- Two package-location kinds on #577's merged path; confusing them is the main implementation risk (tests 1.3, 1.3a).

## Migration Plan

New edges only; no identity change and no reseed. Rollback is a revert (the next full pass drops the edges).

## Open Questions

- D1-D4 above, each with its recommended option. Approving accepts all four.

## Round-limit read

Written after round 3's `REQUEST CHANGES` (record 7529594916) on the judge's ruling (comment 7529660388): findings
1-3 block, 4 is a follow-up. Read at `edd9345` against base `d7a33ef`. It rules nothing, and D1-D4 stand.
Architect: claude (claude-fable-5-2, high). Implementer: claude (claude-opus-5-5, high). Reviewer: codex
(gpt-6.2-astra, high). The settings are the herdr launch attestation.

### 1. Do the open findings share a mechanism?

Yes. There are two mechanisms with one cause: the view's inputs are rebuilt after the pass from parser state that
outlives the pass and that other callers write.

- **A parser-lifetime capture map, joined to the pass by path and hash.** Every successful production parse writes
  `passFiles[rel]`, whoever started it (`parser.go:197`, `golang/peers.go:77-85`). A watch parse reaches that line
  with no walk scope (`source/ast/watcher.go:517`, `component.go:687-688,1110-1112,1152`). `BuildView` wants one
  capture with an equal hash per `.go` result (`golang/peers.go:133-141`) and is the map's only pruner (`:142`).
  - Finding 1, watch case: the overwrite keeps the hash and replaces the module origin (`:84`), so `:137` accepts it.
  - Finding 2: the asset guard returns a file-only result before the parser runs (`component.go:1141-1145`,
    `assetguard.go:183-188`). It has no capture, so `:137` rejects the whole pass.
  - Finding 4: a delete event never calls the parser (`watcher.go:496-506`), so its capture is never pruned.
- **A module claim inferred per file from a cache, never observed by the pass.** Each capture's module comes from
  `moduleOrigin`, whose cache trusts go.mod's size and mtime (`gomod.go:57,72`). The root path is whatever the
  captures in the root module say (`golang/peers.go:202-211`).
  - Finding 1, clean-sweep case: a go.mod of equal size and mtime returns the old path.
  - Finding 3: no production capture means no root path, a nil view (`golang/peers.go:148-150`) and a withdrawn
    registration (`ast-source/peers.go:164-166`). That removes a claimant from the owner count (`:111-120`).

### 2. Is that mechanism needed?

The immutable view is needed (D2). The map and the inferred claim are not. `passFiles` entered at `edd9345` alone
(`git log -S passFiles`) to answer round 2 without a disk re-read, and only `BuildView` reads it. The pass already
owns a carrier with the right lifetime. Its `[]*ParseResult` runs from the walk through the fold and publication
to `installView` (`component.go:563-612,829-896`). The cap and the fold edit entities in place and keep each
result's pointer, `Path` and `Hash` (`assetguard.go:195-223`, `idguard.go:40-85`). After the pass only path-to-ID
strings survive (`fileset.go:32-52`). A watch parse returns its own result, which no pass holds
(`component.go:702-717`), and the walk scope already tells a pass's parse from any other (`walkscope.go:8-11`,
`parser.go:130`).

### 3. What is the simplest design that is never worse than the base branch?

"Never worse" is read as four conditions. A cross-repository edge exists only when one pass observed both its
target ID and its module claim. In every other case the caller gets base's answer (`external:` or no edge).
Nothing but the installed view outlives a pass. In-repository resolution does not change.

Every option below keeps the previous view on a genuine failed pass, and only then: a walk error
(`component.go:564-566,830-832`), a cancellation or a refused publication (`ast-source/peers.go:144-151`).

#### R1 Where one pass's declaration inputs live

- **A. On the pass's own results (recommended).** For a parse a walk started, the Go parser attaches the
  declaration skeleton and the file's module directory to the result it returns. `BuildView` reads the results and
  nothing else. The join, the hash check and the "inconsistent pass" outcome go away (`golang/peers.go:137,145`,
  `ast-source/peers.go:159-163`), and with them finding 1's watch case and findings 2 and 4. A directory whose
  files disagree on their module directory serves no package, and the rest of the view installs. Cost: one opaque
  field on `ParseResult` that only the Go parser sets (`entities.go:371-389`), and skeletons held for the length of
  a pass where head holds them for the parser's life. Forecloses refreshing a view from a watch parse, which D2
  already defers.
- **B. In the walk scope, keyed by result pointer.** The same effect without touching `ParseResult`. Cost: the scope
  must outlive `parseDirectory` (`component.go:1052`) to reach `installView`, against its stated expiry
  (`walkscope.go:10`), and a join by pointer remains.
- **C. Keep the map and guard each case.** A pass generation against watch overwrites, a marker on guarded results,
  a prune on delete. It is the smallest diff per finding and a fourth patch round: the join stays, and the next
  caller of `ParseFile` reopens it.

Adopter seam: nothing in configuration or output. Under A or B a new parse path outside a walk cannot touch a view.
Under C its author must know to guard it.

#### R2 Where the root module claim comes from

- **A. The pass reads the root go.mod once, before its walk (recommended).** The read is confined as `gomod.go:56`
  confines it and consults no cache, which closes finding 1's clean-sweep case. Its value is the view's module path
  whether or not any declaration is eligible. A root holding only tests, or only a go.mod, installs a claim with no
  packages and counts as an owner, which closes finding 3. An absent go.mod withdraws the registration, as now. One
  that exists and cannot be read is a failed pass. Each result keeps only its module directory, which follows
  go.mod presence (`gomod.go:51-67`). Cost: one small read per path per pass. A go.mod edited during a pass is
  served as read until the next pass, and a one-shot source keeps it, as the approved decision says.
- **B. Sign the module cache by content.** This also fixes the stale path for in-repository calls, which main shares
  (`gomod.go:72`, since `f28d1b6`). Cost: a go.mod read at every level for every parse on every Go source. It is
  not enough alone: a root with no production file still has no claim, so it needs A's claim-only view as well.

Adopter seam: an operator who indexes two checkouts of one module gets no cross-repository links into either, now
also when one of them holds only tests. Doing nothing keeps that. Removing one source restores the links.

#### R3 What a file-only Go result does to its package

- **A. It supplies nothing and the rest of its package is served (recommended).** This matches the delta's "its
  file's symbols are not published" (`specs/code-call-graph/spec.md:178-184`). In compiling Go a competing
  declaration in the guarded file needs a build constraint on one side. On the served file it already makes the
  name ineligible (`locals.go:36-41` for a function). On the guarded file it means the served one is what builds.
  Cost: the view can serve a name the local scan, which reads the guarded file from disk (`imports.go:106-150`),
  calls ambiguous.
- **B. Its directory serves no package.** Strictly fail-closed. Cost: one generated constant file inside a package
  unlinks every call into that package with no sign in the reply, which is #576 again.

### Owner questions

Each needs a ruling. Approving the revised digest accepts the recommended option.

- R1, R2 and R3: option A of each.
- Main's size-and-mtime module cache stays as it is for in-repository calls. Recommended: yes, tracked as its own
  issue. R2-B is the alternative.

### For the developer run

- Task 3R2.2 reverses under R1-A: a watch parse inside a pass no longer withholds the view.
- New scenarios: a claim-only root is an owner (beside `spec.md:49-55`), and a file-only file's neighbours still
  link.
- Finding 4's churn probe becomes a regression test. Under R1-A or B it needs no follow-up issue.
- Not designed here: a production Go file that fails to parse has no result, so its package is served without it,
  as at head.
